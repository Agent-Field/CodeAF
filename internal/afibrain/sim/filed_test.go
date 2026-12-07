package sim_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/Agent-Field/codeaf/internal/afibrain/sim"
)

// A paid confirmation is filed unless a decision is pending
// (AFI-ARCHITECTURE §14.8). The simulator stores no filing policy and its
// people have no history of answering one, so the only typed evidence of a
// pending decision is the sender asking for one. An expense whose body asks
// nothing is filed when it arrives: no Ask, nobody needed, and the
// correct triage closes it.
func TestAnExpenseWhoseBodyAsksNothingIsFiled(t *testing.T) {
	seen := 0
	for _, p := range sim.PersonaIDs() {
		ev, err := gen(t, sim.Options{Persona: p, Days: sim.HorizonMonth, Seed: 3}).Eval()
		if err != nil {
			t.Fatal(err)
		}
		for _, s := range ev.Signals {
			var tr struct {
				Kind     string  `json:"kind"`
				Question *string `json:"question"`
				Close    *string `json:"close"`
				Next     *struct {
					Owner string `json:"owner"`
				} `json:"next"`
			}
			if len(s.Triage) == 0 || json.Unmarshal(s.Triage, &tr) != nil || tr.Kind != "expense" {
				continue
			}
			if strings.Contains(s.Signal.Body, "?") || tr.Next != nil {
				continue // the sender asks, or the case waits on someone
			}
			seen++
			if s.Label.NeedsYou || s.Label.AskNeeded || tr.Question != nil {
				t.Errorf("%s %s: %q asks nothing, yet the truth puts a question to the person", p, s.ID(), s.Signal.Body)
			}
			if tr.Close == nil || *tr.Close != "resolved" || !s.Label.Resolves {
				t.Errorf("%s %s: %q asks nothing and is not filed", p, s.ID(), s.Signal.Body)
			}
		}
	}
	if seen == 0 {
		t.Fatal("no expense that asks nothing was generated")
	}
}
