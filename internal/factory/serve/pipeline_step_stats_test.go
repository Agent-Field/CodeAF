package serve_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
	"github.com/Agent-Field/codeaf/internal/factory/serve"
)

// A PIPELINE READ SAYS HOW EACH STEP DID OVER THE LAST 30 DAYS: the runs that
// ended in that window on this repository's jobs (done or failed, never
// skipped), how many passed, what they cost and how long one took at the
// median. Older runs, other repositories and skipped steps are not counted.
func TestPipelineReadCarriesEachStepsLastThirtyDays(t *testing.T) {
	day := 24 * time.Hour
	phase := func(name string, state factory.PhaseState, ago, took time.Duration, cost float64) factory.Phase {
		end := now.Add(-ago)
		return factory.Phase{Name: name, State: state, Started: end.Add(-took), At: end, RoundCosts: map[int]float64{1: cost}}
	}
	items := []factory.Item{
		{ID: 1, Repo: "acme/web", Stream: &factory.Stream{Phases: []factory.Phase{
			phase("plan", factory.PhaseDone, day, time.Minute, 0.5),
			phase("write", factory.PhaseFailed, day, 3*time.Minute, 1.25),
		}}},
		{ID: 2, Repo: "acme/web", Stream: &factory.Stream{Phases: []factory.Phase{
			phase("plan", factory.PhaseDone, 2*day, 3*time.Minute, 0.25),
			phase("write", factory.PhaseSkipped, 2*day, 0, 0),
		}}},
		{ID: 3, Repo: "acme/web", Stream: &factory.Stream{Phases: []factory.Phase{
			phase("plan", factory.PhaseDone, 31*day, time.Minute, 9),
		}}},
		{ID: 4, Repo: "acme/api", Stream: &factory.Stream{Phases: []factory.Phase{
			phase("plan", factory.PhaseDone, day, time.Minute, 9),
		}}},
	}
	seam := factory.Seam{Load: func() (factory.Snapshot, error) { return factory.Snapshot{Items: items}, nil }}
	seam.RecipeAt = func(string) (factory.Recipe, []factory.Problem, string, error) {
		return factory.DefaultRecipe(), nil, "", nil
	}
	cfg := config
	cfg.Now = func() time.Time { return now }
	r := httptest.NewRequest(http.MethodGet, "/v1/repos/acme/web/pipeline", nil)
	r.RemoteAddr = "127.0.0.1:1234"
	w := httptest.NewRecorder()
	serve.New(seam, cfg).ServeHTTP(w, r)
	checkJSON(t, w, http.StatusOK)
	var body api.Pipeline
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	want := []api.StepStat{
		{Step: "plan", Runs: 2, Passed: 2, CostUSD: 0.75, MedianMS: (2 * time.Minute).Milliseconds()},
		{Step: "write", Runs: 1, Failed: 1, CostUSD: 1.25, MedianMS: (3 * time.Minute).Milliseconds()},
	}
	if body.StepStatsDays != 30 || len(body.StepStats) != len(want) {
		t.Fatalf("step stats = %d days %+v", body.StepStatsDays, body.StepStats)
	}
	for i := range want {
		if body.StepStats[i] != want[i] {
			t.Fatalf("step %d = %+v, want %+v", i, body.StepStats[i], want[i])
		}
	}
}
