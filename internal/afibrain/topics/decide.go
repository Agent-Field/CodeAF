// Package topics is the Topic service over the brain store: it applies a
// triaged update to the right Topic (create, follow, reopen, supersede facts,
// open an Ask), sweeps expired and archivable Topics, and builds Today. The
// decisions (Rank, StillOpen, ShouldResurface) are pure functions.
package topics

import (
	"sort"
	"time"

	ab "github.com/Agent-Field/codeaf/internal/afibrain"
	"github.com/Agent-Field/codeaf/internal/afibrain/store"
)

// StillWaitingAfter is how long an unanswered Ask stays in Needs you before it
// folds into "Still open".
const StillWaitingAfter = 24 * time.Hour

// ResurfaceWindow: an Ask may resurface at a natural moment that is less than
// this before its deadline.
const ResurfaceWindow = 24 * time.Hour

// urgency of a deadline: 1 within 2 h (or past), 0.7 within a day, 0.4
// within three days, else 0.
func urgency(deadline *time.Time, now time.Time) float64 {
	if deadline == nil {
		return 0
	}
	switch d := deadline.Sub(now); {
	case d <= 2*time.Hour:
		return 1
	case d <= 24*time.Hour:
		return 0.7
	case d <= 72*time.Hour:
		return 0.4
	}
	return 0
}

// boolWeight is 1 for true and 0 for false, for the rank formula.
func boolWeight(b bool) float64 {
	if b {
		return 1
	}
	return 0
}

// MovingWindow is how long news (an unread post on an open thread) stays in
// Today's Moving.
const MovingWindow = 24 * time.Hour

// Fresh reports whether the Topic's latest post is within MovingWindow.
func Fresh(t ab.Topic, now time.Time) bool {
	return t.LastPostAt != nil && now.Sub(*t.LastPostAt) < MovingWindow
}

// NeedsYou reports whether the Topic waits on the person.
func NeedsYou(t ab.Topic) bool { return t.State == ab.StateWaitingYou || t.NeedsYou > 0 }

// Stale reports whether nothing has happened on the Topic for QuietAfter.
func Stale(t ab.Topic, now time.Time) bool {
	last := t.UpdatedAt
	if t.LastPostAt != nil && t.LastPostAt.After(last) {
		last = *t.LastPostAt
	}
	return now.Sub(last) >= ab.QuietAfter
}

// Rank orders Today:
//
//	100·needs_you + 40·urgency(deadline) + 15·importance + 10·unread − 30·stale
func Rank(t ab.Topic, now time.Time) float64 {
	return 100*boolWeight(NeedsYou(t)) +
		40*urgency(t.DeadlineAt, now) +
		15*float64(t.Importance.Clamp()) +
		10*boolWeight(t.Unread()) -
		30*boolWeight(Stale(t, now))
}

// StillOpen reports whether an unanswered Ask has waited StillWaitingAfter and
// so belongs in the folded "Still open" row, not Needs you.
func StillOpen(a store.Ask, now time.Time) bool {
	return a.Open() && now.Sub(a.OpenedAt) >= StillWaitingAfter
}

// AskFreshFrom is when an open Ask's current day in Needs you started
// (AFI-ARCHITECTURE §1, "Still open, never nag"). It starts when the Ask
// opens; a change of the thread's facts while it is still shown restarts
// the day, since the person sees the news there. Once the Ask has folded
// into Still open, the first change brings it back: its one resurfacing.
// Later changes after it folds again do not. history is the thread's
// facts, superseded ones included; a late arrival that went straight to
// history changed nothing.
func AskFreshFrom(a store.Ask, history []ab.Fact) time.Time {
	var changes []time.Time
	for _, f := range history {
		late := f.InvalidAt != nil && !f.InvalidAt.After(f.RecordedAt)
		if !late && f.RecordedAt.After(a.OpenedAt) {
			changes = append(changes, f.RecordedAt)
		}
	}
	sort.Slice(changes, func(i, j int) bool { return changes[i].Before(changes[j]) })
	from, resurfaced := a.OpenedAt, false
	for _, c := range changes {
		switch {
		case c.Sub(from) < StillWaitingAfter:
			from = c
		case !resurfaced:
			from, resurfaced = c, true
		}
	}
	return from
}

// StillOpenSince is StillOpen counted from AskFreshFrom.
func StillOpenSince(a store.Ask, history []ab.Fact, now time.Time) bool {
	return a.Open() && now.Sub(AskFreshFrom(a, history)) >= StillWaitingAfter
}

// ShouldResurface is the one gentle rule. An unanswered Ask resurfaces at most
// once, and only at a natural moment (the morning brief, the end of a
// meeting), never by a ping:
//   - when that moment is less than ResurfaceWindow before its deadline
//     (the Ask's, else the Topic's), and still before it; or
//   - when the Topic's facts changed after the Ask was last shown.
//
// An answered or closed Ask, or one on a Topic that is no longer open, never
// resurfaces. moment is the natural moment being composed; zero means none.
func ShouldResurface(a store.Ask, t ab.Topic, now, moment time.Time) bool {
	if !a.Open() || a.ResurfacedAt != nil || !t.State.Open() || moment.IsZero() {
		return false
	}
	deadline := a.DeadlineAt
	if deadline == nil {
		deadline = t.DeadlineAt
	}
	if deadline != nil && moment.Before(*deadline) && now.Before(*deadline) && deadline.Sub(moment) < ResurfaceWindow {
		return true
	}
	if a.LastShownAt != nil {
		for _, f := range t.Facts {
			if f.RecordedAt.After(*a.LastShownAt) {
				return true
			}
		}
	}
	return false
}
