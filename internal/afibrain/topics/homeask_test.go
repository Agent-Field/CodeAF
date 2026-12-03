package topics

import (
	"context"
	"testing"
	"time"

	ab "github.com/Agent-Field/codeaf/internal/afibrain"
	"github.com/Agent-Field/codeaf/internal/afibrain/store"
)

// A channel proposal is a question in the home chat (AFI-ARCHITECTURE §1,
// "Earning a channel"). It is anchored on a thread the person recognizes,
// but it is not that thread's question: the thread keeps its own state and
// stays out of Needs you and Still open (Today's rows are threads), before
// and after the answer. The question waits in the home chat.
func TestAChannelProposalDoesNotMakeItsAnchorNeedYou(t *testing.T) {
	ctx := context.Background()
	r := newRig(t)
	me := ab.ScopePersonal
	due := r.now.Add(72 * time.Hour)
	a := r.apply(me, Update{Key: "mtg:review", Kind: ab.KindMeetingPrep, Title: "Design review",
		Next: ab.Next{Step: "Design review", Owner: ab.OwnerAfi, DueAt: &due}})
	before := a.Topic.State
	ask, err := r.st.OpenAsk(ctx, me, a.Topic.Rev, store.Ask{TopicID: a.Topic.ID, Kind: store.AskChannelCreate,
		Question: "3 events threads have no channel yet. Start #events?", Options: []string{"Start #events", "Not now"}})
	if err != nil {
		t.Fatal(err)
	}
	got, _ := r.st.GetTopic(ctx, me, a.Topic.ID)
	if got.State != before || got.NeedsYou != 0 {
		t.Fatalf("the proposal moved its anchor: %s (was %s), needs you %d", got.State, before, got.NeedsYou)
	}
	today, err := r.svc.Today(ctx, me, r.now)
	if err != nil || has(ids(today.NeedsYou), a.Topic.ID) {
		t.Fatalf("the anchor is in Needs you: %v %v", ids(today.NeedsYou), err)
	}
	r.advance(30 * time.Hour)
	if today, _ = r.svc.Today(ctx, me, r.now); len(today.StillOpen) != 0 || has(ids(today.NeedsYou), a.Topic.ID) {
		t.Fatalf("an aged proposal became a row of its anchor: %+v %v", today.StillOpen, ids(today.NeedsYou))
	}
	if _, err := r.st.AnswerAsk(ctx, me, ask.ID, "Start #events"); err != nil {
		t.Fatal(err)
	}
	if got, _ = r.st.GetTopic(ctx, me, a.Topic.ID); got.State != before {
		t.Fatalf("answering the proposal moved its anchor to %s", got.State)
	}
}

// The proposal is the home chat's question: when its anchor thread resolves,
// the question stays open for the person to answer.
func TestAChannelProposalOutlivesItsAnchor(t *testing.T) {
	ctx := context.Background()
	r := newRig(t)
	me := ab.ScopePersonal
	a := r.apply(me, Update{Key: "inc:api", Kind: ab.KindIncident, Title: "api 5xx",
		Facts: []store.FactInput{{Slot: "status", Value: "5xx at 40%"}}})
	ask, err := r.st.OpenAsk(ctx, me, a.Topic.Rev, store.Ask{TopicID: a.Topic.ID, Kind: store.AskChannelCreate,
		Question: "3 code threads have no channel yet. Start #code?", Options: []string{"Start #code", "Not now"}})
	if err != nil {
		t.Fatal(err)
	}
	r.advance(20 * time.Minute)
	done := r.apply(me, Update{Key: "inc:api", Kind: ab.KindIncident, Resolve: true,
		Facts: []store.FactInput{{Slot: "status", Value: "resolved"}}})
	if done.Topic.State != ab.StateResolved {
		t.Fatalf("the anchor's proposal kept it open: %s (%s)", done.Topic.State, done.CloseRefused)
	}
	if got, err := r.st.GetAsk(ctx, me, ask.ID); err != nil || !got.Open() {
		t.Fatalf("the proposal closed with its anchor: %+v %v", got, err)
	}
}
