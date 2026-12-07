package main

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/appwire"
	"github.com/Agent-Field/codeaf/internal/automation"
)

// A STANDING ORDER MADE FROM A WORKSTREAM IS PROPOSED: nothing runs before its
// switch, it belongs to the workstream, says its results nowhere but there, and
// shows the runs it would make before it is switched on.
func TestAnOrderMadeFromAWorkstreamIsProposedAndPreviewed(t *testing.T) {
	backend, _, store := ordersBackend(t)
	o, err := backend.CreateOrder(appwire.OrderCreate{When: "every 0 9 * * 1", Does: "Draft the release notes from last week's done tasks.", Workstream: "ws_pantry"})
	if err != nil {
		t.Fatal(err)
	}
	if o.State != appwire.OrderProposed || o.Workstream != "ws_pantry" || o.AnswersIn != appwire.AnswersNotHere || o.Trust != appwire.TrustAsksFirst || o.Kind != appwire.OrderKindOrder {
		t.Fatalf("the new order = %+v", o)
	}
	if o.Title != "Draft the release notes from last week's done tasks" || !strings.Contains(o.When, "Monday at 09:00") {
		t.Fatalf("title %q, when %q", o.Title, o.When)
	}
	if len(o.NextRuns) != appwire.OrderNextRunsMost || o.FiresAt != nil {
		t.Fatalf("a proposed order's preview = %v, fires at %v", o.NextRuns, o.FiresAt)
	}
	for i, at := range o.NextRuns {
		if at.Weekday() != time.Monday && at.In(time.Local).Weekday() != time.Monday {
			t.Fatalf("run %d is not a Monday: %v", i, at)
		}
		if i > 0 && at.Sub(o.NextRuns[i-1]) < 6*24*time.Hour {
			t.Fatalf("runs a week apart: %v", o.NextRuns)
		}
	}
	if due, _ := store.Due(time.Now().Add(30 * 24 * time.Hour)); len(due) != 0 {
		t.Fatalf("a proposed order is due: %+v", due)
	}
	// Switching it on is ratify, and it then has a time it fires.
	trusted := appwire.TrustTrusted
	on, err := backend.RatifyOrder(o.ID, &appwire.OrderEdits{Trust: &trusted})
	if err != nil || on.State != appwire.OrderActive || on.FiresAt == nil || on.Trust != appwire.TrustTrusted || len(on.NextRuns) == 0 {
		t.Fatalf("switched on = %+v, %v", on, err)
	}
}

func TestAnOrderWithAWhenNobodyCanReadIsNotMade(t *testing.T) {
	backend, _, store := ordersBackend(t)
	for _, when := range []string{"every Monday", "sometimes", "at yesterday 09:00"} {
		if _, err := backend.CreateOrder(appwire.OrderCreate{When: when, Does: "x", Workstream: "w"}); err == nil {
			t.Fatalf("an order was made with when %q", when)
		}
	}
	if all, _ := store.List(); len(all) != 0 {
		t.Fatalf("a refused order was kept: %+v", all)
	}
}

func TestOrdersPreviewIsTheClocksArithmetic(t *testing.T) {
	backend, _, _ := ordersBackend(t)
	p, err := backend.PreviewOrder("every 0 9 1 * *")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(p.When, "1st of every month") || len(p.NextRuns) != 3 || p.NextRuns[0].Day() != 1 {
		t.Fatalf("preview = %+v", p)
	}
	once, err := backend.PreviewOrder("in 2h")
	if err != nil || len(once.NextRuns) != 1 {
		t.Fatalf("a one-time preview = %+v, %v", once, err)
	}
	if _, err := backend.PreviewOrder("whenever"); err == nil {
		t.Fatal("a when nobody can read was previewed")
	}
}

// A RUN'S OWN OUTCOME RIDES BESIDE ITS RESULT, so "your call" and "stopped"
// are not read as a run that did not finish.
func TestAnOrderRunSaysItsOwnOutcome(t *testing.T) {
	for outcome, result := range map[automation.Outcome]string{
		automation.OutcomeYourCall: appwire.ResultIncomplete, automation.OutcomeStopped: appwire.ResultIncomplete,
		automation.OutcomeDone: appwire.ResultOK,
	} {
		v := orderRunView(automation.Run{ID: 7, Phase: automation.PhaseOver, Outcome: outcome, Finished: time.Now()})
		if v.Outcome != string(outcome) || v.Result != result {
			t.Fatalf("%s: %+v", outcome, v)
		}
	}
	if v := orderRunView(automation.Run{ID: 8, Phase: automation.PhaseRunning}); v.Outcome != "" {
		t.Fatalf("a running run has an outcome: %+v", v)
	}
}

