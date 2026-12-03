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

// A NODE THAT CARRIES ITS JOB'S OWN ACCESS IS BOOKED TO THAT JOB AS ITSELF. Two
// jobs live on SWE-AF at once each book their own node's calls, as SWE-AF's,
// so the runner copies them into each job as what its node spent.
func TestTwoJobsOnOneNodeEachBookTheirOwnCalls(t *testing.T) {
	rg := newFactoryRig(t)
	a := rg.grant(t, api.FactoryModelGrant{Job: 41, Step: "build", Role: "worker", Repo: "acme/api", StartedBy: "abir",
		Services: []string{"swe-af", FactoryRunner}, BudgetUSD: 1})
	b := rg.grant(t, api.FactoryModelGrant{Job: 42, Step: "build", Role: "worker", Repo: "acme/web", StartedBy: "mia",
		Services: []string{"swe-af", FactoryRunner}, BudgetUSD: 1})
	for _, token := range []string{a.Token, b.Token, b.Token} {
		if w := rg.call(token, 10); w.Code != http.StatusOK {
			t.Fatalf("node call = %d %s", w.Code, w.Body)
		}
	}
	for job, want := range map[int]int{41: 1, 42: 2} {
		calls, _ := rg.st.FactoryJobCalls(job)
		if len(calls) != want || calls[0].Service != "swe-af" {
			t.Fatalf("job %d's calls = %+v", job, calls)
		}
		w := rg.send(testRunnerToken, http.MethodGet, api.FactoryModelAccessPath+"/"+itoa(job), nil)
		if !strings.Contains(w.Body.String(), `"node_spent_usd":`+map[int]string{41: "0.01", 42: "0.02"}[job]) {
			t.Fatalf("job %d's grant = %s", job, w.Body)
		}
	}
}
