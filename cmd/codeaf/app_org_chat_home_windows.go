//go:build windows

package main

import (
	"os"
	"strconv"
	"syscall"
)

// orgLocalHomeIdentity is the engine home folder's identity as the desk reads
// it off unix (crates/core's home_identity.rs): its creation time in
// nanoseconds; "" when the folder cannot be read.
func orgLocalHomeIdentity(dir string) string {
	if dir == "" {
		return ""
	}
	info, err := os.Stat(dir)
	if err != nil {
		return ""
	}
	data, ok := info.Sys().(*syscall.Win32FileAttributeData)
	if !ok {
		return ""
	}
	born := data.CreationTime.Nanoseconds()
	if born < 0 {
		return ""
	}
	return strconv.FormatInt(born, 10)
}
