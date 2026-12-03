package topics

import (
	"testing"

	ab "github.com/Agent-Field/codeaf/internal/afibrain"
	"github.com/Agent-Field/codeaf/internal/afibrain/store"
)

// A signal may resolve its thread, but never one that still waits on you:
// an open Ask or a next step of yours keeps it open, and the refusal says why.
func TestApplyResolvesOnlyAThreadThatNoLongerWaitsOnYou(t *testing.T) {
	r := newRig(t)
	me := ab.ScopePersonal
	spec := r.apply(me, Update{Key: "commit:spec", Kind: ab.KindCommitment, Title: "Pricing spec",
		Next: ab.Next{Step: "Send the spec", Owner: ab.OwnerMe}})

	kept := r.apply(me, Update{Key: "commit:spec", Kind: ab.KindCommitment, Resolve: true,
		Facts: []store.FactInput{{Slot: "status", Value: "drafted"}}})
	if !kept.Topic.State.Open() || kept.Resolved || kept.CloseRefused == "" {
		t.Fatalf("your own next step was closed: %+v", kept)
	}

	done := r.apply(me, Update{Key: "commit:spec", Kind: ab.KindCommitment, Resolve: true,
		Next: ab.Next{Step: "Raj reads the spec", Owner: "@raj"}, Facts: []store.FactInput{{Slot: "status", Value: "done"}}})
	if done.Topic.ID != spec.Topic.ID || done.Topic.State != ab.StateResolved || !done.Resolved || done.Topic.ClosedAt == nil {
		t.Fatalf("the done mail did not resolve the thread: %+v", done)
	}

	uber := r.apply(me, Update{Key: "expense:uber", Kind: ab.KindExpense, Title: "Uber C$23.40",
		Question: "Business or personal?", Options: []string{"Business", "Personal"}})
	asked := r.apply(me, Update{Key: "expense:uber", Kind: ab.KindExpense, Resolve: true})
	if asked.Topic.ID != uber.Topic.ID || !asked.Topic.State.Open() || asked.Resolved || asked.CloseRefused == "" {
		t.Fatalf("a thread with an open Ask was closed: %+v", asked)
	}

	trip := r.apply(me, Update{Key: "booking:B1", Kind: ab.KindTravel, Title: "Boston trip", Resolve: true,
		Next: ab.Next{Step: "Fly", Owner: ab.OwnerMe, DueAt: &r.now}})
	if trip.Topic.State != ab.StateResolved {
		t.Fatalf("a trip whose flight is an appointment stayed %s", trip.Topic.State)
	}

	receipt := r.apply(me, Update{Key: "expense:stripe", Kind: ab.KindExpense, Title: "Stripe receipt", Resolve: true,
		Facts: []store.FactInput{{Slot: "amount", Value: "US$49.00"}}})
	if !receipt.Created || receipt.Topic.State != ab.StateResolved {
		t.Fatalf("a filed receipt stayed open: %+v", receipt.Topic)
	}
}
