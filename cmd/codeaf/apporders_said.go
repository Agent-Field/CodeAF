package main

// ── codeaf app: A FIRED REMINDER, AND A WATCH THAT SPOKE, NEED THE PERSON ────
//
// An order that answers nowhere ([automation.ScopeNotHere], every order a
// workstream makes) says its results on its own row and nowhere else. For
// work that is enough: the desk makes each run the workstream's task. A
// reminder's line or a watch's news is said TO the person, so it waits in the
// Inbox (Needs you) as one item per order, its latest line, until the person
// dismisses it.
//
// The Inbox is not a second store: the item is read off the order's last run
// every time the store changes, as a Library choice is read off the Library.
// Only a dismissal is kept, in the app's file ([appStateFile.OrderSaidDismissed]),
// so a dismissed line stays out across a restart and the next line opens.
//
// THE SAME LINE IS AFI'S CURRENT TRUTH IN TODAY (internal/afibrain/orderline):
// one thread per order, its fact the line it last said, updated in place.
// Dismissed in either place it is gone from both: the Inbox's dismissal closes
// the thread, and a thread the person dismissed or closed in Today is kept as
// the Inbox's dismissal of that run.

import (
	"context"
	"strconv"
	"strings"
	"sync"

	"github.com/Agent-Field/codeaf/internal/afibrain/orderline"
	"github.com/Agent-Field/codeaf/internal/appwire"
	"github.com/Agent-Field/codeaf/internal/automation"
	"github.com/Agent-Field/codeaf/internal/redact"
)

// appOrderSaidPrefix begins the ask id of an order's said line; the run's id
// follows. Its Inbox item's agent is "order:" and the order's id.
const appOrderSaidPrefix = "said-"

// appOrderSaidOwner begins the Inbox's owner part of an order's said line;
// the order's id follows.
const appOrderSaidOwner = "order:"

// appOrderSaidAgent is the Inbox's owner part for an order's said line.
func appOrderSaidAgent(order string) string { return appOrderSaidOwner + order }

// appOrderSaidMu holds a sync and a dismissal apart, so a sync that read the
// dismissals just before one was kept cannot open the dismissed line again.
var appOrderSaidMu sync.Mutex

// appOrderSaidRuns is how far back an order's history is read for the line
// it last said: a watch's quiet looks since then do not take it back.
const appOrderSaidRuns = 50

// orderSays reports whether a says lines to the person that have no other
// place to be said: a reminder, or a watch that speaks a line, answering
// nowhere.
func orderSays(a automation.Automation) bool {
	return a.AnswersIn == automation.ScopeNotHere && strings.TrimSpace(a.Action.Say) != "" &&
		(a.Kind() == automation.KindReminder || a.Kind() == automation.KindWatch)
}

// orderLastSaid is the newest run of a that said its line, if any.
func orderLastSaid(store *automation.Store, a automation.Automation) (automation.Run, bool) {
	if a.Last == nil {
		return automation.Run{}, false
	}
	if a.Last.News() && a.Last.Outcome == automation.OutcomeDone {
		return *a.Last, true
	}
	runs, err := store.Runs(a.ID, appOrderSaidRuns)
	if err != nil {
		return automation.Run{}, false
	}
	for _, run := range runs {
		if run.News() && run.Outcome == automation.OutcomeDone {
			return run, true
		}
	}
	return automation.Run{}, false
}

// appOrderSaidItem is an order's said line as an Inbox item.
func (b *appBackend) appOrderSaidItem(a automation.Automation, run automation.Run) appwire.InboxItem {
	ask := appwire.Ask{
		ID: appOrderSaidPrefix + strconv.FormatInt(run.ID, 10), Agent: appOrderSaidAgent(a.ID), Kind: appwire.AskQuestion,
		Title: redact.Secrets(strings.TrimSpace(firstNonEmptyString(run.Line, a.Action.Say))),
		// A watch's account of what it saw: the judgment and the look.
		Detail:  redact.Secrets(strings.TrimSpace(run.Detail)),
		Subject: &appwire.AskSubject{Kind: appwire.SubjectAutomation, Ref: a.ID},
		Asked:   run.Finished,
	}
	if a.Kind() == automation.KindWatch && a.Look != nil {
		ask.Reason = "your watch saw: " + a.Look.Condition
	} else {
		ask.Reason = "your reminder: " + a.Title
	}
	at := run.Finished
	if at.IsZero() {
		at = b.now()
	}
	return appwire.InboxItem{
		ID: appInboxID(ask.Agent, ask.ID), Ask: ask, At: at, List: appwire.InboxWaiting, Context: []appwire.Entry{},
		Where: appwire.InboxWhere{Agent: orderAgent(a), Path: []string{a.Title}},
	}
}

