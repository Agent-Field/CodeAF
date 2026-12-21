//go:build linux

package main

import (
	"fmt"

	"golang.org/x/sys/unix"
)

// orgLocalHomeIdentity is the engine home folder's identity as the desk reads
// it (crates/core's home_identity.rs, whose birth time is the one statx
// reports): its inode and its birth time in nanoseconds, 0 when the file
// system keeps none; "" when the folder cannot be read.
func orgLocalHomeIdentity(dir string) string {
	if dir == "" {
		return ""
	}
	var st unix.Statx_t
	if err := unix.Statx(unix.AT_FDCWD, dir, unix.AT_STATX_SYNC_AS_STAT, unix.STATX_BASIC_STATS|unix.STATX_BTIME, &st); err != nil {
		var plain unix.Stat_t
		if unix.Stat(dir, &plain) != nil {
			return ""
		}
		return fmt.Sprintf("%d-0", plain.Ino)
	}
	var born uint64
	if st.Mask&unix.STATX_BTIME != 0 && st.Btime.Sec >= 0 {
		born = uint64(st.Btime.Sec)*1e9 + uint64(st.Btime.Nsec)
	}
	return fmt.Sprintf("%d-%d", st.Ino, born)
}
