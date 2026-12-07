package automation

import (
	"strings"
	"testing"
)

// A PLAIN-WORDS WATCH IS WORK: Afi decides how to look at check time, so the
// look is an agent turn under the work rules: it asks first until trusted,
// and its look is carried out by the work runner within the run's limits.
func TestPlainWordsWatchLooksAsWorkAndAsksFirst(t *testing.T) {
	a := watchOn("the venue replied", false)
	a.Look = &Look{Afi: true, Condition: "a reply from the venue arrived"}
	if err := a.Validate(); err != nil {
		t.Fatalf("a plain-words watch is refused: %v", err)
	}
	if !a.AfiLooks() {
		t.Fatal("a look with afi is not Afi's to decide")
	}
	a.Trust = TrustAsksFirst
	if !a.NeedsAsk() {
		t.Fatal("a plain-words watch not yet trusted starts without asking")
	}
	mixed := a
	mixed.Look = &Look{Afi: true, Command: "ls", Condition: "x"}
	if err := mixed.Validate(); err == nil {
		t.Fatal("a plain-words watch that also names a command is kept")
	}
	none := a
	none.Look = &Look{Condition: "x"}
	if err := none.Validate(); err == nil || !strings.Contains(err.Error(), "exactly one") {
		t.Fatalf("a watch with no look and no afi reads %v", err)
	}
}

func TestPlainWordsWatchLookIsAWorkTurnThenJudged(t *testing.T) {
	runner := &fakeRunner{judgments: []Judgment{{Sure: true, Met: true, Line: "it came", USD: 0.002}},
		report: Report{Outcome: OutcomeDone, Line: "looked", Detail: "an email from the venue at 09:12", USD: 0.05}}
	r := startClock(t, runner)
	a := watchOn("the venue replied", false)
	a.Look = &Look{Afi: true, Condition: "a reply from the venue arrived"}
	a, err := r.store.Create(a)
	if err != nil {
		t.Fatal(err)
	}
	r.now(t, a.ID)
	runs := r.settle(t, a.ID, 1)
	if runs[0].Outcome != OutcomeDone || runs[0].Line != "the venue replied" {
		t.Fatalf("the watch reads %+v", runs[0])
	}
	if !strings.Contains(runs[0].Detail, "an email from the venue") {
		t.Fatalf("the look's account is missing from %q", runs[0].Detail)
	}
	if want := 0.05 + 0.002; runs[0].USD < want-1e-9 || runs[0].USD > want+1e-9 {
		t.Fatalf("usd = %v, want %v", runs[0].USD, want)
	}
	if runner.worked.Load() != 1 {
		t.Fatalf("the look was not one work turn: %d", runner.worked.Load())
	}
}