// AN ORGANIZATION'S STANDING ORDER IS NEVER MADE ON A PERSON'S COMPUTER (E4
// F0): the clock here would run it as a general agent with this person's shell
// over their whole home. orders.create refuses it, saying where such orders
// run, and keeps nothing.
func TestAnOrganizationsOrderIsNotMadeOnThisComputer(t *testing.T) {
	backend, _, store := ordersBackend(t)
	_, err := backend.CreateOrder(appwire.OrderCreate{When: "every 1h", Does: "Check Pantry app for tasks due today.", Workstream: "org:conn-1/ws_pantry"})
	var wire *appwire.Error
	if !errors.As(err, &wire) || wire.Code != appwire.CodeBadScope || wire.Message != automation.LineOrgWorkstream {
		t.Fatalf("an organization's order was made here: %v", err)
	}
	if all, _ := store.List(); len(all) != 0 {
		t.Fatalf("a refused order was kept: %+v", all)
	}
}

func TestMorningBriefRatificationRetainsItsProjectReadScope(t *testing.T) {
	backend, _, store := ordersBackend(t)
	order, err := backend.CreateOrder(appwire.OrderCreate{
		Title: "Morning brief", When: "every 24h", Workstream: "ws_pantry", Does: automation.MorningBriefStarter,
	})
	if err != nil {
		t.Fatal(err)
	}
	saved, err := store.Get(order.ID)
	if err != nil || saved.Action.MorningBriefProject != "ws_pantry" || saved.Status != automation.StatusProposed {
		t.Fatalf("proposed Morning brief did not keep its scope: %v", err)
	}
	other := "ws_elsewhere"
	if _, err := backend.RatifyOrder(order.ID, &appwire.OrderEdits{Workstream: &other}); err == nil {
		t.Fatal("ratification moved the brief's read scope to a different project")
	}
	if _, err := backend.RatifyOrder(order.ID, nil); err != nil {
		t.Fatal(err)
	}
	saved, err = store.Get(order.ID)
	if err != nil || saved.Action.MorningBriefProject != "ws_pantry" || saved.Status != automation.StatusActive {
		t.Fatalf("ratified Morning brief lost its scope: %v", err)
	}
	custom, err := backend.CreateOrder(appwire.OrderCreate{
		Title: "Morning brief", When: "every 24h", Workstream: "ws_pantry", Does: "Send an update.",
	})
	if err != nil {
		t.Fatal(err)
	}
	saved, err = store.Get(custom.ID)
	if err != nil || saved.IsMorningBrief() {
		t.Fatalf("an unrelated order title inherited the starter's scope: %v", err)
	}
}

// A REMINDER MADE FROM A WORKSTREAM says its line once, at its time: it is
// proposed like every order, does no work, and so never asks before it fires.
func TestAReminderMadeFromAWorkstreamSaysItsLine(t *testing.T) {
	backend, _, store := ordersBackend(t)
	o, err := backend.CreateOrder(appwire.OrderCreate{Kind: appwire.OrderKindReminder, When: "in 2h", Does: "Send the venue the final head count.", Workstream: "ws_party"})
	if err != nil {
		t.Fatal(err)
	}
	if o.Kind != appwire.OrderKindReminder || o.State != appwire.OrderProposed || o.Does != "Send the venue the final head count." || o.Trust != appwire.TrustTrusted || o.AnswersIn != appwire.AnswersNotHere {
		t.Fatalf("the reminder = %+v", o)
	}
	a, err := store.Get(o.ID)
	if err != nil || a.Kind() != automation.KindReminder || a.Action.Do != "" || a.Schedule.Repeats() {
		t.Fatalf("stored %+v, %v", a, err)
	}
}

