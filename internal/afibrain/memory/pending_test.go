package memory

import (
	"testing"

	"github.com/Agent-Field/codeaf/internal/afibrain"
	"github.com/Agent-Field/codeaf/internal/afibrain/store"
)

// AFI-ARCHITECTURE §14.8 (owner, 3 Dec): a record the engine would file
// stays open only when typed evidence shows a decision on it is pending.
// The sender asking for a choice is kept by triage (a question with
// options is never filed); these pin a stated policy and the case with no
// evidence.

func pending(t *testing.T, st *store.Store, kind afibrain.Kind) string {
	t.Helper()
	why, err := DecisionPending(bg, st, me, kind)
	if err != nil {
		t.Fatal(err)
	}
	return why
}

func TestARecordWithNoEvidenceOfADecisionIsFiled(t *testing.T) {
	st, _ := openStore(t, t0)
	if _, err := st.RecordPolicy(bg, me, DismissPolicy(afibrain.KindExpense, "Ride Co <receipts@ride.test>")); err != nil {
		t.Fatal(err)
	}
	if why := pending(t, st, afibrain.KindExpense); why != "" {
		t.Fatalf("pending %q with no filing policy", why)
	}
}

// A stated policy decides: "ask me before filing these" keeps them open,
// "file them" files them, and a policy on one kind says nothing of another.
func TestAStatedPolicyDecides(t *testing.T) {
	for _, c := range []struct {
		effect string
		kind   afibrain.Kind
		want   bool
	}{
		{store.EffectAsk, afibrain.KindExpense, true},
		{store.EffectAsk, afibrain.KindTravel, false},
		{store.EffectAct, afibrain.KindExpense, false},
	} {
		st, _ := openStore(t, t0)
		if _, err := st.RecordPolicy(bg, me, FilePolicy(afibrain.KindExpense, c.effect)); err != nil {
			t.Fatal(err)
		}
		if got := pending(t, st, c.kind) != ""; got != c.want {
			t.Errorf("expense policy %s, a %s: pending %v, want %v", c.effect, c.kind, got, c.want)
		}
	}
}
