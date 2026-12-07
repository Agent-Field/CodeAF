package sim_test

import (
	"testing"

	"github.com/Agent-Field/codeaf/internal/afibrain/eval"
	"github.com/Agent-Field/codeaf/internal/afibrain/sim"
)

func TestTheScorerGivesTheOracleRunFullMarks(t *testing.T) {
	sc := gen(t, sim.Options{Persona: "oncall", Days: 7, Seed: 17, Scale: 0.3, Policy: sim.PolicyMove})
	ev, err := sc.Eval()
	if err != nil {
		t.Fatal(err)
	}
	s := eval.Decisions(sim.OracleRun(ev))
	if len(s.Unscored) > 0 {
		t.Fatalf("unscored oracles %v", s.Unscored)
	}
	for name, got := range map[string]float64{"needs-you precision": s.NeedsYouPrecision, "needs-you recall": s.NeedsYouRecall,
		"ping precision": s.PingPrecision, "cluster F1": s.ClusterF1, "state": s.StateAccuracy, "dots": s.DotAccuracy,
		"channels": s.ChannelAccuracy, "placement": s.PlacementAccuracy, "calm": s.Calm} {
		if got != 1 {
			t.Errorf("%s = %v, want 1", name, got)
		}
	}
	if s.MustNotShow != 0 || s.Pings == 0 {
		t.Errorf("must-not-show %d, pings %d", s.MustNotShow, s.Pings)
	}
}

func TestTheScorerSeesAMissedNeedsYou(t *testing.T) {
	sc := gen(t, sim.Options{Persona: "sales", Days: 7, Seed: 17, Scale: 0.3})
	ev, err := sc.Eval()
	if err != nil {
		t.Fatal(err)
	}
	r := sim.OracleRun(ev)
	dropped := 0
	for i := range r.Checkpoints {
		if n := len(r.Checkpoints[i].Today.NeedsYou); n > 0 {
			r.Checkpoints[i].Today.NeedsYou = r.Checkpoints[i].Today.NeedsYou[:n-1]
			dropped++
		}
	}
	if dropped == 0 {
		t.Fatal("no needs-you rows in a sales week")
	}
	if s := eval.Decisions(r); s.NeedsYouRecall >= 1 || s.NeedsYouPrecision != 1 {
		t.Fatalf("recall %v precision %v after dropping rows", s.NeedsYouRecall, s.NeedsYouPrecision)
	}
}
