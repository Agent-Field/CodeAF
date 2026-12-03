package sim_test

import (
	"fmt"
	"testing"

	"github.com/Agent-Field/codeaf/internal/afibrain/sim"
)

func validate(t *testing.T, sc *sim.Scenario) {
	t.Helper()
	ev, err := sc.Eval()
	if err != nil {
		t.Fatal(err)
	}
	if err := ev.Validate(); err != nil {
		t.Fatal(err)
	}
	keys := ev.Keys()
	for _, o := range ev.Oracles {
		for k := range o.Threads {
			if !keys[k] {
				t.Fatalf("%s: oracle %q names %q, not a thread key", sc.Name(), o.Name, k)
			}
		}
	}
}

func TestEveryPersonaAndHorizonValidates(t *testing.T) {
	for _, p := range sim.PersonaIDs() {
		for _, days := range []int{sim.HorizonWeek, sim.HorizonMonth, sim.HorizonQuarter} {
			t.Run(fmt.Sprintf("%s-%d", p, days), func(t *testing.T) {
				sc := gen(t, sim.Options{Persona: p, Days: days, Seed: 3, Scale: 0.2})
				validate(t, sc)
				selfConsistent(t, sc)
			})
		}
	}
}

func TestEachPerturbationKeepsLabelsValid(t *testing.T) {
	for _, pt := range sim.Perturbations() {
		t.Run(pt.Name, func(t *testing.T) {
			persona := "founder"
			if pt.Name == "dst" {
				persona = "parent"
			}
			base := gen(t, sim.Options{Persona: persona, Days: 14, Seed: 5, Scale: 0.3})
			sc := gen(t, sim.Options{Persona: persona, Days: 14, Seed: 5, Scale: 0.3, Perturb: []string{pt.Name}})
			validate(t, sc)
			selfConsistent(t, sc)
			if string(sc.JSONL()) == string(base.JSONL()) {
				t.Fatalf("%s changed nothing", pt.Name)
			}
		})
	}
}

func TestEachPolicyValidates(t *testing.T) {
	for _, p := range sim.Policies() {
		t.Run(p.Name, func(t *testing.T) {
			sc := gen(t, sim.Options{Persona: "sales", Days: 30, Seed: 9, Scale: 0.2, Policy: p.Name})
			validate(t, sc)
		})
	}
}

// selfConsistent checks each event's labels against the truth it was built from.
func selfConsistent(t *testing.T, sc *sim.Scenario) {
	t.Helper()
	mayPing := map[string]bool{}
	for _, e := range sim.Events() {
		mayPing[e.Name] = e.MayPing
	}
	seen := map[string]map[string][]string{} // key → slot → values so far
	created := map[string]bool{}
	for _, l := range sc.Signals {
		if l.At.Before(l.Signal.OccurredAt) {
			t.Errorf("%s: %s arrives at %s, before it happened at %s", sc.Name(), l.ID(), l.At, l.Signal.OccurredAt)
		}
		tr := l.Truth
		if tr == nil {
			if l.Label.NeedsYou || l.Label.PingOK || l.Label.TimeCritical {
				t.Errorf("%s: noise signal %s carries needs_you/ping labels", sc.Name(), l.ID())
			}
			continue
		}
		if l.Label.PingOK && !l.Label.TimeCritical {
			t.Errorf("%s: %s ping_ok without time_critical", sc.Name(), l.ID())
		}
		if l.Label.PingOK && !mayPing[tr.Event] {
			t.Errorf("%s: %s pings from event %s, which may not ping", sc.Name(), l.ID(), tr.Event)
		}
		if tr.Expires != nil && !tr.Expires.After(l.Signal.OccurredAt) && !created[tr.Key] {
			t.Errorf("%s: %s expires %s, not after it is created", sc.Name(), l.ID(), tr.Expires)
		}
		if l.Label.Duplicate {
			continue
		}
		created[tr.Key] = true
		slots := seen[tr.Key]
		if slots == nil {
			slots = map[string][]string{}
			seen[tr.Key] = slots
		}
		if s := l.Label.Supersedes; s != "" {
			prev := slots[s]
			if len(prev) == 0 {
				t.Errorf("%s: %s supersedes %s, which had no earlier value", sc.Name(), l.ID(), s)
			}
			for _, v := range tr.Slots {
				if v.Name == s && len(prev) > 0 && prev[len(prev)-1] == v.Value {
					t.Errorf("%s: %s supersedes %s with the same value", sc.Name(), l.ID(), s)
				}
			}
		}
		for _, v := range tr.Slots {
			slots[v.Name] = append(slots[v.Name], v.Value)
		}
	}
}
