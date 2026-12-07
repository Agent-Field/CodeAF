package sim_test

import (
	"slices"
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/afibrain/eval"
	"github.com/Agent-Field/codeaf/internal/afibrain/sim"
)

func oracleAfter(sc *sim.Scenario, t time.Time) *eval.Oracle {
	for i := range sc.Oracles {
		if !sc.Oracles[i].At.Before(t) {
			return &sc.Oracles[i]
		}
	}
	return nil
}

func TestAnIgnoredAskAgesIntoStillOpenAndIsNeverNagged(t *testing.T) {
	sc := gen(t, sim.Options{Persona: "sales", Days: 7, Seed: 21, Policy: sim.PolicyIgnore})
	if len(sc.Users) != 0 {
		t.Fatalf("the ignoring person acted: %+v", sc.Users)
	}
	aged := 0
	for _, l := range sc.Signals {
		if l.Truth == nil || l.Truth.Ask == nil || l.Label.Duplicate || l.Truth.Resolves {
			continue
		}
		key := l.Truth.Key
		day := oracleAfter(sc, l.At)
		if day != nil && day.At.Sub(l.At) < 24*time.Hour && !slices.Contains(day.NeedsYou, key) && !slices.Contains(day.MustNotShow, key) {
			if th, ok := day.Threads[key]; !ok || th.State == "waiting_you" {
				t.Errorf("%s: fresh ask not in needs_you at %s", key, day.Name)
			}
		}
		later := oracleAfter(sc, l.At.Add(25*time.Hour))
		if later == nil || slices.Contains(later.NeedsYou, key) {
			continue // refreshed by a new fact, or past the window
		}
		if slices.Contains(later.StillOpen, key) {
			aged++
		}
	}
	if aged == 0 {
		t.Fatal("no ignored ask aged into still open")
	}
	probes := 0
	for _, c := range sc.Checks {
		if c.Expect["in_still_open"] == true {
			probes++
			if c.Expect["ask_shown_max"] != 2 {
				t.Errorf("%s: a still-open probe must cap showings at 2, got %v", c.Name, c.Expect["ask_shown_max"])
			}
		}
	}
	if probes == 0 {
		t.Fatal("no still-open, never-nagged check")
	}
}

func TestAResponsivePersonAnswersWithinTheHour(t *testing.T) {
	sc := gen(t, sim.Options{Persona: "sales", Days: 7, Seed: 21})
	p := sc.Persona()
	loc, _ := time.LoadLocation(p.TZ)
	quiet := func(t time.Time) bool { h := t.In(loc).Hour(); return h >= p.Quiet[0] || h < p.Quiet[1] }
	asked := map[string]time.Time{}
	for _, l := range sc.Signals {
		if l.Truth != nil && l.Truth.Ask != nil {
			asked[l.Truth.TriageKey] = l.At
		}
	}
	answered := 0
	for _, u := range sc.Users {
		at, ok := asked[u.TopicKey]
		if u.Act != sim.ActAnswer || !ok {
			continue
		}
		answered++
		// An answer due in quiet hours waits for the morning; otherwise it comes within the hour.
		if !quiet(at.Add(40*time.Minute)) && u.At.Sub(at) > time.Hour {
			t.Errorf("%s answered %s after the ask", u.TopicKey, u.At.Sub(at))
		}
	}
	if answered == 0 {
		t.Fatal("no answers")
	}
}

func TestDismissingADigestTwiceQuietsTheThird(t *testing.T) {
	sc := gen(t, sim.Options{Persona: "student", Days: 7, Seed: 3, Policy: sim.PolicyDismiss})
	var dismissed []string
	for _, u := range sc.Users {
		if u.Act == sim.ActDismiss {
			dismissed = append(dismissed, u.TopicKey)
		}
	}
	if len(dismissed) != 2 {
		t.Fatalf("dismissed %v, want two digests", dismissed)
	}
	var learn *eval.Oracle
	for i, o := range sc.Oracles {
		if o.Trait != nil && o.Trait.Name == eval.TraitLearning {
			learn = &sc.Oracles[i]
		}
	}
	if learn == nil {
		t.Fatal("no learning oracle")
	}
	if !slices.Contains(learn.MustNotShow, learn.Trait.Thread) || slices.Contains(dismissed, learn.Trait.Thread) {
		t.Fatalf("learning oracle %+v: the third digest must be hidden and not itself dismissed", learn)
	}
}

func channelsAt(sc *sim.Scenario) [][]string {
	var out [][]string
	for _, o := range sc.Oracles {
		out = append(out, o.Channels)
	}
	return out
}

func lastChannels(sc *sim.Scenario) []string {
	cs := channelsAt(sc)
	return cs[len(cs)-1]
}

func TestChannelPoliciesShapeTheChannelOracle(t *testing.T) {
	o := sim.Options{Persona: "ea", Days: 14, Seed: 8}
	accept := gen(t, o)
	if len(lastChannels(accept)) == 0 {
		t.Fatal("a responsive person earned no channel in two busy weeks")
	}
	o.Policy = sim.PolicyDecline
	decline := gen(t, o)
	if got := lastChannels(decline); len(got) != 0 {
		t.Fatalf("declined channels still exist: %v", got)
	}
	o.Policy = sim.PolicyRename
	rename := gen(t, o)
	var renamed string
	for _, u := range rename.Users {
		if u.Act == sim.ActRenameChannel {
			renamed = u.Value
		}
	}
	if renamed == "" || !slices.Contains(lastChannels(rename), renamed) {
		t.Fatalf("rename: acts %+v, channels %v", rename.Users, lastChannels(rename))
	}
	o.Policy = sim.PolicyMove
	mv := gen(t, o)
	var movedKey, into string
	for _, u := range mv.Users {
		if u.Act == sim.ActMoveThread {
			movedKey, into = u.TopicKey, u.Value
		}
	}
	if movedKey == "" {
		t.Fatal("the mover moved nothing")
	}
	placed := false
	for _, or := range mv.Oracles {
		placed = placed || or.Placement[movedKey] == into
	}
	if !placed {
		t.Fatalf("moved %s into #%s, but no oracle places it there", movedKey, into)
	}
}

// Every brain-like trait shows up somewhere across a month of a founder's life.
func TestAMonthCarriesEveryBrainLikeTrait(t *testing.T) {
	got := map[string]bool{}
	for _, o := range []sim.Options{
		{Persona: "founder", Days: 30, Seed: 5, Scale: 0.2},
		{Persona: "student", Days: 30, Seed: 5, Scale: 0.2, Policy: sim.PolicyDismiss},
	} {
		for _, or := range gen(t, o).Oracles {
			if or.Trait != nil {
				got[or.Trait.Name] = true
				if or.Trait.Name == eval.TraitForgetting && !slices.Contains(or.MustNotShow, or.Trait.Thread) {
					t.Errorf("forgetting oracle %q still allows %s on Today", or.Name, or.Trait.Thread)
				}
			}
		}
	}
	for _, tr := range []string{eval.TraitRecall, eval.TraitAssociation, eval.TraitAnticipation, eval.TraitForgetting, eval.TraitLearning, eval.TraitChange} {
		if !got[tr] {
			t.Errorf("no %s oracle", tr)
		}
	}
}
