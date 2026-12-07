package serve

import (
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"github.com/Agent-Field/codeaf/internal/factory/api"
	"github.com/Agent-Field/codeaf/internal/provider"
	"github.com/Agent-Field/codeaf/internal/provider/modelapi"
)

// runnerCall is one of the runner's own model calls, made with its service
// access and naming the job it is for (0 names none).
func (rg *factoryRig) runnerCall(job, maxTokens int) *httptest.ResponseRecorder {
	body := `{"model":"deepseek/deepseek-v4.1-flash","messages":[{"role":"user","content":"Hi"}],"max_tokens":` +
		itoa(maxTokens) + `}`
	r := httptest.NewRequest(http.MethodPost, modelapi.ChatURL(api.FactoryModelPath), strings.NewReader(body))
	r.RemoteAddr = "192.0.2.9:1234"
	r.Header.Set("Authorization", "Bearer "+testRunnerToken)
	if job > 0 {
		r.Header.Set(provider.FactoryJobHeader, strconv.Itoa(job))
	}
	w := httptest.NewRecorder()
	rg.h.ServeHTTP(w, r)
	return w
}

// The runner's own calls between a job's steps (triage, judging, the report)
// are the job's: they carry its number, book to it as the runner's, and are
// held to its repo's cap like the job's node calls.
func TestARunnerCallNamingItsJobIsBookedToTheJob(t *testing.T) {
	rg := newFactoryRig(t)
	rg.grant(t, api.FactoryModelGrant{Job: 40, Repo: "acme/api", StartedBy: "abir", Team: "Platform",
		Services: []string{FactoryRunner}})
	if w := rg.runnerCall(40, 10); w.Code != http.StatusOK {
		t.Fatalf("runner call for job 40 = %d %s", w.Code, w.Body)
	}
	calls, _ := rg.st.FactoryJobCalls(40)
	if len(calls) != 1 || calls[0].Service != FactoryRunner || calls[0].Repo != "acme/api" || calls[0].StartedBy != "abir" {
		t.Fatalf("job 40's calls = %+v", calls)
	}
	policy, _ := rg.st.OrgPolicy()
	policy.Factory.RepoMonthlyCapUSD = map[string]float64{"acme/api": 0.001}
	if _, err := rg.st.SavePolicy(policy, policy.Rev); err != nil {
		t.Fatal(err)
	}
	if w := rg.runnerCall(40, 10); w.Code != http.StatusPaymentRequired || rg.upstreamCalls() != 1 {
		t.Fatalf("runner call past the repo cap = %d %s; upstream %d", w.Code, w.Body, rg.upstreamCalls())
	}
}

// A job paused at a cap makes no call at all: not its node's, and not the
// runner's own on its behalf, even a call small enough to fit what is left.
func TestNoCallGoesOutForAJobPausedAtACap(t *testing.T) {
	rg := newFactoryRig(t)
	access := rg.grant(t, api.FactoryModelGrant{Job: 41, Repo: "acme/api", StartedBy: "abir", BudgetUSD: 0.05,
		Services: []string{"swe-af", FactoryRunner}})
	if w := rg.call(access.Token, 1000); w.Code != http.StatusPaymentRequired { // quoted $0.10 against $0.05
		t.Fatalf("the over-quote call = %d %s", w.Code, w.Body)
	}
	if w := rg.runnerCall(41, 1); w.Code != http.StatusPaymentRequired || !strings.Contains(w.Body.String(), "budget") {
		t.Fatalf("runner call for the paused job = %d %s", w.Code, w.Body)
	}
	if w := rg.call(access.Token, 1); w.Code != http.StatusPaymentRequired {
		t.Fatalf("node call for the paused job = %d %s", w.Code, w.Body)
	}
	if rg.upstreamCalls() != 0 {
		t.Fatalf("%d calls reached the provider while job 41 was paused", rg.upstreamCalls())
	}
	rg.grant(t, api.FactoryModelGrant{Job: 41, Repo: "acme/api", StartedBy: "abir", BudgetUSD: 1, Services: []string{"swe-af", FactoryRunner}})
	if w := rg.runnerCall(41, 1); w.Code != http.StatusOK {
		t.Fatalf("after the job was opened again = %d %s", w.Code, w.Body)
	}
}

// A runner call naming no job is no job's, even while one job's step is live.
func TestARunnerCallNamingNoJobIsBookedToNoJob(t *testing.T) {
	rg := newFactoryRig(t)
	rg.grant(t, api.FactoryModelGrant{Job: 42, Repo: "acme/api", StartedBy: "abir", Services: []string{"swe-af", FactoryRunner}})
	if w := rg.runnerCall(0, 10); w.Code != http.StatusOK {
		t.Fatalf("runner call = %d %s", w.Code, w.Body)
	}
	if calls, _ := rg.st.FactoryJobCalls(42); len(calls) != 0 {
		t.Fatalf("a no-job runner call was booked to job 42: %+v", calls)
	}
	if calls, _ := rg.st.FactoryJobCalls(0); len(calls) != 1 {
		t.Fatalf("no-job calls = %+v", calls)
	}
}

// A runner call naming a job the door holds no access for is refused, so a
// job's call is never quietly booked to no job.
func TestARunnerCallNamingAnUnknownJobIsRefused(t *testing.T) {
	rg := newFactoryRig(t)
	if w := rg.runnerCall(43, 10); w.Code != http.StatusForbidden || rg.upstreamCalls() != 0 {
		t.Fatalf("runner call for a job with no access = %d %s", w.Code, w.Body)
	}
}

// The provider names a job only to the door, which it finds by this path.
func TestTheProviderFindsTheDoorAtItsPath(t *testing.T) {
	if provider.FactoryModelDoorPath != api.FactoryModelPath {
		t.Fatalf("provider.FactoryModelDoorPath = %q, the door answers at %q", provider.FactoryModelDoorPath, api.FactoryModelPath)
	}
}

// The runner opening a job's access for its own calls never narrows or
// reopens access the door already holds: a step's stays the node's, and a
// paused job stays paused.
func TestARunnerOnlyGrantLeavesALiveGrantAsItIs(t *testing.T) {
	rg := newFactoryRig(t)
	access := rg.grant(t, api.FactoryModelGrant{Job: 44, Repo: "acme/api", StartedBy: "abir", BudgetUSD: 0.05,
		Services: []string{"swe-af", FactoryRunner}})
	rg.grant(t, api.FactoryModelGrant{Job: 44, Repo: "acme/api", StartedBy: "abir", Services: []string{FactoryRunner}})
	if w := rg.call(access.Token, 1); w.Code != http.StatusOK {
		t.Fatalf("node call = %d %s", w.Code, w.Body)
	}
	if calls, _ := rg.st.FactoryJobCalls(44); len(calls) != 1 || calls[0].Service != "swe-af" {
		t.Fatalf("job 44's calls = %+v, want the node's", calls)
	}
	if w := rg.call(access.Token, 1000); w.Code != http.StatusPaymentRequired {
		t.Fatalf("over-budget call = %d %s", w.Code, w.Body)
	}
	rg.grant(t, api.FactoryModelGrant{Job: 44, Repo: "acme/api", StartedBy: "abir", Services: []string{FactoryRunner}})
	if w := rg.runnerCall(44, 1); w.Code != http.StatusPaymentRequired {
		t.Fatalf("runner call after a runner-only grant on the paused job = %d %s", w.Code, w.Body)
	}
}
