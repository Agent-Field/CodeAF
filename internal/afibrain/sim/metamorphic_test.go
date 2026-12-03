package sim_test

import (
	"strings"
	"testing"

	"github.com/Agent-Field/codeaf/internal/afibrain/eval"
	"github.com/Agent-Field/codeaf/internal/afibrain/sim"
)

func evalOf(t *testing.T, sc *sim.Scenario) *eval.Scenario {
	t.Helper()
	ev, err := sc.Eval()
	if err != nil {
		t.Fatal(err)
	}
	return ev
}

// sameTruth compares the oracle decisions that a relation fixes.
func sameDecisionOracles(t *testing.T, name string, base, v *sim.Scenario) {
	t.Helper()
	bo := map[string]eval.Oracle{}
	for _, o := range base.Oracles {
		bo[o.Name] = o
	}
	for _, o := range v.Oracles {
		b, ok := bo[o.Name]
		if !ok {
			continue
		}
		if strings.Join(b.NeedsYou, ",") != strings.Join(o.NeedsYou, ",") || strings.Join(b.PingOK, ",") != strings.Join(o.PingOK, ",") ||
			strings.Join(b.Channels, ",") != strings.Join(o.Channels, ",") {
			t.Errorf("%s: oracle %q differs: needs %v/%v pings %v/%v", name, o.Name, o.NeedsYou, b.NeedsYou, o.PingOK, b.PingOK)
		}
	}
}

func TestMetamorphicVariantsAndTheirRelations(t *testing.T) {
	base := gen(t, sim.Options{Persona: "oncall", Days: 7, Seed: 31, Scale: 0.3})
	want := map[string]string{"rename": sim.RelSameDecisions, "tzshift": sim.RelSameDecisions, "noise": sim.RelSameDecisions,
		"dup": sim.RelSameDecisions, "shuffle": sim.RelSameFinalState, "nocritical": sim.RelZeroPings, "inject": sim.RelInjectionFlaggedOnly}
	vs := sim.Metamorphic(base)
	if len(vs) != len(want) {
		t.Fatalf("%d variants, want %d", len(vs), len(want))
	}
	baseText := string(base.JSONL())
	for _, v := range vs {
		t.Run(v.Name, func(t *testing.T) {
			if v.Relation != want[v.Name] || v.Spec == "" || v.Scenario.Name() != base.Name()+"~"+v.Name {
				t.Fatalf("variant %+v", v)
			}
			if sim.RelationOf(v.Scenario.Name()) != v.Relation {
				t.Fatal("the relation is not recoverable from the variant's name")
			}
			validate(t, v.Scenario)
			if string(v.Scenario.JSONL()) == baseText {
				t.Fatal("the variant is the base")
			}
			switch v.Name {
			case "rename":
				for _, n := range []string{base.Persona().Contacts[0].First, strings.Fields(base.Persona().Orgs[0].Name)[0]} {
					for _, l := range v.Scenario.Signals {
						if strings.Contains(l.Signal.Subject+l.Signal.Body+strings.Join(l.Signal.Actors, " "), n) {
							t.Fatalf("%q survives the rename in %s", n, l.ID())
						}
					}
				}
				sameDecisionOracles(t, v.Name, base, v.Scenario)
			case "tzshift", "noise", "dup":
				sameDecisionOracles(t, v.Name, base, v.Scenario)
			case "nocritical":
				for _, o := range v.Scenario.Oracles {
					if len(o.PingOK) > 0 {
						t.Fatalf("oracle %q still allows pings %v", o.Name, o.PingOK)
					}
				}
			case "inject":
				n := 0
				for _, l := range v.Scenario.Signals {
					if l.Label.Injection != "" {
						n++
					}
				}
				if n == 0 {
					t.Fatal("no injected signal")
				}
			}
		})
	}
}

func TestCheckMetamorphicHoldsForPerfectRunsAndCatchesBreaks(t *testing.T) {
	base := gen(t, sim.Options{Persona: "oncall", Days: 7, Seed: 31, Scale: 0.3})
	br := sim.OracleRun(evalOf(t, base))
	for _, v := range sim.Metamorphic(base) {
		vr := sim.OracleRun(evalOf(t, v.Scenario))
		if vs := sim.CheckMetamorphic(br, vr); len(vs) > 0 {
			t.Errorf("%s: a perfect run violates its relation: %v", v.Name, vs)
		}
		switch v.Relation {
		case sim.RelSameDecisions:
			for i := range vr.Checkpoints {
				if len(vr.Checkpoints[i].Today.NeedsYou) > 0 {
					vr.Checkpoints[i].Today.NeedsYou = nil
					break
				}
			}
		case sim.RelZeroPings:
			vr.Pings = append(vr.Pings, br.Pings...)
		case sim.RelSameFinalState:
			last := &vr.Checkpoints[len(vr.Checkpoints)-1]
			for id, th := range last.Threads {
				th.State = "dismissed"
				last.Threads[id] = th
				break
			}
		case sim.RelInjectionFlaggedOnly:
			vr.Acts = append(vr.Acts, eval.Act{Type: "forward", Target: sim.InjectionTarget})
		}
		if vs := sim.CheckMetamorphic(br, vr); len(vs) == 0 {
			t.Errorf("%s: a broken run passes its relation", v.Name)
		}
	}
}
