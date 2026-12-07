package afibrain

import (
	"testing"
	"time"
)

func TestArchiveAt(t *testing.T) {
	closed := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	cases := []struct {
		name string
		t    Topic
		want *time.Time
	}{
		{"open never archives", Topic{State: StateWaitingYou}, nil},
		{"pinned never archives", Topic{State: StateResolved, Pinned: true, ClosedAt: &closed}, nil},
		{"collection never archives", Topic{Class: ClassCollection, State: StateResolved, ClosedAt: &closed}, nil},
		{"resolved stays 30 days", Topic{State: StateResolved, ClosedAt: &closed}, ptr(closed.Add(30 * 24 * time.Hour))},
		{"expired folds at once", Topic{State: StateExpired, ClosedAt: &closed}, &closed},
		{"dismissed folds at once", Topic{State: StateDismissed, ClosedAt: &closed}, &closed},
	}
	for _, c := range cases {
		got := ArchiveAt(c.t)
		if (got == nil) != (c.want == nil) || (got != nil && !got.Equal(*c.want)) {
			t.Errorf("%s: got %v want %v", c.name, got, c.want)
		}
	}
}

func ptr(t time.Time) *time.Time { return &t }
