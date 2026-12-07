//go:build unix

package furrowbin

import (
	"os"
	"syscall"

	"golang.org/x/sys/unix"
)

func openCellsFile(path string) (*os.File, error) {
	// Reject links and avoid waiting on a FIFO if a path was replaced.
	return os.OpenFile(path, os.O_RDONLY|unix.O_NOFOLLOW|unix.O_NONBLOCK|unix.O_NOCTTY, 0)
}

func cellsMarkerOwned(info os.FileInfo) bool {
	stat, ok := info.Sys().(*syscall.Stat_t)
	return ok && stat.Uid == uint32(os.Geteuid())
}
