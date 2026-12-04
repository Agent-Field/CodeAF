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

// Marked done in Today, the line is done; the order's next line still opens.
func TestALineResolvedInTodayDoesNotSwallowTheNext(t *testing.T) {
	r := newRig(t)
	line := orderline.Line{Order: "r1", Title: "Stretch", Text: "Stretch", Run: 1, At: r.now}
	if _, err := orderline.Put(ctx, r.st, line); err != nil {
		t.Fatal(err)
	}
	row := r.needsYou(t)[0]
	if _, err := r.b.ThreadAct(ctx, ab.ScopePersonal, wire.ThreadActParams{ID: row.ID, Rev: row.Rev, Act: "resolve"}); err != nil {
		t.Fatal(err)
	}
	if got, _ := orderline.Put(ctx, r.st, line); !got.Dismissed {
		t.Fatalf("a resolved line was put back: %+v", got)
	}
	line.Run, line.Text = 2, "Stretch again"
	if got, err := orderline.Put(ctx, r.st, line); err != nil || got.Dismissed {
		t.Fatalf("next line = %+v, %v", got, err)
	}
	if rows := r.needsYou(t); len(rows) != 1 || ab.Plain(rows[0].Fact) != "Stretch again" {
		t.Fatalf("needs you = %+v, want the next line", rows)
	}
}

// Retiring an older run leaves a newer line where it is.
func TestClosingAnOlderRunLeavesTheNewerLine(t *testing.T) {
	r := newRig(t)
	for run := int64(1); run <= 2; run++ {
		if _, err := orderline.Put(ctx, r.st, orderline.Line{Order: "w2", Title: "Mail", Text: "line " + string(rune('0'+run)), Run: run, At: r.now}); err != nil {
			t.Fatal(err)
		}
	}
	if err := orderline.CloseUpTo(ctx, r.st, "w2", 1); err != nil {
		t.Fatal(err)
	}
	if rows := r.needsYou(t); len(rows) != 1 {
		t.Fatalf("closing run 1 took run 2's line: %+v", rows)
	}
	if err := orderline.CloseUpTo(ctx, r.st, "w2", 2); err != nil {
		t.Fatal(err)
	}
	if rows := r.needsYou(t); len(rows) != 0 {
		t.Fatalf("closing run 2 left %+v", rows)
	}
}

// Open lists the orders that have a line open in Today, so the app can close
// a deleted order's line even after a restart.
func TestOpenListsTheOrdersWithALineInToday(t *testing.T) {
	r := newRig(t)
	for _, o := range []string{"a", "b"} {
		if _, err := orderline.Put(ctx, r.st, orderline.Line{Order: o, Title: o, Text: o, Run: 1, At: r.now}); err != nil {
			t.Fatal(err)
		}
	}
	if err := orderline.Close(ctx, r.st, "a"); err != nil {
		t.Fatal(err)
	}
	open, err := orderline.Open(ctx, r.st)
	if err != nil || len(open) != 1 || open[0] != "b" {
		t.Fatalf("open = %v, %v; want [b]", open, err)
	}
}
