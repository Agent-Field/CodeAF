package topics

import (
	"context"
	"testing"
	"time"

	ab "github.com/Agent-Field/codeaf/internal/afibrain"
	"github.com/Agent-Field/codeaf/internal/afibrain/store"
)

// Owner decision (AFI-ARCHITECTURE §14.1): a channel proposal lives in the
// home chat only. Opened on a quiet anchor, it puts no row on Today in any
// group, fresh or aged.
func TestAChannelProposalIsNeverATodayRow(t *testing.T) {
	ctx := context.Background()
	r := newRig(t)
	me := ab.ScopePersonal
	a := r.apply(me, Update{Key: "notes:offsite", Kind: ab.KindGeneric, Title: "Offsite notes", At: r.now,
		Facts: []store.FactInput{{Slot: "status", Value: "notes shared"}}})
	r.advance(3 * 24 * time.Hour)
	if _, err := r.st.OpenAsk(ctx, me, a.Topic.Rev, store.Ask{TopicID: a.Topic.ID, Kind: store.AskChannelCreate,
		Question: "3 events topics have no channel yet. Start #events?", Options: []string{"Start #events", "Not now"}}); err != nil {
		t.Fatal(err)
	}
	for _, at := range []time.Duration{0, 30 * time.Hour} {
		r.advance(at)
		today, err := r.svc.Today(ctx, me, r.now)
		if err != nil {
			t.Fatal(err)
		}
		rows := append(ids(today.NeedsYou), ids(today.Moving)...)
		for _, s := range today.StillOpen {
			rows = append(rows, s.Ask.TopicID)
		}
		if has(rows, a.Topic.ID) {
			t.Fatalf("%v after the proposal: its anchor is a Today row (needs you %v, moving %v, still open %+v)",
				at, ids(today.NeedsYou), ids(today.Moving), today.StillOpen)
		}
	}
}

// Owner decision (§14.2): Moving means moved in the last day, for a topic
// in flight, a scheduled one and an fyi one alike.
func TestMovingIsTheLastDayForInFlightScheduledAndFyi(t *testing.T) {
	ctx := context.Background()
	r := newRig(t)
	me := ab.ScopePersonal
	r.now = time.Date(2026, 12, 10, 9, 0, 0, 0, toronto)
	later := r.now.Add(10 * 24 * time.Hour)
	inFlight := r.apply(me, Update{Key: "rfp:northwind", Kind: ab.KindGeneric, Title: "Northwind RFP", At: r.now,
		Next: ab.Next{Step: "Rhea answers", Owner: "@rhea"}})
	scheduled := r.apply(me, Update{Key: "visit:boiler", Kind: ab.KindGeneric, Title: "Boiler visit", At: r.now,
		Next: ab.Next{Step: "Visit", Owner: ab.OwnerAfi, DueAt: &later}})
	fyi := r.apply(me, Update{Key: "cand:lena", Kind: ab.KindGeneric, Title: "Lena K.", At: r.now})
	if inFlight.Topic.State != ab.StateWaitingOthers || scheduled.Topic.State != ab.StateScheduled {
		t.Fatalf("states %s %s, want waiting_others scheduled", inFlight.Topic.State, scheduled.Topic.State)
	}
	all := []string{inFlight.Topic.ID, scheduled.Topic.ID, fyi.Topic.ID}
	for _, id := range all {
		if _, err := r.st.AppendPost(ctx, me, ab.Post{TopicID: id, Author: ab.AuthorAfi, Kind: ab.PostNew}); err != nil {
			t.Fatal(err)
		}
	}
	moving := func(at time.Time) []string {
		today, err := r.svc.Today(ctx, me, at)
		if err != nil {
			t.Fatal(err)
		}
		return ids(today.Moving)
	}
	day := r.now.Add(23 * time.Hour)
	for _, id := range all {
		if !has(moving(day), id) {
			t.Fatalf("news 23h old is not Moving: %s not in %v", id, moving(day))
		}
	}
	past := r.now.Add(25 * time.Hour)
	for _, id := range all {
		if has(moving(past), id) {
			t.Fatalf("news 25h old is still Moving: %s in %v", id, moving(past))
		}
	}
}
