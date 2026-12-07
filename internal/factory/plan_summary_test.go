package factory

import (
	"strings"
	"testing"
)

// A finished plan's summary is the first words it wrote, heading marks taken
// off and cut to one row; a plan still running, or a job with two plan steps,
// has none.
func TestAPlansSummaryIsTheLineItOpensWithOnceItFinished(t *testing.T) {
	plan := func(state PhaseState, out string) Item {
		return Item{Stream: &Stream{Phases: []Phase{{Name: "plan", State: state, Round: 1, Result: &StageResult{Output: out}}}}}
	}
	if got := PlanSummaryOf(plan(PhaseDone, "\n## Stream in pages of 5k behind a cursor\n\nFiles: export.go")); got != "Stream in pages of 5k behind a cursor" {
		t.Fatalf("summary %q", got)
	}
	if got := PlanSummaryOf(plan(PhaseRunning, "Stream in pages")); got != "" {
		t.Fatalf("an unfinished plan has summary %q", got)
	}
	long := PlanSummaryOf(plan(PhaseDone, strings.Repeat("word ", 100)))
	if len(long) > PlanSummaryMost+len("…") || !strings.HasSuffix(long, "…") {
		t.Fatalf("a long first line was not cut to one row: %q", long)
	}
	two := plan(PhaseDone, "one")
	two.Stream.Phases = append(two.Stream.Phases, two.Stream.Phases[0])
	if got := PlanSummaryOf(two); got != "" {
		t.Fatalf("two plan steps gave summary %q", got)
	}
}
