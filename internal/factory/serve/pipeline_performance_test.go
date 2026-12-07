package serve_test

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
)

// A pipeline's record over a range of days is read from the job documents
// the factory keeps: the jobs of that pipeline that ended in the range, how
// many merged, the median of what each spent and of how long its proof step
// took to finish, and the steps where the others stopped.
func TestPipelinePerformanceCountsEndedJobsByPipeline(t *testing.T) {
	f := newV2Jobs(t)
	start := now.Add(-3 * time.Hour)
	proved := func(after time.Duration, spent float64) *factory.Stream {
		return &factory.Stream{Started: start, Spent: spent, Phases: []factory.Phase{
			{Name: "write", State: factory.PhaseDone, At: start.Add(time.Minute)},
			{Name: "proof", State: factory.PhaseDone, At: start.Add(after)},
		}}
	}
	merged := func(after time.Duration, spent float64) factory.Item {
		return factory.Item{SelectedPipeline: "default", State: factory.StateShipped, DoneHow: "merged", DoneAt: now.Add(-time.Hour), Stream: proved(after, spent)}
	}
	f.create(t, merged(10*time.Minute, 1))
	f.create(t, merged(20*time.Minute, 2))
	f.create(t, merged(40*time.Minute, 4))
	f.create(t, factory.Item{SelectedPipeline: "default", State: factory.StateDismissed, DoneHow: "stopped", DoneAt: now.Add(-time.Hour),
		Failure: &factory.Failure{Step: "test", Code: "check_failed"},
		Stream:  &factory.Stream{Started: start, Spent: 3, Cur: 1, Phases: []factory.Phase{{Name: "write", State: factory.PhaseDone}, {Name: "test", State: factory.PhaseFailed}}}})
	// Outside the range, still running, and with no pipeline recorded: none counts.
	f.create(t, factory.Item{SelectedPipeline: "default", State: factory.StateShipped, DoneHow: "merged", DoneAt: now.Add(-72 * time.Hour), Stream: proved(time.Minute, 9)})
	f.create(t, factory.Item{SelectedPipeline: "default", State: factory.StateRunning, Stream: proved(time.Minute, 9)})
	f.create(t, factory.Item{State: factory.StateShipped, DoneHow: "merged", DoneAt: now.Add(-time.Hour), Stream: proved(time.Minute, 9)})

	day := now.Format(time.DateOnly)
	w := verbRequest(f.h, "GET", "/v1/pipelines/performance?from="+day+"&to="+day, "")
	if w.Code != 200 {
		t.Fatalf("status=%d: %s", w.Code, w.Body)
	}
	var out api.PipelineRecords
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	if len(out.Pipelines) != 1 {
		t.Fatalf("pipelines = %+v, want one line", out.Pipelines)
	}
	got := out.Pipelines[0]
	if got.Repo != "acme/api" || got.Pipeline != "default" || got.Ended != 4 || got.Merged != 3 {
		t.Fatalf("line = %+v, want acme/api default with 4 ended and 3 merged", got)
	}
	if got.MedianCostUSD != 2.5 || got.CostJobs != 4 {
		t.Fatalf("median cost = %g over %d, want 2.5 over 4", got.MedianCostUSD, got.CostJobs)
	}
	if got.MedianProofSeconds != 1200 || got.ProofJobs != 3 {
		t.Fatalf("median proof = %ds over %d, want 1200s over 3", got.MedianProofSeconds, got.ProofJobs)
	}
	if len(got.Stops) != 1 || got.Stops[0] != (api.PipelineStop{Step: "test", How: "stopped", Jobs: 1}) {
		t.Fatalf("stops = %+v, want test stopped once", got.Stops)
	}
}

func TestPipelinePerformanceRefusesABadRange(t *testing.T) {
	f := newV2Jobs(t)
	if w := verbRequest(f.h, "GET", "/v1/pipelines/performance?from=2026-10-11&to=2026-10-01", ""); w.Code != 422 {
		t.Fatalf("status=%d, want 422: %s", w.Code, w.Body)
	}
}
