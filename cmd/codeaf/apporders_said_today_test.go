package main

import (
	"context"
	"testing"
	"time"

	ab "github.com/Agent-Field/codeaf/internal/afibrain"
	"github.com/Agent-Field/codeaf/internal/afibrain/brain"
	afistore "github.com/Agent-Field/codeaf/internal/afibrain/store"
	"github.com/Agent-Field/codeaf/internal/afibrain/wire"
	"github.com/Agent-Field/codeaf/internal/appwire"
	"github.com/Agent-Field/codeaf/internal/automation"
)

// saidBrain gives the backend a running brain's store and answers the brain
// that reads Today from it.
func saidBrain(t *testing.T, backend *appBackend) *brain.Brain {
	t.Helper()
	st, err := afistore.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	backend.afi.Store(&afiHost{store: st})
	return brain.New(brain.Deps{Store: st, Loc: time.UTC})
}

func todayNeedsYou(t *testing.T, b *brain.Brain) []wire.ThreadRow {
	t.Helper()
	v, err := b.Today(context.Background(), ab.ScopePersonal)
	if err != nil {
		t.Fatal(err)
	}
	return v.NeedsYou
}

// A FIRED REMINDER IS ALSO AFI'S CURRENT TRUTH: one thread in Today's Needs
// you, and dismissing it in the Inbox takes it out of Today.
func TestAFiredReminderIsInTodayUntilDismissedInTheInbox(t *testing.T) {
	backend, _, store := ordersBackend(t)
	today := saidBrain(t, backend)
	firedReminder(t, backend, store, "Send the venue the final head count.")
	waiting, _, err := backend.ListInbox(appwire.InboxWaiting, "")
	if err != nil || len(waiting) != 1 {
		t.Fatalf("waiting = %+v, %v", waiting, err)
	}
	rows := todayNeedsYou(t, today)
	if len(rows) != 1 || ab.Plain(rows[0].Fact) != "Send the venue the final head count." {
		t.Fatalf("today = %+v, want the reminder's line", rows)
	}
	if err := backend.DismissInbox(waiting[0].ID); err != nil {
		t.Fatal(err)
	}
	if rows := todayNeedsYou(t, today); len(rows) != 0 {
		t.Fatalf("a dismissed reminder stays in Today: %+v", rows)
	}
}

// Dismissed in Today, the line leaves the Inbox too, and stays out.
func TestAReminderDismissedInTodayLeavesTheInbox(t *testing.T) {
	backend, _, store := ordersBackend(t)
	today := saidBrain(t, backend)
	firedReminder(t, backend, store, "Book the band.")
	if waiting, _, _ := backend.ListInbox(appwire.InboxWaiting, ""); len(waiting) != 1 {
		t.Fatalf("waiting = %+v", waiting)
	}
	row := todayNeedsYou(t, today)[0]
	if _, err := today.ThreadAct(context.Background(), ab.ScopePersonal, wire.ThreadActParams{ID: row.ID, Rev: row.Rev, Act: "dismiss"}); err != nil {
		t.Fatal(err)
	}
	if waiting, _, _ := backend.ListInbox(appwire.InboxWaiting, ""); len(waiting) != 0 {
		t.Fatalf("a reminder dismissed in Today still waits in the Inbox: %+v", waiting)
	}
	backend.newAppInbox(backend.inbox.next)
	if waiting, _, _ := backend.ListInbox(appwire.InboxWaiting, ""); len(waiting) != 0 {
		t.Fatalf("it came back after a restart: %+v", waiting)
	}
}

// The order's next line replaces the last in both places: the Inbox item
// moves on and Today's one thread shows the newer line.
func TestANewerLineReplacesTheOlderInTodayAndTheInbox(t *testing.T) {
	backend, _, store := ordersBackend(t)
	today := saidBrain(t, backend)
	o, err := backend.CreateOrder(appwire.OrderCreate{Kind: appwire.OrderKindReminder, When: "every 1h", Does: "Drink water.", Workstream: "ws_party"})
	if err != nil {
		t.Fatal(err)
	}
	a, err := store.Ratify(o.ID)
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range []string{"Drink water.", "Drink water, again."} {
		a, _ = store.Get(a.ID)
		run, err := store.Take(a, a.Next)
		if err != nil {
			t.Fatal(err)
		}
		run.Phase, run.Outcome, run.Line = automation.PhaseOver, automation.OutcomeDone, line
		if err := store.Finish(run); err != nil {
			t.Fatal(err)
		}
		if waiting, _, _ := backend.ListInbox(appwire.InboxWaiting, ""); len(waiting) != 1 || waiting[0].Ask.Title != line {
			t.Fatalf("after %q the Inbox = %+v", line, waiting)
		}
	}
	// Twice more: a stale Inbox item's retirement must not close the thread.
	for range 2 {
		if waiting, _, _ := backend.ListInbox(appwire.InboxWaiting, ""); len(waiting) != 1 {
			t.Fatalf("the newer line left the Inbox: %+v", waiting)
		}
	}
	if rows := todayNeedsYou(t, today); len(rows) != 1 || ab.Plain(rows[0].Fact) != "Drink water, again." {
		t.Fatalf("today = %+v, want the newer line", rows)
	}
}