// A WATCH MADE FROM A WORKSTREAM looks on its rhythm at what it was given and
// says its line when its condition turns true.
func TestAWatchMadeFromAWorkstreamLooksOnItsRhythm(t *testing.T) {
	backend, _, store := ordersBackend(t)
	o, err := backend.CreateOrder(appwire.OrderCreate{
		Kind: appwire.OrderKindWatch, When: "every 1h", Does: "The venue answered.", Workstream: "ws_party",
		Condition: "a reply from the venue is in the folder", Look: &appwire.OrderLook{Files: "venue/*.txt"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if o.Kind != appwire.OrderKindWatch || o.Condition != "a reply from the venue is in the folder" || o.Does != "The venue answered." {
		t.Fatalf("the watch = %+v", o)
	}
	a, _ := store.Get(o.ID)
	if a.Look == nil || a.Look.Files != "venue/*.txt" || a.Action.Say != "The venue answered." || !a.Schedule.Repeats() {
		t.Fatalf("stored %+v", a)
	}
	for _, bad := range []appwire.OrderCreate{
		{Kind: appwire.OrderKindWatch, When: "in 2h", Does: "x", Workstream: "w", Condition: "c", Look: &appwire.OrderLook{Files: "*"}},
		{Kind: appwire.OrderKindWatch, When: "every 1h", Does: "x", Workstream: "w", Condition: "c"},
	} {
		if _, err := backend.CreateOrder(bad); err == nil {
			t.Fatalf("a watch was made from %+v", bad)
		}
	}
}

// firedReminder makes a workstream reminder, switches it on and has the
// clock's store record it said its line.
func firedReminder(t *testing.T, backend *appBackend, store *automation.Store, line string) (appwire.Order, automation.Run) {
	t.Helper()
	o, err := backend.CreateOrder(appwire.OrderCreate{Kind: appwire.OrderKindReminder, When: "in 1m", Does: line, Workstream: "ws_party"})
	if err != nil {
		t.Fatal(err)
	}
	a, err := store.Ratify(o.ID)
	if err != nil {
		t.Fatal(err)
	}
	run, err := store.Take(a, a.Next)
	if err != nil {
		t.Fatal(err)
	}
	run.Phase, run.Outcome, run.Line = automation.PhaseOver, automation.OutcomeDone, line
	if err := store.Finish(run); err != nil {
		t.Fatal(err)
	}
	return o, run
}

// A FIRED REMINDER NEEDS THE PERSON: its results are said nowhere but its own
// row, so its line waits in the Inbox until it is dismissed, and a dismissed
// one stays out across a restart.
func TestAFiredWorkstreamReminderWaitsInTheInbox(t *testing.T) {
	backend, _, store := ordersBackend(t)
	o, _ := firedReminder(t, backend, store, "Send the venue the final head count.")
	waiting, _, err := backend.ListInbox(appwire.InboxWaiting, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(waiting) != 1 || waiting[0].Ask.Title != "Send the venue the final head count." || waiting[0].Ask.Subject == nil || waiting[0].Ask.Subject.Ref != o.ID {
		t.Fatalf("waiting = %+v", waiting)
	}
	if err := backend.DismissInbox(waiting[0].ID); err != nil {
		t.Fatal(err)
	}
	if waiting, _, _ = backend.ListInbox(appwire.InboxWaiting, ""); len(waiting) != 0 {
		t.Fatalf("a dismissed reminder still waits: %+v", waiting)
	}
	// A restart keeps the dismissal: a fresh Inbox reads the same file.
	backend.newAppInbox(backend.inbox.next)
	if waiting, _, _ = backend.ListInbox(appwire.InboxWaiting, ""); len(waiting) != 0 {
		t.Fatalf("a dismissed reminder came back: %+v", waiting)
	}
}

// Work that answers nowhere is the workstream's task, not an Inbox line, and
// a watch that looked and found nothing is not news.
func TestOnlyASaidLineWaitsInTheInbox(t *testing.T) {
	backend, _, store := ordersBackend(t)
	o, err := backend.CreateOrder(appwire.OrderCreate{
		Kind: appwire.OrderKindWatch, When: "every 1h", Does: "The venue answered.", Workstream: "ws_party",
		Condition: "a reply is in the folder", Look: &appwire.OrderLook{Files: "venue/*.txt"},
	})
	if err != nil {
		t.Fatal(err)
	}
	a, _ := store.Ratify(o.ID)
	run, _ := store.Take(a, a.Next)
	run.Phase, run.Outcome, run.Line = automation.PhaseOver, automation.OutcomeQuiet, "not yet"
	if err := store.Finish(run); err != nil {
		t.Fatal(err)
	}
	if waiting, _, _ := backend.ListInbox(appwire.InboxWaiting, ""); len(waiting) != 0 {
		t.Fatalf("a quiet look waits: %+v", waiting)
	}
}

// A watch's later quiet look does not take back the line it said.
func TestAWatchsLineWaitsThroughItsQuietLooks(t *testing.T) {
	backend, _, store := ordersBackend(t)
	o, err := backend.CreateOrder(appwire.OrderCreate{
		Kind: appwire.OrderKindWatch, When: "every 1h", Does: "The venue answered.", Workstream: "ws_party",
		Condition: "a reply is in the folder", Look: &appwire.OrderLook{Files: "venue/*.txt"},
	})
	if err != nil {
		t.Fatal(err)
	}
	a, _ := store.Ratify(o.ID)
	for _, outcome := range []automation.Outcome{automation.OutcomeDone, automation.OutcomeQuiet} {
		a, _ = store.Get(a.ID)
		run, err := store.Take(a, a.Next)
		if err != nil {
			t.Fatal(err)
		}
		run.Phase, run.Outcome, run.Line = automation.PhaseOver, outcome, "The venue answered."
		if err := store.Finish(run); err != nil {
			t.Fatal(err)
		}
		if waiting, _, _ := backend.ListInbox(appwire.InboxWaiting, ""); len(waiting) != 1 || !strings.Contains(waiting[0].Ask.Reason, "a reply is in the folder") {
			t.Fatalf("after a %s look: %+v", outcome, waiting)
		}
	}
}
