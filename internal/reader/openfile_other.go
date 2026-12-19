//go:build !windows

package reader

import "os"

// openFile opens a file for reading, like os.Open(), without stopping others
// from renaming or deleting it while it is open
func openFile(name string) (*os.File, error) {
	return os.Open(name)
}
