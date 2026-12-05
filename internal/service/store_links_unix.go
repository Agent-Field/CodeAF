//go:build !windows

package service

import (
	"os"
	"syscall"
)

// storeSingleLink reports whether the file has no other name. The write this
// check stands in for renames a new file over the old one, which leaves any
// other name holding the old one.
func storeSingleLink(info os.FileInfo) bool {
	stat, ok := info.Sys().(*syscall.Stat_t)
	return ok && stat.Nlink == 1
}
