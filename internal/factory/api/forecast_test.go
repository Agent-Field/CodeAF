package api

import (
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
)

// THE QUEUE FORECASTS, LABELLED AS ESTIMATES, the next approval a running job
// will reach in its pipeline's order and the runner slot a running job will
// likely free, from what similar finished jobs took. Neither is a fact: both
// say estimate and their basis, and a floor with too few finished jobs
// forecasts no release.
func TestTheQueueForecastsTheNextApprovalAndSlotReleaseAsEstimates(t *testing.T) {
	now := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	var items []factory.Item
	for i := 1; i <= 6; i++ {
		start := now.Add(-time.Duration(48+i) * time.Hour)
		items = append(items, factory.Item{ID: i, Repo: "acme/api", Kind: factory.KindIssue, State: factory.StateShipped,
			Stream: &factory.Stream{Started: start, Ended: start.Add(30 * time.Minute)}})
	}
	stages := []factory.Stage{{Name: "plan", Kind: factory.StageChat, On: true}, {Name: factory.ApproveName, Kind: factory.StageGate, On: true, Who: "@lead"}, {Name: "write", Kind: factory.StageChat, On: true}}
	running := factory.Item{ID: 9, Repo: "acme/api", Kind: factory.KindIssue, State: factory.StateRunning, Stages: stages, WorktreeMachine: "build-02",
		Stream: &factory.Stream{Started: now.Add(-10 * time.Minute), Cur: 0, Phases: []factory.Phase{{Name: "plan", State: factory.PhaseRunning}, {Name: factory.ApproveName, Kind: factory.StageGate}, {Name: "write"}}}}
	q := FromSnapshot(factory.Snapshot{Now: now, Items: append(items, running)}, "", now)
	f := q.Forecast
	if f == nil || f.NextApproval == nil || f.NextRelease == nil {
		t.Fatalf("forecast = %+v", f)
	}
	a := f.NextApproval
	if a.Job != 9 || a.Step != factory.ApproveName || a.Approver != "@lead" || a.StepsAway != 1 || !a.Estimate || a.Basis != ForecastBasisPipelineOrder {
		t.Fatalf("next approval = %+v", a)
	}
	r := f.NextRelease
	if r.Job != 9 || r.Machine != "build-02" || !r.Estimate || r.Basis != ForecastBasisWallTime || r.N < 5 || r.To.Before(now) || r.From.After(r.To) {
		t.Fatalf("next release = %+v", r)
	}

	q = FromSnapshot(factory.Snapshot{Now: now, Items: []factory.Item{running}}, "", now)
	if q.Forecast == nil || q.Forecast.NextRelease != nil {
		t.Fatalf("a release was forecast from no finished jobs: %+v", q.Forecast)
	}
}
