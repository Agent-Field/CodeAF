package topics

import (
	"testing"
	"time"

	ab "github.com/Agent-Field/codeaf/internal/afibrain"
	"github.com/Agent-Field/codeaf/internal/afibrain/store"
)

var t0 = time.Date(2026, 11, 28, 9, 0, 0, 0, time.UTC)

func at(d time.Duration) *time.Time { v := t0.Add(d); return &v }

func TestRank(t *testing.T) {
	recent := t0.Add(-time.Hour)
	old := t0.Add(-40 * 24 * time.Hour)
	cases := []struct {
		name string
		t    ab.Topic
		want float64
	}{
		{"quiet normal topic", ab.Topic{Importance: ab.ImportanceLow, UpdatedAt: recent}, 0},
		{"needs you", ab.Topic{State: ab.StateWaitingYou, UpdatedAt: recent}, 100},
		{"deadline in an hour, high", ab.Topic{DeadlineAt: at(time.Hour), Importance: ab.ImportanceHigh, UpdatedAt: recent}, 40 + 30},
		{"deadline tomorrow", ab.Topic{DeadlineAt: at(20 * time.Hour), UpdatedAt: recent, Importance: ab.ImportanceLow}, 28},
		{"deadline in 3 days", ab.Topic{DeadlineAt: at(60 * time.Hour), UpdatedAt: recent, Importance: ab.ImportanceLow}, 16},
		{"deadline next week", ab.Topic{DeadlineAt: at(7 * 24 * time.Hour), UpdatedAt: recent, Importance: ab.ImportanceLow}, 0},
		{"unread", ab.Topic{LastPostSeq: 4, SeenSeq: 2, UpdatedAt: recent, Importance: ab.ImportanceLow}, 10},
		{"facts changed but every post read", ab.Topic{FactRev: 3, LastPostSeq: 4, SeenSeq: 4, UpdatedAt: recent, Importance: ab.ImportanceLow}, 0},
		{"stale", ab.Topic{UpdatedAt: old, Importance: ab.ImportanceLow}, -30},
	}
	for _, c := range cases {
		if got := Rank(c.t, t0); got < c.want-1e-9 || got > c.want+1e-9 {
			t.Errorf("%s: rank %v, want %v", c.name, got, c.want)
		}
	}
}

func TestStillOpen(t *testing.T) {
	ask := store.Ask{OpenedAt: t0}
	if StillOpen(ask, t0.Add(23*time.Hour)) {
		t.Error("aged before 24h")
	}
	if !StillOpen(ask, t0.Add(25*time.Hour)) {
		t.Error("not aged after 25h")
	}
	ans := ask
	ans.AnsweredAt = at(time.Hour)
	if StillOpen(ans, t0.Add(48*time.Hour)) {
		t.Error("answered ask is still open")
	}
}

func TestShouldResurface(t *testing.T) {
	deadline := t0.Add(72 * time.Hour)
	shown := t0.Add(time.Hour)
	ask := store.Ask{OpenedAt: t0, DeadlineAt: &deadline, ShownCount: 1, LastShownAt: &shown}
	open := ab.Topic{State: ab.StateWaitingYou, Facts: []ab.Fact{{Slot: "amount", Value: "$84", RecordedAt: t0}}}
	briefBefore := deadline.Add(-10 * time.Hour) // morning brief < 24h before the deadline
	briefEarly := deadline.Add(-40 * time.Hour)
	resurfaced := ask
	resurfaced.ResurfacedAt = at(30 * time.Hour)
	answered := ask
	answered.AnsweredAt = at(2 * time.Hour)
	changed := open
	changed.Facts = append([]ab.Fact{}, open.Facts...)
	changed.Facts = append(changed.Facts, ab.Fact{Slot: "card", Value: "Amex", RecordedAt: t0.Add(5 * time.Hour)})
	expired := open
	expired.State = ab.StateExpired
	cases := []struct {
		name   string
		ask    store.Ask
		topic  ab.Topic
		moment time.Time
		want   bool
	}{
		{"brief inside the last day", ask, open, briefBefore, true},
		{"brief too early", ask, open, briefEarly, false},
		{"brief after the deadline", ask, open, deadline.Add(time.Hour), false},
		{"no natural moment: never by a ping", ask, open, time.Time{}, false},
		{"facts changed after it was shown", ask, changed, briefEarly, true},
		{"already resurfaced once", resurfaced, changed, briefBefore, false},
		{"answered", answered, open, briefBefore, false},
		{"topic expired", ask, expired, briefBefore, false},
	}
	for _, c := range cases {
		if got := ShouldResurface(c.ask, c.topic, t0.Add(30*time.Hour), c.moment); got != c.want {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}
}
