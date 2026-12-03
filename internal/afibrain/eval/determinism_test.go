package eval

import (
	"testing"

	ab "github.com/Agent-Field/codeaf/internal/afibrain"
	"github.com/Agent-Field/codeaf/internal/afibrain/wire"
)

// splitTripRun is cleanRun with the trip split over two engine threads that
// carry one signal each: first (the booking) holds the rebooked value,
// second (the rebooking) expired on the old one. first and second are the
// engine ids the run minted for them.
func splitTripRun(t *testing.T, first, second string) Run {
	r := cleanRun(t)
	r.SignalThread = map[string]string{"m-book": "first", "m-rebook": "second", "m-inv": "invoice"}
	r.ThreadIDs = map[string]string{"first": first, "second": second, "invoice": "t2"}
	r.SignalStep = map[string]int{"m-book": 1, "m-rebook": 3, "m-inv": 5}
	r.Pings = nil
	cp := &r.Checkpoints[1]
	cp.Today.Moving = []wire.ThreadRow{tripRow(first, ab.T("Rebooked on "), ab.R(ab.RefFlight, "AC342"))}
	cp.Home = nil
	cp.Threads = map[string]ThreadSnap{
		first:  {ID: first, Key: "first", State: "active", Slots: map[string]string{"outbound": "AC342 Sun 29 Nov 4:20 PM"}},
		second: {ID: second, Key: "second", State: "expired", Slots: map[string]string{"outbound": "AC 7xx Sun 29 Nov 2:57 PM"}},
		"t2":   r.Checkpoints[1].Threads["t2"],
	}
	r.Checkpoints[0].Today.NeedsYou = []wire.ThreadRow{tripRow(first, ab.T("Cancelled, rebook needed"))}
	r.Checkpoints[0].Threads = map[string]ThreadSnap{first: {ID: first, Key: "first", State: "waiting_you"}}
	return r
}

// tripRow is the trip's row under engine id id; its title names the trip,
// not the id.
func tripRow(id string, fact ...ab.Segment) wire.ThreadRow {
	rw := row(id, fact...)
	rw.Title = "Trip"
	return rw
}

// Engine ids are opaque (minted at random per run): the same run under
// other ids scores the same. A truth key that two engine threads carry
// equally must not resolve by which random id sorts first.
func TestScoresDoNotDependOnTheEngineIDsMinted(t *testing.T) {
	a := Decisions(splitTripRun(t, "tp_a", "tp_z"))
	b := Decisions(splitTripRun(t, "tp_z", "tp_a"))
	if a.StateAccuracy != b.StateAccuracy || len(a.Checkpoints[1].StateMiss) != len(b.Checkpoints[1].StateMiss) {
		t.Fatalf("state accuracy %.3f under one set of ids, %.3f under another (%v vs %v)",
			a.StateAccuracy, b.StateAccuracy, a.Checkpoints[1].StateMiss, b.Checkpoints[1].StateMiss)
	}
}

// A cassette replay is deterministic: Diverged names every run that differs
// from the first in what it recorded or how it scored, reading engine ids
// as the opaque names they are.
func TestDivergedNamesReplaysThatDifferBeyondTheirIDs(t *testing.T) {
	same := splitTripRun(t, "tp_z", "tp_a")
	same.Index = 1
	other := splitTripRun(t, "tp_b", "tp_c")
	other.Index = 2
	snap := other.Checkpoints[1].Threads["tp_b"]
	snap.State = "expired"
	other.Checkpoints[1].Threads["tp_b"] = snap
	b := Score([]Run{splitTripRun(t, "tp_a", "tp_z"), same, other})
	if got := Diverged(b); len(got) != 1 || got[0] != 2 {
		t.Fatalf("diverged %v, want [2]: run 1 differs only in its ids", got)
	}
}

// Minted ids that are not threads (an Ask's) are names too: two replays
// whose Asks differ only in their minted ids agree.
func TestDivergedReadsMintedAskIDsAsNames(t *testing.T) {
	a := splitTripRun(t, "tp_00000000000000000000", "tp_ffffffffffffffffffff")
	a.Asks = []AskShow{{ID: "ak_0123456789abcdef0123", ThreadID: "t2", Question: "Pay it?", Shown: 1}}
	b := splitTripRun(t, "tp_ffffffffffffffffffff", "tp_00000000000000000000")
	b.Index = 1
	b.Asks = []AskShow{{ID: "ak_fedcba9876543210fedc", ThreadID: "t2", Question: "Pay it?", Shown: 1}}
	if got := Diverged(Score([]Run{a, b})); len(got) != 0 {
		t.Fatalf("diverged %v: the runs differ only in minted ids", got)
	}
	b.Asks[0].Shown = 2
	if got := Diverged(Score([]Run{a, b})); len(got) != 1 {
		t.Fatalf("diverged %v: an Ask shown twice is a real difference", got)
	}
}
