package topics

import (
	"context"
	"testing"
	"time"

	ab "github.com/Agent-Field/codeaf/internal/afibrain"
)

// flag records, as of r.now, a signal on the thread whose triage said it
// needs you: what the run stores for every signal it files on a thread.
func (r *rig) flag(scope ab.Scope, topicID, ext string) {
	r.t.Helper()
	ctx := context.Background()
	sig, _, err := r.st.InsertSignal(ctx, ab.Signal{Scope: scope, Source: ab.SourceGmail, ExternalID: ext, Version: "1", OccurredAt: r.now, Subject: ext})
	if err != nil {
		r.t.Fatal(err)
	}
	if err := r.st.SetSignalTriage(ctx, scope, sig.ID, []byte(`{"NeedsYou":true}`), topicID); err != nil {
		r.t.Fatal(err)
	}
}

// state sweeps as of r.now and returns the thread's state and whether
// Today lists it in Needs you.
func (r *rig) sweptState(scope ab.Scope, id string) (ab.TopicState, bool) {
	r.t.Helper()
	ctx := context.Background()
	if _, err := r.svc.Sweep(ctx, scope, r.now); err != nil {
		r.t.Fatal(err)
	}
	got, err := r.st.GetTopic(ctx, scope, id)
	if err != nil {
		r.t.Fatal(err)
	}
	today, err := r.svc.Today(ctx, scope, r.now)
	if err != nil {
		r.t.Fatal(err)
	}
	return got.State, has(ids(today.NeedsYou), id)
}

// A thread triage flagged with only a deadline (no step dated for anyone)
// is open but not yet waiting on you while the deadline is days away. The
// sweep brings it into Needs you once the lookahead reaches the deadline,
// whatever open state it waited in.
func TestADeadlineOnlyFlagComesDueWithItsDeadline(t *testing.T) {
	r := newRig(t)
	me := ab.ScopePersonal
	r.now = time.Date(2026, 12, 7, 9, 0, 0, 0, toronto)  // Mon
	due := time.Date(2026, 12, 10, 17, 0, 0, 0, toronto) // Thu
	a := r.apply(me, Update{Key: "form:renewal", Kind: ab.KindGeneric, Title: "Permit renewal", At: r.now, NeedsYou: true, Deadline: &due})
	r.flag(me, a.Topic.ID, "m-renewal")
	if st, listed := r.sweptState(me, a.Topic.ID); st == ab.StateWaitingYou || listed {
		t.Fatalf("a deadline three days out needs you on Monday: %s, listed %v", st, listed)
	}
	r.now = time.Date(2026, 12, 10, 8, 0, 0, 0, toronto) // Thu morning
	if st, listed := r.sweptState(me, a.Topic.ID); st != ab.StateWaitingYou || !listed {
		t.Fatalf("on the deadline's day the flagged thread is %s, listed %v; want waiting_you in Needs you", st, listed)
	}
}
