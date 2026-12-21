//go:build darwin

package main

import (
	"fmt"
	"os"
	"syscall"
)

// orgLocalHomeIdentity is the engine home folder's identity as the desk reads
// it (crates/core's home_identity.rs): its inode and its birth time in
// nanoseconds, 0 when unknown; "" when the folder cannot be read.
func orgLocalHomeIdentity(dir string) string {
	if dir == "" {
		return ""
	}
	info, err := os.Stat(dir)
	if err != nil {
		return ""
	}
	st, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return ""
	}
	var born uint64
	if st.Birthtimespec.Sec >= 0 {
		born = uint64(st.Birthtimespec.Sec)*1e9 + uint64(st.Birthtimespec.Nsec)
	}
	return fmt.Sprintf("%d-%d", st.Ino, born)
}
