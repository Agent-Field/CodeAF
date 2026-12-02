package factory

import (
	"testing"
	"time"
)

// A STEP'S PER-MODEL ESTIMATE IS THE MEDIAN OF ITS FINISHED TRIES ON THAT
// MODEL in one repository: a try still running, another repository's step
// and a step of another name are not counted, and its basis says how many
// tries it read and since when.
func TestAStepsModelEstimateIsTheMedianOfItsFinishedTries(t *testing.T) {
	t0 := time.Date(2026, 11, 1, 9, 0, 0, 0, time.UTC)
	phase := func(name string, costs map[int]map[string]float64, finished ...int) Phase {
		p := Phase{Name: name, RoundCosts: map[int]float64{}, RoundModelCosts: costs}
		for _, r := range finished {
			p.Rounds = append(p.Rounds, RoundLine{Round: r, At: t0.Add(time.Duration(r) * time.Hour)})
		}
		return p
	}
	items := []Item{
		{Repo: "acme/web", Stream: &Stream{Phases: []Phase{phase("build", map[int]map[string]float64{1: {"m/a": .1}, 2: {"m/a": .3, "m/b": .2}, 3: {"m/a": 9}}, 1, 2)}}},
		{Repo: "Acme/Web", Stream: &Stream{Phases: []Phase{phase("build", map[int]map[string]float64{1: {"m/a": .2}}, 1)}}},
		{Repo: "acme/api", Stream: &Stream{Phases: []Phase{phase("build", map[int]map[string]float64{1: {"m/a": 5}}, 1)}}},
		{Repo: "acme/web", Stream: &Stream{Phases: []Phase{phase("review", map[int]map[string]float64{1: {"m/a": 5}}, 1)}}},
	}
	got := StepModelEstimates(items, "acme/web", "build")
	if len(got) != 2 {
		t.Fatalf("estimates %+v", got)
	}
	if a := got[0]; a.Model != "m/a" || a.USD != .2 || a.Rounds != 3 || !a.Since.Equal(t0.Add(time.Hour)) {
		t.Fatalf("m/a = %+v, want median .2 of 3 tries since the first", a)
	}
	if b := got[1]; b.Model != "m/b" || b.USD != .2 || b.Rounds != 1 {
		t.Fatalf("m/b = %+v", b)
	}
	if none := StepModelEstimates(items, "acme/web", "deploy"); len(none) != 0 {
		t.Fatalf("a step with no history estimates %+v", none)
	}
}
