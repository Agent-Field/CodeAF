package api_test

import (
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
)

// A step's ended checks reach a factory that admits them in a worker's report,
// and are left off for one that does not; the job's step carries them.
func TestStepChecksTravelOnlyToAFactoryThatAdmitsThem(t *testing.T) {
	checks := &factory.StepChecks{Passed: 1, Checks: []factory.CheckEnd{{ID: "a", Purpose: "go test", Outcome: factory.CheckEndedPassed, EndedAt: time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)}}}
	r := factory.RunReport{Stages: []factory.StageReport{{Name: "test", State: factory.PhaseRunning, Round: 1, Checks: checks}}}
	if got := api.FromRunReport(r, api.ReportAdmits{StepChecks: true}); len(got.Steps) != 1 || got.Steps[0].Checks == nil {
		t.Fatalf("admitted report = %+v", got.Steps)
	}
	if got := api.FromRunReport(r, api.ReportAdmits{}); len(got.Steps) != 1 || got.Steps[0].Checks != nil {
		t.Fatalf("an older factory was sent checks: %+v", got.Steps)
	}
	if !api.WorkerJob(factory.Item{}).StepChecks {
		t.Fatal("a worker's job does not admit step checks")
	}
	it := factory.Item{Repo: "acme/api", Stages: []factory.Stage{{Name: "test"}}, Stream: &factory.Stream{Phases: []factory.Phase{{Name: "test", State: factory.PhaseDone, Round: 1, Checks: checks}}}}
	j := api.FromItem(it)
	if len(j.Steps) != 1 || j.Steps[0].CheckResults == nil || j.Steps[0].CheckResults.Passed != 1 {
		t.Fatalf("job steps = %+v", j.Steps)
	}
}
