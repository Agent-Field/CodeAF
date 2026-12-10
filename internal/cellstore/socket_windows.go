package cellstore

import (
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/Agent-Field/codeaf/internal/home"
	"github.com/Agent-Field/codeaf/internal/localipc"
)

const maxSocketBytes = 108

// socketFor puts the daemon under the user's local profile. Hashing the full
// home and binary path isolates homes, engine upgrades and development engines.
func socketFor(bin string) string {
	base := os.Getenv("LOCALAPPDATA")
	if base == "" {
		base, _ = os.UserCacheDir()
	}
	root := strings.ToLower(canonicalTree(home.Dir()))
	sum := sha256.Sum256([]byte(root + "\x00" + bin))
	socket := filepath.Join(localipc.ShortPath(base), "codeaf", fmt.Sprintf("e-%x.sock", sum[:8]))
	if base != "" && len(socket) < maxSocketBytes {
		return socket
	}
	// Short names cannot bound directory depth. Keep a private, home/build-
	// keyed directory under the user's own temp folder, never a shared system
	// folder or a drive root. With no bounded private place, saved history turns
	// itself off for this engine with one sentence instead of failing each seal.
	temp := localipc.ShortPath(os.TempDir())
	if !filepath.IsAbs(temp) || filepath.Dir(temp) == filepath.Clean(temp) || localipc.CheckOwnedDir(temp) != nil {
		return ""
	}
	dir := filepath.Join(temp, fmt.Sprintf("codeaf-e-%x", sum[:8]))
	socket = filepath.Join(dir, fmt.Sprintf("e-%x.sock", sum[:8]))
	if len(socket) >= maxSocketBytes {
		// The private directory already distinguishes the home and build.
		// Repeating that identity in the filename can exhaust the socket budget.
		socket = filepath.Join(dir, "e-s.sock")
	}
	if len(socket) < maxSocketBytes && localipc.MakePrivateDir(dir) == nil {
		return socket
	}
	return ""
}

// Windows checks the private fallback while selecting the socket address.
func validateSocket(string) error {
	return nil
}
