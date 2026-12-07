package sim_test

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/Agent-Field/codeaf/internal/afibrain/eval"
	"github.com/Agent-Field/codeaf/internal/afibrain/sim"
)

// regressSpecs are small fresh weeks, outside the corpus, that the engine
// failed before the simulator loop's fixes and passes after them. Each is
// pinned under testdata/regress (afisim -days 7 -scale 0.3 with the seed
// below); afieval -scenario on one replays it.
var regressSpecs = []sim.Options{
	// two different questions read as one re-ask (voice P2 by thread and object)
	{Persona: "freelancer", Days: 7, Seed: 917, Scale: 0.3},
	// "Changed" said on another thread; superseded values that still read current
	{Persona: "founder", Days: 7, Seed: 901, Scale: 0.3},
	// a question with no options made a thread need you
	{Persona: "oncall", Days: 7, Seed: 909, Scale: 0.3, TriageNoise: 0.15},
	// a shared title word proved a wrong match; ignored Asks resurface once
	{Persona: "sales", Days: 7, Seed: 906, Scale: 0.3, Policy: sim.PolicyIgnore, TriageNoise: 0.15},
	// pending channel proposals: one a week, never a thread row
	{Persona: "ea", Days: 7, Seed: 914, Scale: 0.3, Policy: sim.PolicyIgnore},
	// slow answers: an answer that leaves nothing to do resolves; Still open
	{Persona: "traveler", Days: 7, Seed: 927, Scale: 0.3, Policy: sim.PolicySlow, TriageNoise: 0.15},
	// declined channels: an existing area channel takes its late threads
	{Persona: "founder", Days: 7, Seed: 904, Scale: 0.3, Policy: sim.PolicyDecline},
	// an empty question on your own promise kept it in Needs you
	{Persona: "freelancer", Days: 7, Seed: 918, Scale: 0.3, Policy: sim.PolicyIgnore, TriageNoise: 0.15},
}

// Every regress scenario is what its spec generates today, validates, and
// gets full marks when the oracle itself plays it: the checks are sound.
func TestRegressScenariosAreValidAndPinned(t *testing.T) {
	files, err := filepath.Glob("testdata/regress/*.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != len(regressSpecs) {
		t.Fatalf("%d regress files, %d specs", len(files), len(regressSpecs))
	}
	for _, o := range regressSpecs {
		sc := gen(t, o)
		t.Run(sc.Name(), func(t *testing.T) {
			got, err := os.ReadFile(filepath.Join("testdata/regress", sc.Name()+".jsonl"))
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(got, sc.JSONL()) {
				t.Fatalf("stale: regenerate with afisim -persona %s -days %d -seed %d -scale %v", o.Persona, o.Days, o.Seed, o.Scale)
			}
			ev, err := eval.ParseScenario(bytes.NewReader(got), sc.Name())
			if err != nil {
				t.Fatal(err)
			}
			if err := ev.Validate(); err != nil {
				t.Fatal(err)
			}
			s := eval.Decisions(sim.OracleRun(ev))
			if len(s.Unscored) > 0 {
				t.Fatalf("unscored oracles %v", s.Unscored)
			}
			for name, v := range map[string]float64{"needs-you precision": s.NeedsYouPrecision, "needs-you recall": s.NeedsYouRecall,
				"ping precision": s.PingPrecision, "cluster F1": s.ClusterF1, "state": s.StateAccuracy, "dots": s.DotAccuracy,
				"channels": s.ChannelAccuracy, "placement": s.PlacementAccuracy, "calm": s.Calm} {
				if v != 1 {
					t.Errorf("the oracle's own run scores %s = %v", name, v)
				}
			}
		})
	}
}
