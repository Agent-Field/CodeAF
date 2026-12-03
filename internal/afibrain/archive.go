package afibrain

import "time"

// ResolvedStays is how long a resolved thread stays (folded) in its channel
// before it moves to the archive.
const ResolvedStays = 30 * 24 * time.Hour

// ArchiveAt is the archive rule: open, pinned and collection Topics never
// archive; a resolved one stays 30 days; expired and dismissed fold at once.
func ArchiveAt(t Topic) *time.Time {
	if t.State.Open() || t.Pinned || t.Class == ClassCollection || t.ClosedAt == nil {
		return nil
	}
	at := *t.ClosedAt
	if t.State == StateResolved {
		at = at.Add(ResolvedStays)
	}
	return &at
}
