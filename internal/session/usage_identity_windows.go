package session

import (
	"os"

	"github.com/Agent-Field/codeaf/internal/filelock"
)

func lockUsageIdentityWriter(*os.File) error { return nil }
func unlockUsageIdentityWriter(*os.File)     {}

// lockUsageIdentityWriterHeld says whether [lockUsageIdentityWriter] actually
// holds anything. On Windows it holds nothing — the append-only writer handle
// cannot be locked — so the reader lock is the serialization and must still
// be taken. Journal replay passes held=true itself, under the generation lock.
func lockUsageIdentityWriterHeld() bool { return false }

// Append-only handles lack the data access LockFileEx requires.
func lockUsageIdentityReader(reader *os.File) error { return filelock.Lock(reader, true, false) }
func unlockUsageIdentityReader(reader *os.File)     { _ = filelock.Unlock(reader) }
