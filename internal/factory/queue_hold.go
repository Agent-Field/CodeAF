package factory

import "time"

// MarkQueueHold records who held a queued job where it is, and when, once the
// hold itself is written ([Stream.Paused] on a queued job). It records nothing
// on a job that is not held in the queue, or for no one.
func MarkQueueHold(it *Item, by string, at time.Time) {
	by = NormalizeHandle(by)
	if it == nil || by == "" || it.State != StateQueued || it.Stream == nil || !it.Stream.Paused {
		return
	}
	it.Stream.HeldBy, it.Stream.HeldSince = by, at.UTC()
}

// ClearQueueHold forgets who held the job: its hold was lifted or replaced.
func ClearQueueHold(it *Item) {
	if it != nil && it.Stream != nil {
		it.Stream.HeldBy, it.Stream.HeldSince = "", time.Time{}
	}
}

// QueueHoldOf is the person holding a queued job and since when; ok is false
// unless the job is held in the queue now and that person's hold was kept.
func QueueHoldOf(it Item) (by string, since time.Time, ok bool) {
	s := it.Stream
	if it.State != StateQueued || s == nil || !s.Paused || s.HeldBy == "" || s.HeldSince.IsZero() {
		return "", time.Time{}, false
	}
	return s.HeldBy, s.HeldSince, true
}
