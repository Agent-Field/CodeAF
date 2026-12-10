//go:build !windows

package home

import "os"

func statWitness(dir string) (os.FileInfo, error) {
	return os.Stat(dir)
}
