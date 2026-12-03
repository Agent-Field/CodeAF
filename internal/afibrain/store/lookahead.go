package store

import (
	"time"

	ab "github.com/Agent-Field/codeaf/internal/afibrain"
)

// Lookahead is how far ahead a step of yours already needs you, as of now
// (in now's zone): to the end of today, or, for meeting prep, to noon
// tomorrow (prep for a morning meeting is done the day before).
func Lookahead(kind ab.Kind, now time.Time) time.Time {
	y, m, d := now.Date()
	if kind == ab.KindMeetingPrep {
		return time.Date(y, m, d+1, 12, 0, 0, 0, now.Location())
	}
	return time.Date(y, m, d+1, 0, 0, 0, 0, now.Location())
}

// Later reports a next step of yours that is due after the Lookahead: it
// doesn't need you yet, so its thread is scheduled until its moment.
func Later(kind ab.Kind, next ab.Next, now time.Time) bool {
	return next.Owner == ab.OwnerMe && next.DueAt != nil && next.DueAt.After(Lookahead(kind, now))
}

// Overdue reports a next step of yours that was due before today began.
func Overdue(next ab.Next, now time.Time) bool {
	if next.Owner != ab.OwnerMe || next.DueAt == nil {
		return false
	}
	y, m, d := now.Date()
	return next.DueAt.Before(time.Date(y, m, d, 0, 0, 0, 0, now.Location()))
}
