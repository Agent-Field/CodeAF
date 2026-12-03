package serve

import (
	"net/http"
	"strings"
	"testing"

	"github.com/Agent-Field/codeaf/internal/factory/api"
)

// A JOB'S ACCESS OUTLIVES A SERVER RESTART. A step that is running when the
// organization server restarts keeps its job's access: its next call is still
// metered to the job and held to its budget. A grant the runner ended stays
// ended across the restart.
func TestAJobsAccessSurvivesAServerRestart(t *testing.T) {
	rg := newFactoryRig(t)
	live := rg.grant(t, api.FactoryModelGrant{Job: 31, Step: "build", Role: "worker", Repo: "acme/api",
		StartedBy: "abir", Services: []string{"swe-af"}, BudgetUSD: 1})
	ended := rg.grant(t, api.FactoryModelGrant{Job: 32, Step: "review", Role: "checker", Repo: "acme/web",
		StartedBy: "mia", Services: []string{"pr-af"}})
	if w := rg.send(testRunnerToken, http.MethodDelete, api.FactoryModelAccessPath+"/32", nil); w.Code != http.StatusNoContent {
		t.Fatalf("end grant = %d %s", w.Code, w.Body)
	}

	rg.h.closeFactoryModels()
	restartAccessOrg(t, rg.wsOrg)
	t.Cleanup(rg.h.closeFactoryModels)

	if w := rg.call(live.Token, 10); w.Code != http.StatusOK {
		t.Fatalf("job 31's access after a restart = %d %s", w.Code, w.Body)
	}
	if calls, _ := rg.st.FactoryJobCalls(31); len(calls) != 1 || calls[0].Step != "build" || calls[0].StartedBy != "abir" {
		t.Fatalf("job 31's calls after a restart = %+v", calls)
	}
	if w := rg.send(testRunnerToken, http.MethodGet, api.FactoryModelAccessPath+"/31", nil); w.Code != http.StatusOK {
		t.Fatalf("job 31's grant after a restart = %d %s", w.Code, w.Body)
	}
	if w := rg.call(ended.Token, 10); w.Code != http.StatusUnauthorized {
		t.Fatalf("an ended job's access after a restart = %d %s", w.Code, w.Body)
	}
}

// A grant a limit capped is still capped after a restart, so the runner still
// reads why its job stopped.
func TestACappedGrantStaysCappedAcrossARestart(t *testing.T) {
	rg := newFactoryRig(t)
	access := rg.grant(t, api.FactoryModelGrant{Job: 33, Step: "build", Role: "worker", Repo: "acme/api",
		StartedBy: "abir", Services: []string{"swe-af"}, BudgetUSD: 0.005})
	if w := rg.call(access.Token, 100); w.Code != http.StatusPaymentRequired {
		t.Fatalf("over-budget call = %d %s", w.Code, w.Body)
	}
	rg.h.closeFactoryModels()
	restartAccessOrg(t, rg.wsOrg)
	t.Cleanup(rg.h.closeFactoryModels)
	w := rg.send(testRunnerToken, http.MethodGet, api.FactoryModelAccessPath+"/33", nil)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"state":"capped"`) {
		t.Fatalf("capped grant after a restart = %d %s", w.Code, w.Body)
	}
}
