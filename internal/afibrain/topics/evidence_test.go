package topics

import (
	"testing"
	"time"

	ab "github.com/Agent-Field/codeaf/internal/afibrain"
)

// Needs you comes from typed evidence only (AFI-ARCHITECTURE §1): an open
// Ask, your own step due within the lookahead, or a deadline within it. The
// model's needs_you alone, on news with none of these, leaves the thread
// out of Needs you; with a deadline today it needs you.
func TestTheModelsNeedsYouAloneNeverPutsAThreadInNeedsYou(t *testing.T) {
	r := newRig(t)
	me := ab.ScopePersonal
	bare := r.apply(me, Update{Key: "parcel:9", Kind: ab.KindGeneric, Title: "Lamp delivery", NeedsYou: true})
	if bare.Topic.State == ab.StateWaitingYou {
		t.Fatal("needs_you with no Ask, step or deadline put the thread in Needs you")
	}
	in3 := r.now.Add(72 * time.Hour)
	later := r.apply(me, Update{Key: "form:3", Kind: ab.KindGeneric, Title: "Club form", NeedsYou: true, Deadline: &in3})
	if later.Topic.State == ab.StateWaitingYou {
		t.Fatal("a deadline three days out needs you today")
	}
	tonight := time.Date(r.now.Year(), r.now.Month(), r.now.Day(), 22, 0, 0, 0, r.now.Location())
	today := r.apply(me, Update{Key: "form:1", Kind: ab.KindGeneric, Title: "Trip form", NeedsYou: true, Deadline: &tonight})
	if today.Topic.State != ab.StateWaitingYou {
		t.Fatalf("a flagged thread due tonight is %s, want waiting_you", today.Topic.State)
	}
	v, err := r.svc.Today(t.Context(), me, r.now)
	if err != nil {
		t.Fatal(err)
	}
	if got := ids(v.NeedsYou); len(got) != 1 || got[0] != today.Topic.ID {
		t.Fatalf("Needs you %v, want only the thread due tonight", got)
	}
}

// Your step needs you only when it is dated within the lookahead: an
// undated "attend the call" or "receive the parcel" is not due today.
func TestAnUndatedStepOfYoursDoesNotNeedYou(t *testing.T) {
	r := newRig(t)
	me := ab.ScopePersonal
	a := r.apply(me, Update{Key: "mtg:1", Kind: ab.KindMeetingPrep, Title: "Vendor call", Next: ab.Next{Step: "Attend the vendor call", Owner: ab.OwnerMe}})
	if a.Topic.State == ab.StateWaitingYou {
		t.Fatal("an undated step of yours put the thread in Needs you")
	}
}
