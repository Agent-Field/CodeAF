package home

import (
	"os"

	"github.com/Agent-Field/codeaf/internal/fsreplace"
)

func statWitness(dir string) (os.FileInfo, error) {
	// Windows path-based Stat can defer reading the file ID until SameFile.
	// Stat through an open handle captures the ID of the directory we saw.
	file, err := fsreplace.Open(dir)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	return file.Stat()
}
