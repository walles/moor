//go:build windows

package reader

import (
	"os"

	log "github.com/sirupsen/logrus"
	"golang.org/x/sys/windows"
)

// openFile opens a file for reading, like os.Open(), without stopping others
// from renaming or deleting it while it is open.
//
// os.Open() doesn't share delete access on Windows, so for example rotating a
// log that moor is tailing could fail.
//
// Replacing an open file by renaming another one over it still fails, unless
// the rename uses POSIX semantics. Go's os.Rename() doesn't.
//
// Ref: https://github.com/golang/go/issues/32088
func openFile(name string) (*os.File, error) {
	namePointer, err := windows.UTF16PtrFromString(name)
	if err != nil {
		return os.Open(name)
	}

	handle, err := windows.CreateFile(
		namePointer,
		windows.GENERIC_READ,
		windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE,
		nil,
		windows.OPEN_EXISTING,
		// Backup semantics make directories openable, like with os.Open()
		windows.FILE_ATTRIBUTE_NORMAL|windows.FILE_FLAG_BACKUP_SEMANTICS,
		0,
	)
	if err != nil {
		// Let os.Open() handle what we can't, like long paths, and provide its
		// error messages
		log.Debugf("Opening %s with delete sharing failed, falling back to os.Open(): %s", name, err)
		return os.Open(name)
	}

	return os.NewFile(uintptr(handle), name), nil
}
