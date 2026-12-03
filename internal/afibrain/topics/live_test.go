package topics

import (
	"testing"

	ab "github.com/Agent-Field/codeaf/internal/afibrain"
	"github.com/Agent-Field/codeaf/internal/afibrain/store"
)

// A signal triaged as one kind can land on an open thread of another (a
// proven match, or the same key): its facts fill only the slots the
// thread's own kind has, and the rest are left out, never a failed write.
func TestFactsLandOnlyInTheThreadKindsSlots(t *testing.T) {
	r := newRig(t)
	opp := r.apply(ab.ScopePersonal, Update{Key: "deal:42", Title: "Pilot deal", Kind: ab.KindOpportunity,
		Facts: []store.FactInput{{Slot: "org", Value: "Northwind"}}}).Topic
	a, err := r.svc.Apply(t.Context(), ab.ScopePersonal, Update{Key: "trip:x", Title: "Trip", Kind: ab.KindTravel, MatchID: opp.ID,
		Facts: []store.FactInput{{Slot: "outbound", Value: "Mon 9 Mar 08:10"}, {Slot: "status", Value: "signed"}}})
	if err != nil {
		t.Fatalf("a fact outside the thread's slots failed the update: %v", err)
	}
	if a.Topic.ID != opp.ID {
		t.Fatalf("landed on %s, want the matched %s", a.Topic.ID, opp.ID)
	}
	if f, ok := a.Topic.CurrentFact("status"); !ok || f.Value != "signed" {
		t.Fatalf("status %+v %v; the slot the kind has is set", f, ok)
	}
	if _, ok := a.Topic.CurrentFact("outbound"); ok {
		t.Fatal("a travel slot was set on an opportunity")
	}
}