// syncOrderSaidInbox opens the latest said line of every order that has one
// not yet dismissed, and moves a line an order no longer says (a newer line
// replaced it, or the order is gone) to done.
func (b *appBackend) syncOrderSaidInbox() {
	in := b.inbox
	store, err := b.ordersOf()
	if in == nil || err != nil {
		return
	}
	appOrderSaidMu.Lock()
	defer appOrderSaidMu.Unlock()
	all, err := store.List()
	if err != nil {
		return
	}
	dismissed := map[string]int64{}
	if b.state != nil {
		if err := b.state.read(func(f *appStateFile) {
			for id, run := range f.OrderSaidDismissed {
				dismissed[id] = run
			}
		}); err != nil {
			return
		}
	}
	brain, ctx := b.afiStore(), context.Background()
	wanted := map[string]appwire.InboxItem{}
	saying := map[string]bool{}
	for _, a := range all {
		if !orderSays(a) {
			continue
		}
		run, ok := orderLastSaid(store, a)
		if !ok || run.ID <= dismissed[a.ID] {
			continue
		}
		item := b.appOrderSaidItem(a, run)
		if brain != nil {
			// The Today thread is a projection: a brain that cannot be
			// written leaves the Inbox as the one place the line waits.
			placed, err := orderline.Put(ctx, brain, orderline.Line{Order: a.ID, Title: a.Title, Text: item.Ask.Title, Run: run.ID, At: item.At})
			if err == nil && placed.Dismissed && b.keepOrderSaidDismissed(a.ID, run.ID) == nil {
				// Dismissed in Today: the Inbox keeps it dismissed too.
				continue
			}
		}
		saying[a.ID] = true
		wanted[item.ID] = item
	}
	if brain != nil {
		// A line no order says any more (dismissed, the order changed or
		// gone, even across a restart) leaves Today.
		if open, err := orderline.Open(ctx, brain); err == nil {
			for _, order := range open {
				// An organization's lines are its server's (apporders_said_org.go).
				if !saying[order] && !strings.HasPrefix(order, orgOrderSaidPrefix) {
					_ = orderline.Close(ctx, brain, order)
				}
			}
		}
	}
	var added []appwire.InboxItem
	var gone []string
	in.locked(func() {
		for id, item := range wanted {
			if in.items[id] != nil {
				continue
			}
			kept := item
			in.items[id] = &kept
			in.order = append(in.order, id)
			added = append(added, item)
		}
		for id := range in.items {
			if strings.HasPrefix(id, appOrderSaidOwner) {
				if _, ok := wanted[id]; !ok {
					gone = append(gone, id)
				}
			}
		}
	})
	for _, item := range added {
		in.next.Emit(appwire.EventInboxAdded, appwire.InboxAddedEvent{Item: item})
	}
	for _, id := range gone {
		b.inboxResolved(id, appwire.Entry{Text: "No longer needed · " + b.now().Format("15:04")})
	}
	if len(added) > 0 {
		b.inboxCounts()
	}
}

// dismissOrderSaid keeps the dismissal of an order's said line in the app's
// file and moves the line to done.
func (b *appBackend) dismissOrderSaid(id, agent, ask string) error {
	order, okOrder := strings.CutPrefix(agent, appOrderSaidOwner)
	run, err := strconv.ParseInt(strings.TrimPrefix(ask, appOrderSaidPrefix), 10, 64)
	if !okOrder || err != nil {
		return appwire.Errorf(appwire.CodeNotFound, "the Inbox item %s is no longer waiting", id)
	}
	appOrderSaidMu.Lock()
	defer appOrderSaidMu.Unlock()
	if err := b.keepOrderSaidDismissed(order, run); err != nil {
		return err
	}
	if brain := b.afiStore(); brain != nil {
		// Only the line dismissed: a newer one already in Today stays.
		_ = orderline.CloseUpTo(context.Background(), brain, order, run)
	}
	b.inbox.locked(func() {
		b.inbox.closing[id] = appwire.AskClosed{Agent: agent, ID: ask, By: appwire.ClosedByApp, Option: appwire.ResolvedDismissed, At: b.now()}
	})
	b.inboxResolved(id, appwire.Entry{Text: appDismissedReceipt(b.now())})
	return nil
}

// keepOrderSaidDismissed keeps in the app's file that an order's lines up to
// run are dismissed, from the Inbox or from Today, so a restart does not open
// them again.
func (b *appBackend) keepOrderSaidDismissed(order string, run int64) error {
	if b.state == nil {
		return nil
	}
	return b.state.write(func(f *appStateFile) error {
		if f.OrderSaidDismissed == nil {
			f.OrderSaidDismissed = map[string]int64{}
		}
		if run > f.OrderSaidDismissed[order] {
			f.OrderSaidDismissed[order] = run
		}
		return nil
	})
}
