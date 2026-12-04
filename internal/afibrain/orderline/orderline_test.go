package orderline_test

import (
	"context"
	"testing"
	"time"

	ab "github.com/Agent-Field/codeaf/internal/afibrain"
	"github.com/Agent-Field/codeaf/internal/afibrain/brain"
	"github.com/Agent-Field/codeaf/internal/afibrain/orderline"
	"github.com/Agent-Field/codeaf/internal/afibrain/store"
	"github.com/Agent-Field/codeaf/internal/afibrain/wire"
)

var ctx = context.Background()

type rig struct {
	st  *store.Store
	b   *brain.Brain
	now time.Time
}

func newRig(t *testing.T) *rig {
	t.Helper()
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	r := &rig{st: st, now: time.Date(2026, 12, 3, 9, 0, 0, 0, time.UTC)}
	st.SetClock(func() time.Time { return r.now })
	r.b = brain.New(brain.Deps{Store: st, Now: func() time.Time { return r.now }, Loc: time.UTC})
	return r
}

func (r *rig) needsYou(t *testing.T) []wire.ThreadRow {
	t.Helper()
	v, err := r.b.Today(ctx, ab.ScopePersonal)
	if err != nil {
		t.Fatal(err)
	}
	return v.NeedsYou
}

// A fired reminder is one thread in Today's Needs you, said as it stands now:
// a later line replaces the earlier one in place.
func TestAFiredLineIsOneThreadInTodayUpdatedInPlace(t *testing.T) {
	r := newRig(t)
	line := orderline.Line{Order: "a1", Title: "Call the venue", Text: "Call the venue about Friday", Run: 7, At: r.now}
	if got, err := orderline.Put(ctx, r.st, line); err != nil || got.Dismissed {
		t.Fatalf("put = %+v, %v", got, err)
	}
	rows := r.needsYou(t)
	if len(rows) != 1 || rows[0].Title != "Call the venue" || ab.Plain(rows[0].Fact) != "Call the venue about Friday" {
		t.Fatalf("needs you = %+v, want the reminder's one row with its line", rows)
	}
	r.now = r.now.Add(time.Hour)
	line.Run, line.Text, line.At = 9, "Call the venue: they close at five", r.now
	if _, err := orderline.Put(ctx, r.st, line); err != nil {
		t.Fatal(err)
	}
	rows2 := r.needsYou(t)
	if len(rows2) != 1 || rows2[0].ID != rows[0].ID || ab.Plain(rows2[0].Fact) != "Call the venue: they close at five" {
		t.Fatalf("needs you = %+v, want the same row with the newer line", rows2)
	}
	// The same run again changes nothing.
	if _, err := orderline.Put(ctx, r.st, line); err != nil {
		t.Fatal(err)
	}
	if rows3 := r.needsYou(t); len(rows3) != 1 || rows3[0].Rev != rows2[0].Rev {
		t.Fatalf("a repeated put moved the row: %+v", rows3)
	}
}

// Dismissed in the Inbox, the thread leaves Today.
func TestAClosedLineLeavesToday(t *testing.T) {
	r := newRig(t)
	if _, err := orderline.Put(ctx, r.st, orderline.Line{Order: "a1", Title: "Water the plants", Text: "Water the plants", Run: 3, At: r.now}); err != nil {
		t.Fatal(err)
	}
	if err := orderline.Close(ctx, r.st, "a1"); err != nil {
		t.Fatal(err)
	}
	if rows := r.needsYou(t); len(rows) != 0 {
		t.Fatalf("needs you = %+v after the line was dismissed", rows)
	}
	if err := orderline.Close(ctx, r.st, "never-said"); err != nil {
		t.Fatalf("closing a line never said: %v", err)
	}
}

// Dismissed in Today, the same line is not put back, and Put says so, so the
// Inbox drops it too; the order's next line opens a new thread.
func TestALineDismissedInTodayStaysDismissed(t *testing.T) {
	r := newRig(t)
	line := orderline.Line{Order: "w1", Title: "Venue reply", Text: "The venue replied", Run: 4, At: r.now}
	if _, err := orderline.Put(ctx, r.st, line); err != nil {
		t.Fatal(err)
	}
	row := r.needsYou(t)[0]
	if _, err := r.b.ThreadAct(ctx, ab.ScopePersonal, wire.ThreadActParams{ID: row.ID, Rev: row.Rev, Act: "dismiss"}); err != nil {
		t.Fatal(err)
	}
	got, err := orderline.Put(ctx, r.st, line)
	if err != nil || !got.Dismissed {
		t.Fatalf("put after a dismissal = %+v, %v; want it reported dismissed", got, err)
	}
	if rows := r.needsYou(t); len(rows) != 0 {
		t.Fatalf("a dismissed line came back: %+v", rows)
	}
	line.Run, line.Text = 5, "The venue replied again"
	if got, err := orderline.Put(ctx, r.st, line); err != nil || got.Dismissed {
		t.Fatalf("next line = %+v, %v", got, err)
	}
	if rows := r.needsYou(t); len(rows) != 1 || ab.Plain(rows[0].Fact) != "The venue replied again" {
		t.Fatalf("needs you = %+v, want the next line", rows)
	}
}
