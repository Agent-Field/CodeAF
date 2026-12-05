//go:build windows

package service

import "os"

// storeSingleLink is never true here: a Windows file keeps no mode and its
// other names are not read, so a start there writes the file as it always did.
func storeSingleLink(os.FileInfo) bool { return false }
