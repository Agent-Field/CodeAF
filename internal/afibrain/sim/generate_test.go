package sim_test

import (
	"bytes"
	"encoding/json"
	"testing"

	"github.com/Agent-Field/codeaf/internal/afibrain/sim"
	"github.com/Agent-Field/codeaf/internal/afibrain/triage"
)

func gen(t *testing.T, o sim.Options) *sim.Scenario {
	t.Helper()
	sc, err := sim.Generate(o)
	if err != nil {
		t.Fatalf("Generate(%+v): %v", o, err)
	}
	return sc
}

func TestFounderWeekValidatesInTheEvalFormat(t *testing.T) {
	sc := gen(t, sim.Options{Persona: "founder", Days: 7, Seed: 7})
	ev, err := sc.Eval()
	if err != nil {
		t.Fatal(err)
	}
	if err := ev.Validate(); err != nil {
		t.Fatal(err)
	}
	if len(ev.Signals) < 20 {
		t.Errorf("signals = %d, want a real week", len(ev.Signals))
	}
	if len(ev.Oracles) < 7 {
		t.Errorf("oracles = %d, want one per day at least", len(ev.Oracles))
	}
}

func TestGenerationIsDeterministicPerSeed(t *testing.T) {
	o := sim.Options{Persona: "sales", Days: 7, Seed: 11}
	a, b := gen(t, o).JSONL(), gen(t, o).JSONL()
	if !bytes.Equal(a, b) {
		t.Fatal("same seed, different bytes")
	}
	o.Seed = 12
	if bytes.Equal(a, gen(t, o).JSONL()) {
		t.Fatal("different seed, same bytes")
	}
}

// The recorded triage is a cassette the engine decodes as triage.Result.
func TestRecordedTriageDecodesAsTheEnginesResult(t *testing.T) {
	sc := gen(t, sim.Options{Persona: "traveler", Days: 14, Seed: 4, Perturb: []string{"contra"}})
	ev, err := sc.Eval()
	if err != nil {
		t.Fatal(err)
	}
	closes := 0
	for _, s := range ev.Signals {
		if len(s.Triage) == 0 || string(s.Triage) == "null" {
			if !s.Label.RulesDrop {
				t.Fatalf("%s: no triage but not dropped by the rules", s.ID())
			}
			continue
		}
		var r triage.Result
		if err := json.Unmarshal(s.Triage, &r); err != nil {
			t.Fatalf("%s: %v", s.ID(), err)
		}
		if s.Label.Resolves != (r.Close != nil && *r.Close == triage.CloseResolved) {
			t.Fatalf("%s: resolves %v but close %v", s.ID(), s.Label.Resolves, r.Close)
		}
		if s.Label.Resolves {
			closes++
		}
	}
	if closes == 0 {
		t.Fatal("no resolving signal in two weeks of travel")
	}
}
