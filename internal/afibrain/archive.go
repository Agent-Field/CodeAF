package afibrain

import "time"

// ResolvedStays is how long a resolved Topic stays in the sidebar (green dot)
// before it archives.
const ResolvedStays = 24 * time.Hour

// ArchiveAt is the archive rule: open, pinned and collection Topics never
// archive; a resolved one stays a day; expired and dismissed fold at once.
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
