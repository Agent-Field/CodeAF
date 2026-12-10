//go:build windows

package session

import "os"

// syncDirHandle syncs a directory handle. Windows has no directory sync:
// FlushFileBuffers on a directory handle is access-denied, so the durability
// a Unix syncUsageDir buys after a create/rename is simply unavailable here
// and creation is already visible. Answering nil keeps ledger creation —
// and therefore journal recovery on a fresh install — working on Windows
// instead of failing every first replay.
func syncDirHandle(f *os.File) error { return nil }
