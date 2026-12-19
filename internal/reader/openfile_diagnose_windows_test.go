//go:build windows

package reader

// TEMPORARY: Finds out what Windows allows while a file is open, see
// https://github.com/walles/moor/pull/488. Always fails, since CI only
// shows the logs of failing tests.

import (
	"os"
	"path/filepath"
	"testing"
	"unsafe"

	"golang.org/x/sys/windows"
)

type diagnoseRenameInfo struct {
	Flags          uint32
	RootDirectory  windows.Handle
	FileNameLength uint32
	FileName       [1]uint16
}

// Rename with POSIX semantics, which may replace open files
func diagnosePosixRename(from string, to string) error {
	fromPointer, err := windows.UTF16PtrFromString(from)
	if err != nil {
		return err
	}
	handle, err := windows.CreateFile(fromPointer,
		windows.DELETE|windows.SYNCHRONIZE,
		windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE,
		nil, windows.OPEN_EXISTING, windows.FILE_ATTRIBUTE_NORMAL, 0)
	if err != nil {
		return err
	}
	defer windows.CloseHandle(handle) //nolint:errcheck

	toUTF16, err := windows.UTF16FromString(to)
	if err != nil {
		return err
	}
	var info diagnoseRenameInfo
	nameOffset := int(unsafe.Offsetof(info.FileName))
	buffer := make([]byte, nameOffset+len(toUTF16)*2)
	typed := (*diagnoseRenameInfo)(unsafe.Pointer(&buffer[0]))
	typed.Flags = windows.FILE_RENAME_REPLACE_IF_EXISTS | windows.FILE_RENAME_POSIX_SEMANTICS
	typed.FileNameLength = uint32((len(toUTF16) - 1) * 2)
	copy(unsafe.Slice(&typed.FileName[0], len(toUTF16)), toUTF16)

	return windows.SetFileInformationByHandle(handle, windows.FileRenameInfoEx, &buffer[0], uint32(len(buffer)))
}

func TestDiagnoseOpenFile(t *testing.T) {
	// Does the delete sharing open itself work?
	namePointer, _ := windows.UTF16PtrFromString(os.Args[0])
	handle, err := windows.CreateFile(namePointer, windows.GENERIC_READ,
		windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE,
		nil, windows.OPEN_EXISTING,
		windows.FILE_ATTRIBUTE_NORMAL|windows.FILE_FLAG_BACKUP_SEMANTICS, 0)
	t.Logf("DIAGNOSE CreateFile with delete sharing: %v", err)
	if err == nil {
		_ = windows.CloseHandle(handle)
	}

	openers := map[string]func(string) (*os.File, error){
		"os.Open":  os.Open,
		"openFile": openFile,
	}
	operations := map[string]func(dir string, target string) error{
		"os.Rename over": func(dir string, target string) error {
			replacement := filepath.Join(dir, "replacement.txt")
			if err := os.WriteFile(replacement, []byte("new\n"), 0600); err != nil {
				return err
			}
			return os.Rename(replacement, target)
		},
		"POSIX rename over": func(dir string, target string) error {
			replacement := filepath.Join(dir, "replacement.txt")
			if err := os.WriteFile(replacement, []byte("new\n"), 0600); err != nil {
				return err
			}
			return diagnosePosixRename(replacement, target)
		},
		"os.Remove": func(dir string, target string) error {
			return os.Remove(target)
		},
		"os.Rename away": func(dir string, target string) error {
			return os.Rename(target, filepath.Join(dir, "away.txt"))
		},
	}

	for openerName, opener := range openers {
		for operationName, operation := range operations {
			dir, err := os.MkdirTemp("", "moor-diagnose-*")
			if err != nil {
				t.Logf("DIAGNOSE %s / %s: MkdirTemp: %v", openerName, operationName, err)
				continue
			}
			target := filepath.Join(dir, "target.txt")
			if err := os.WriteFile(target, []byte("old\n"), 0600); err != nil {
				t.Logf("DIAGNOSE %s / %s: WriteFile: %v", openerName, operationName, err)
				continue
			}

			file, err := opener(target)
			if err != nil {
				t.Logf("DIAGNOSE %s / %s: open: %v", openerName, operationName, err)
				continue
			}

			err = operation(dir, target)
			contents, readErr := os.ReadFile(target)
			t.Logf("DIAGNOSE %s / %s: err=%v, contents now %q (read err %v)",
				openerName, operationName, err, string(contents), readErr)

			_ = file.Close()
			_ = os.RemoveAll(dir)
		}
	}

	t.Error("DIAGNOSE: Failing on purpose to show the logs above")
}
