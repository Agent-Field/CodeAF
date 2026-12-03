package store

// needs.go is the typed evidence that a thread needs you now (AFI-ARCHITECTURE
// §1): a step of yours due within the Lookahead, or a deadline within it.

import (
	"time"

	ab "github.com/Agent-Field/codeaf/internal/afibrain"
)

// DueNow reports a step of yours that needs you now: yours (YourStep), and
// dated on or before the Lookahead. An undated step ("attend the call") is
// not due today: nothing typed says when it falls due.
func DueNow(kind ab.Kind, next ab.Next, now time.Time) bool {
	return YourStep(kind, next) && next.DueAt != nil && !next.DueAt.After(Lookahead(kind, now))
}

// FlagBacked reports typed evidence for triage's needs_you as of now: a
// deadline still ahead, or a dated step of yours (an appointment's prep
// included), on or before the Lookahead. needs_you with neither never
// needs you. A passed deadline backs nothing (gold, never red, §14.6): the
// thread can still need you through an open Ask or a step of yours.
func FlagBacked(kind ab.Kind, deadline *time.Time, next ab.Next, now time.Time) bool {
	by := Lookahead(kind, now)
	if deadline != nil && deadline.After(now) && !deadline.After(by) {
		return true
	}
	// Owner "me" rather than YourStep: an appointment's dated step backs
	// the flag too (prep before the meeting), though it never waits on you.
	return next.Owner == ab.OwnerMe && next.DueAt != nil && !next.DueAt.After(by)
}
