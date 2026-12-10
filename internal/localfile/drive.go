// Package localfile handles filesystem spellings carried in local file references.
package localfile

import (
	"path/filepath"
	"strings"
)

// DrivePath accepts a native absolute drive path, optionally with the leading
// slash used by a file URI. It returns an empty string on other platforms or
// for a path without a drive letter.
func DrivePath(path string) string {
	path = strings.TrimPrefix(path, "/")
	if len(filepath.VolumeName(path)) != 2 || !filepath.IsAbs(path) {
		return ""
	}
	return filepath.FromSlash(path)
}
