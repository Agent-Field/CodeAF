//go:build !windows

package session

import (
	"os"

	"github.com/Agent-Field/codeaf/internal/filelock"
)

func lockUsageIdentityWriter(writer *os.File) error { return filelock.Lock(writer, true, false) }
func unlockUsageIdentityWriter(writer *os.File)     { _ = filelock.Unlock(writer) }

// lockUsageIdentityWriterHeld says whether [lockUsageIdentityWriter] actually
// holds anything. On Unix it holds the exclusive lock, so a caller coming
// through [append] already has the stability the reader lock exists to
// provide — and there is no reader lock to take in any case.
func lockUsageIdentityWriterHeld() bool { return true }

func lockUsageIdentityReader(*os.File) error { return nil }
func unlockUsageIdentityReader(*os.File)     {}
