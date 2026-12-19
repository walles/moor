package reader

import (
	"os"
	"path/filepath"
	"testing"

	"gotest.tools/v3/assert"
)

// While moor has a file open, others must still be able to replace it. On
// Windows, that is not the default.
//
// Ref: https://github.com/golang/go/issues/32088
func TestReplaceOpenFile(t *testing.T) {
	dir := t.TempDir()
	fileName := filepath.Join(dir, "file.txt")
	assert.NilError(t, os.WriteFile(fileName, []byte("old\n"), 0600))

	file, err := openFile(fileName)
	assert.NilError(t, err)
	defer func() { assert.NilError(t, file.Close()) }()

	replacement := filepath.Join(dir, "file.txt.new")
	assert.NilError(t, os.WriteFile(replacement, []byte("new\n"), 0600))
	assert.NilError(t, os.Rename(replacement, fileName))

	contents, err := os.ReadFile(fileName)
	assert.NilError(t, err)
	assert.Equal(t, "new\n", string(contents))
}
