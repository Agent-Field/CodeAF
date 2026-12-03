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

// An Ask carries the flags raised while it was open: answering it spends
// them. A flag raised after an earlier Ask was answered is new need, and
// comes due with its deadline like any other.
func TestAFlagAfterAnAnsweredAskStillComesDue(t *testing.T) {
	ctx := context.Background()
	r := newRig(t)
	me := ab.ScopePersonal
	fri := time.Date(2026, 12, 11, 17, 0, 0, 0, toronto)
	filing := ab.Next{Step: "File the form", Owner: ab.OwnerAfi, DueAt: &fri}
	answer := func(id string) {
		t.Helper()
		asks, err := r.st.AsksOf(ctx, me, id)
		if err != nil || len(asks) != 1 {
			t.Fatalf("asks %v %v", asks, err)
		}
		if _, err := r.st.AnswerAsk(ctx, me, asks[0].ID, "Online"); err != nil {
			t.Fatal(err)
		}
	}

	r.now = time.Date(2026, 12, 7, 9, 0, 0, 0, toronto) // Mon
	before := r.apply(me, Update{Key: "form:renewal", Kind: ab.KindGeneric, Title: "Permit renewal", At: r.now, NeedsYou: true,
		Question: "Renew online or by mail?", Options: []string{"Online", "By mail"}})
	r.flag(me, before.Topic.ID, "m-renewal-1")
	r.now = r.now.Add(time.Hour)
	answer(before.Topic.ID)
	r.now = time.Date(2026, 12, 8, 9, 0, 0, 0, toronto) // Tue: new need, after the answer
	r.apply(me, Update{Key: "form:renewal", Kind: ab.KindGeneric, At: r.now, NeedsYou: true, Deadline: &fri, Next: filing})
	r.flag(me, before.Topic.ID, "m-renewal-2")

	carried := r.apply(me, Update{Key: "form:lease", Kind: ab.KindGeneric, Title: "Lease form", At: r.now, NeedsYou: true, Deadline: &fri, Next: filing,
		Question: "Sign online or on paper?", Options: []string{"Online", "On paper"}})
	r.flag(me, carried.Topic.ID, "m-lease")
	r.now = time.Date(2026, 12, 9, 9, 0, 0, 0, toronto) // Wed: answering spends the flag it carried
	answer(carried.Topic.ID)

	r.now = time.Date(2026, 12, 11, 8, 0, 0, 0, toronto) // Fri: the deadline's day
	if st, listed := r.sweptState(me, before.Topic.ID); st != ab.StateWaitingYou || !listed {
		t.Fatalf("a flag raised after the Ask was answered is %s, listed %v; want waiting_you in Needs you", st, listed)
	}
	if st, listed := r.sweptState(me, carried.Topic.ID); st == ab.StateWaitingYou || listed {
		t.Fatalf("a flag the answered Ask carried came back: %s, listed %v", st, listed)
	}
}

// A deadline backs triage's needs-you flag only while it is ahead: once
// it has passed (gold, never red, §14.6) a flag with nothing else behind
// it stops holding the thread on you, and a later flag can't raise it on
// that deadline. The thread stays open until it expires (§1). An open Ask
// still holds its thread on you past the deadline.
func TestAPassedDeadlineStopsBackingTheFlag(t *testing.T) {
	r := newRig(t)
	me := ab.ScopePersonal
	r.now = time.Date(2026, 12, 7, 9, 0, 0, 0, toronto) // Mon
	due := time.Date(2026, 12, 7, 17, 0, 0, 0, toronto)
	flagged := r.apply(me, Update{Key: "form:renewal", Kind: ab.KindGeneric, Title: "Permit renewal", At: r.now, NeedsYou: true, Deadline: &due})
	r.flag(me, flagged.Topic.ID, "m-renewal")
	asked := r.apply(me, Update{Key: "form:lease", Kind: ab.KindGeneric, Title: "Lease form", At: r.now, NeedsYou: true, Deadline: &due,
		Question: "Sign online or on paper?", Options: []string{"Online", "On paper"}})
	if st, listed := r.sweptState(me, flagged.Topic.ID); st != ab.StateWaitingYou || !listed {
		t.Fatalf("a flag due today is %s, listed %v; want waiting_you in Needs you", st, listed)
	}

	r.now = time.Date(2026, 12, 7, 18, 0, 0, 0, toronto) // the deadline passed an hour ago
	if st, listed := r.sweptState(me, flagged.Topic.ID); st == ab.StateWaitingYou || !st.Open() || listed {
		t.Fatalf("past its deadline the flagged thread is %s, listed %v; want open and off Needs you", st, listed)
	}
	again := r.apply(me, Update{Key: "form:renewal", Kind: ab.KindGeneric, At: r.now, NeedsYou: true})
	r.flag(me, flagged.Topic.ID, "m-renewal-2")
	if again.Topic.State == ab.StateWaitingYou {
		t.Fatal("a flag backed only by a passed deadline put the thread back on you")
	}
	if st, listed := r.sweptState(me, flagged.Topic.ID); st == ab.StateWaitingYou || listed {
		t.Fatalf("the sweep raised a flag backed only by a passed deadline: %s, listed %v", st, listed)
	}
	if st, listed := r.sweptState(me, asked.Topic.ID); st != ab.StateWaitingYou || !listed {
		t.Fatalf("an open Ask past its deadline is %s, listed %v; want waiting_you in Needs you", st, listed)
	}
}
