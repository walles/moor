package reader

import "os"

// openFile opens a file for reading, like os.Open()
func openFile(name string) (*os.File, error) {
	return os.Open(name)
}
