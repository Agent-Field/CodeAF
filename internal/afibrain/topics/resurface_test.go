package topics

import (
	"context"
	"testing"
	"time"

	ab "github.com/Agent-Field/codeaf/internal/afibrain"
	"github.com/Agent-Field/codeaf/internal/afibrain/store"
)

// An unanswered Ask resurfaces at most once when a new signal changes the
// thread's facts (AFI-ARCHITECTURE §1, "Still open, never nag"): news while
// it is shown keeps it there a day from the news; after it folds, the first
// change brings it back once; after it folds again, nothing does.
func TestAnAgedAskResurfacesOnceWhenTheFactsChange(t *testing.T) {
	ctx := context.Background()
	r := newRig(t)
	me := ab.ScopePersonal
	q := r.apply(me, Update{Key: "quote:acme", Kind: ab.KindOpportunity, Title: "Acme quote",
		Facts:    []store.FactInput{{Slot: "status", Value: "quote requested"}},
		NeedsYou: true, Question: "Send Acme the quote?", Options: []string{"Send it", "Ask for more time"}})
	if q.AskOpened == nil {
		t.Fatalf("no ask: %+v", q)
	}
	in := func(want bool, why string) {
		t.Helper()
		today, err := r.svc.Today(ctx, me, r.now)
		if err != nil {
			t.Fatal(err)
		}
		if got := has(ids(today.NeedsYou), q.Topic.ID); got != want {
			t.Fatalf("%s: in Needs you = %v, want %v (still open %d)", why, got, want, len(today.StillOpen))
		}
		if folded := len(today.StillOpen) == 1; folded == want {
			t.Fatalf("%s: still open %+v", why, today.StillOpen)
		}
	}
	change := func(v string) {
		r.apply(me, Update{Key: "quote:acme", Kind: ab.KindOpportunity, Facts: []store.FactInput{{Slot: "status", Value: v}}})
	}
	r.advance(20 * time.Hour)
	change("legal review") // news while it is shown: its day restarts
	r.advance(23 * time.Hour)
	in(true, "a change while shown keeps it in Needs you for a day from the change")
	r.advance(2 * time.Hour)
	in(false, "a day after the last change it folds")
	r.advance(5 * time.Hour)
	change("legal signed off") // the one resurfacing
	in(true, "facts changed after it folded")
	r.advance(10 * time.Hour)
	change("countersigned") // still shown: its day restarts
	r.advance(25 * time.Hour)
	in(false, "folded again")
	change("filed")
	in(false, "a change after the one resurfacing does not bring it back")
}

// A restated value is not a change: the Ask stays folded.
func TestARestatedFactDoesNotResurfaceAnAsk(t *testing.T) {
	ctx := context.Background()
	r := newRig(t)
	me := ab.ScopePersonal
	q := r.apply(me, Update{Key: "quote:acme", Kind: ab.KindOpportunity, Title: "Acme quote",
		Facts:    []store.FactInput{{Slot: "status", Value: "quote requested"}},
		NeedsYou: true, Question: "Send Acme the quote?", Options: []string{"Send it", "Ask for more time"}})
	r.advance(30 * time.Hour)
	r.apply(me, Update{Key: "quote:acme", Kind: ab.KindOpportunity, Facts: []store.FactInput{{Slot: "status", Value: "quote requested"}}})
	today, err := r.svc.Today(ctx, me, r.now)
	if err != nil || has(ids(today.NeedsYou), q.Topic.ID) || len(today.StillOpen) != 1 {
		t.Fatalf("a restatement resurfaced the ask: %v %+v %v", ids(today.NeedsYou), today.StillOpen, err)
	}
}
