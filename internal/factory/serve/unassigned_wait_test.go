package serve

import (
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
	"github.com/Agent-Field/codeaf/internal/factory/lease"
)

func readJobPresentation(t *testing.T, rg *wsOrg, viewer string, jobID int) api.StatePresentation {
	t.Helper()
	var shown api.Job
	rg.do(t, viewer, "GET", fmt.Sprintf("/v1/jobs/%d", jobID), -1, nil, http.StatusOK, &shown)
	return shown.StatePresentation
}

// On a team organization whose only runner is the organization's server runner,
// a queued job with nobody on it says why it is waiting and how to start it,
// to every viewer who can see the job, without revealing runner details or
// listing the server runner to members.
func TestUnassignedQueuedJobOnServerRunnerOnlyOrgSaysWhyItWaits(t *testing.T) {
	rg := newServerRunnerOrg(t)
	attached := rg.attachServerRunner(t, testRunnerToken, http.StatusCreated)
	job := rg.add(t, "")

	// The server runner still leaves unassigned work alone.
	rg.request(t, "GET", "/v1/workers/pull", attached.Credential, nil, http.StatusNoContent, nil)

	want := api.StatePresentation{
		Kind:   api.WaitingForAssignee,
		Title:  api.WaitingForAssigneeTitle,
		Detail: api.WaitingForAssigneeDetail,
	}
	for _, viewer := range []string{"abir", "owner"} {
		p := readJobPresentation(t, rg, viewer, job.ID)
		if p != want {
			t.Fatalf("%s reads job state_presentation = %+v, want %+v", viewer, p, want)
		}
		if words := p.Title + " " + p.Detail; strings.Contains(words, "org-runner") || strings.Contains(words, "runner") || strings.Contains(words, "Jobs at once") || strings.Contains(words, "·") {
			t.Fatalf("%s reads leaked or noisy words = %+v", viewer, p)
		}

		var q api.Queue
		rg.do(t, viewer, "GET", "/v1/queue", -1, nil, http.StatusOK, &q)
		found := false
		for _, qj := range q.Jobs {
			if qj.ID == job.ID {
				found = true
				if qj.StatePresentation != want {
					t.Fatalf("%s queue state_presentation = %+v, want %+v", viewer, qj.StatePresentation, want)
				}
			}
		}
		if !found {
			t.Fatalf("%s queue did not list job %d", viewer, job.ID)
		}
	}

	// Members still do not see the server runner in /v1/runners.
	var list api.Runners
	rg.do(t, "abir", "GET", "/v1/runners", -1, nil, http.StatusOK, &list)
	if len(list.Runners) != 0 {
		t.Fatalf("member saw runners %+v, want none", list.Runners)
	}
}

// A member's runner on a team organization never takes unassigned work, even
// when its attach offers it (consent clears it for every team worker), so the
// reason stays: the words say what is true, whichever runners are attached.
func TestUnassignedQueuedJobKeepsReasonWhenAMemberRunnerOffersUnassignedWork(t *testing.T) {
	rg := newServerRunnerOrg(t)
	rg.attachServerRunner(t, testRunnerToken, http.StatusCreated)
	var personal api.RunnerAttached
	rg.do(t, "abir", "POST", "/v1/runners/attach", -1, api.RunnerAttach{
		Runner:          "abirs-mac",
		Name:            "abirs-mac",
		Owner:           "abir",
		Kind:            api.RunnerMac,
		Slots:           2,
		TakesUnassigned: map[string]bool{lease.EveryRepo: true},
	}, http.StatusCreated, &personal)
	job := rg.add(t, "")

	// Neither runner takes it.
	rg.request(t, "GET", "/v1/workers/pull", personal.Credential, nil, http.StatusNoContent, nil)
	if p := readJobPresentation(t, rg, "mia", job.ID); p.Kind != api.WaitingForAssignee {
		t.Fatalf("state_presentation = %+v, want %q", p, api.WaitingForAssignee)
	}
}

// A queued job that already belongs to someone never gets the unassigned-job
// reason, even when the server runner is the only runner attached.
func TestAssignedQueuedJobOnServerRunnerOnlyOrgDoesNotGetUnassignedReason(t *testing.T) {
	rg := newServerRunnerOrg(t)
	rg.attachServerRunner(t, testRunnerToken, http.StatusCreated)
	job := rg.add(t, "abir")

	p := readJobPresentation(t, rg, "abir", job.ID)
	if p.Kind == api.WaitingForAssignee || strings.Contains(p.Detail, "Nobody is on this job") {
		t.Fatalf("assigned job got unassigned reason: %+v", p)
	}
	if p.Kind != "waiting_for_runner" {
		t.Fatalf("assigned job state_presentation = %+v, want waiting_for_runner", p)
	}
}

// The reason does not depend on which runners are attached or online: with no
// runner at all, an unassigned job still waits for a person.
func TestUnassignedQueuedJobSaysWhyWithoutAnyRunner(t *testing.T) {
	rg := newServerRunnerOrg(t)
	job := rg.add(t, "")
	if p := readJobPresentation(t, rg, "abir", job.ID); p.Kind != api.WaitingForAssignee {
		t.Fatalf("no runner attached, state_presentation = %+v, want %q", p, api.WaitingForAssignee)
	}
}

// Held jobs and AgentField jobs keep their own waiting presentations even when
// unassigned on a server-runner-only organization.
func TestUnassignedHeldAndAgentFieldJobsKeepTheirOwnPresentation(t *testing.T) {
	rg := newServerRunnerOrg(t)
	rg.attachServerRunner(t, testRunnerToken, http.StatusCreated)

	held := rg.add(t, "")
	if err := rg.st.Update(held.ID, func(cur *factory.Item) error { cur.Stream.Paused = true; return nil }); err != nil {
		t.Fatal(err)
	}
	if p := readJobPresentation(t, rg, "abir", held.ID); p.Kind != "held" {
		t.Fatalf("held job = %+v, want held", p)
	}

	af := rg.add(t, "")
	if err := rg.st.Update(af.ID, func(cur *factory.Item) error { cur.RunOn = "swe-planner.build_issue"; return nil }); err != nil {
		t.Fatal(err)
	}
	if p := readJobPresentation(t, rg, "abir", af.ID); p.Title != "Starting" {
		t.Fatalf("agentfield job = %+v, want Starting", p)
	}
}
