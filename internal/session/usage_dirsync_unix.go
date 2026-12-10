//go:build !windows

package session

import "os"

// syncDirHandle syncs a directory handle so a just-created or renamed ledger
// is durable before the caller relies on it.
func syncDirHandle(f *os.File) error { return f.Sync() }
