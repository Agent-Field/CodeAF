package sim_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/Agent-Field/codeaf/internal/afibrain/sim"
)

// Wrong recorded triage is labelled, and the truth (labels, oracles) is the
// clean run's: only the cassette lies.
func TestTriageNoiseLabelsWrongTriageAndLeavesTheTruthAlone(t *testing.T) {
	o := sim.Options{Persona: "founder", Days: 14, Seed: 13, Scale: 0.3}
	clean := gen(t, o)
	o.TriageNoise = 0.3
	noisy := gen(t, o)
	validate(t, noisy)
	kinds := map[string]int{}
	wrong, thread := 0, 0
	for i, l := range noisy.Signals {
		c := clean.Signals[i]
		if l.ID() != c.ID() {
			t.Fatalf("signal %d: %s vs %s", i, l.ID(), c.ID())
		}
		if l.Truth != nil && !l.Label.Duplicate {
			thread++
		}
		if l.Label.WrongTriage == "" {
			a, _ := json.Marshal(l.Triage)
			b, _ := json.Marshal(c.Triage)
			if string(a) != string(b) {
				t.Errorf("%s: triage changed without a wrong_triage label", l.ID())
			}
			continue
		}
		wrong++
		kinds[strings.Fields(l.Label.WrongTriage)[0]]++
		if l.Truth == nil {
			t.Errorf("%s: wrong triage on a noise signal", l.ID())
		}
	}
	if wrong < thread/10 || wrong > thread/2 {
		t.Errorf("%d wrong of %d thread signals at p=0.3", wrong, thread)
	}
	if len(kinds) < 2 {
		t.Errorf("wrong kinds %v, want a mix of match, supersede and needs_you", kinds)
	}
	a, _ := json.Marshal(clean.Oracles)
	b, _ := json.Marshal(noisy.Oracles)
	if string(a) != string(b) {
		t.Error("triage noise changed the oracles")
	}
}
