package reader

import (
	"os"
	"path/filepath"
	"testing"

	"gotest.tools/v3/assert"
)

// While moor has a file open, others must still be able to remove it or rename
// it away, for example when rotating logs. On Windows, that is not the
// default.
//
// Ref: https://github.com/golang/go/issues/32088
func TestRemoveOrRenameOpenFile(t *testing.T) {
	operations := map[string]func(fileName string) error{
		"remove": os.Remove,
		"rename away": func(fileName string) error {
			return os.Rename(fileName, fileName+".old")
		},
	}

	for name, operation := range operations {
		t.Run(name, func(t *testing.T) {
			fileName := filepath.Join(t.TempDir(), "file.txt")
			assert.NilError(t, os.WriteFile(fileName, []byte("contents\n"), 0600))

			file, err := openFile(fileName)
			assert.NilError(t, err)
			defer func() { assert.NilError(t, file.Close()) }()

			assert.NilError(t, operation(fileName))

			_, err = os.Stat(fileName)
			assert.Assert(t, os.IsNotExist(err), "%v", err)
		})
	}
}
