package serve

import (
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
	"github.com/Agent-Field/codeaf/internal/factory/lease"
)

func TestPersonalFallbackWaitsForOnlineOrganization(t *testing.T) {
	o := newServerRunnerOrg(t)
	memberGitHub(t, map[string]string{"abir": "gh-abir", "mia": "gh-mia"}, o.h.workers)
	o.attachServerRunner(t, testRunnerToken, 201)
	pc := attachSessionRunner(t, o.h, o.tokens["abir"], "abir")
	o.add(t, "mia")
	mine := o.add(t, "abir")
	var roster api.Runners
	o.do(t, "abir", "GET", "/v1/runners", -1, nil, 200, &roster)
	if roster.OrganizationState != "idle" {
		t.Fatalf("availability: %+v", roster)
	}
	for _, m := range roster.Runners {
		if m.ID == "org-runner" {
			t.Fatal("member learned internal runner details")
		}
	}
	o.request(t, "GET", "/v1/workers/pull", pc.Credential, nil, 204, nil)
	o.h.workers.mu.Lock()
	for key, row := range o.h.workers.credentials {
		if lease.ServerRunner(row.Worker) {
			row.Last = time.Time{}
			o.h.workers.credentials[key] = row
		}
	}
	o.h.workers.mu.Unlock()
	var got api.WorkerPull
	o.request(t, "GET", "/v1/workers/pull", pc.Credential, nil, 200, &got)
	if got.Lease.Job != mine.ID {
		t.Fatalf("expected my fallback, got %+v", got.Lease)
	}
}

func TestPersonalFallbackRespectsOrganizationPolicy(t *testing.T) {
	o := newWSOrg(t)
	pc := attachSessionRunner(t, o.h, o.tokens["abir"], "abir")
	o.h.config.OrganizationRunnersOnly = true
	var me api.Me
	o.do(t, "abir", "GET", "/v1/me", -1, nil, 200, &me)
	if me.PersonalFallback {
		t.Fatal("fallback still advertised")
	}
	o.request(t, "GET", "/v1/workers/pull", pc.Credential, nil, 403, nil)
	o.request(t, "POST", "/v1/workers/attach", o.tokens["abir"], api.WorkerAttach{Name: "pc", Handle: "abir"}, 403, nil)
}

func TestPersonalFallbackOffRevokesOnlyThisMembersBoundSlots(t *testing.T) {
	o := newWSOrg(t)
	pc := attachSessionRunner(t, o.h, o.tokens["abir"], "abir")
	other := attachSessionRunner(t, o.h, o.tokens["mia"], "mia")
	o.do(t, "abir", "POST", "/v1/runner/release", -1, map[string]string{"machine": pc.RunnerID}, 200, nil)
	o.request(t, "GET", "/v1/workers/pull", pc.Credential, nil, 401, nil)
	o.request(t, "GET", "/v1/workers/pull", other.Credential, nil, 204, nil)
}

func TestPersonalFallbackWhenOrganizationChecksGitHubFirst(t *testing.T) {
	for _, condition := range []string{"available", "offline", "asleep", "organization only", "signed out", "needs setup", "pinned to server", "other owner"} {
		t.Run(condition, func(t *testing.T) {
			o := newServerRunnerOrg(t)
			memberGitHub(t, map[string]string{}, o.h.workers)
			server := o.attachServerRunner(t, testRunnerToken, 201)
			const owner = "owner"
			var pc api.WorkerAttached
			if condition == "needs setup" {
				o.do(t, owner, "POST", "/v1/workers/attach", -1, api.WorkerAttach{Name: "local", Needs: "provider"}, 201, &pc)
			} else {
				pc = attachSessionRunner(t, o.h, o.tokens[owner], owner)
			}
			person := owner
			if condition == "other owner" {
				person = "other"
			}
			job := o.add(t, person)
			switch condition {
			case "offline":
				o.now = o.now.Add(lease.OfflineAfter)
			case "asleep":
				o.request(t, "POST", "/v1/runners/presence", pc.Credential, api.RunnerPresence{Asleep: true}, 200, nil)
			case "organization only":
				o.h.config.OrganizationRunnersOnly = true
			case "signed out":
				var me api.Me
				o.do(t, owner, "GET", "/v1/me", -1, nil, 200, &me)
				o.do(t, owner, "DELETE", "/v1/me/sessions/"+me.SessionID, -1, nil, 200, nil)
			case "pinned to server":
				if err := o.st.Update(job.ID, func(it *factory.Item) error { it.WorktreeMachine = server.RunnerID; return nil }); err != nil {
					t.Fatal(err)
				}
			}
			o.request(t, "GET", "/v1/workers/pull", server.Credential, nil, 204, nil)
			saved, err := o.st.GetSaved(job.ID)
			if err != nil {
				t.Fatal(err)
			}
			if condition != "available" {
				if saved.State != factory.StateNeedsYou || saved.QKind != factory.QKindGitHubAccess {
					t.Fatalf("no fallback: got %q with question %q", saved.State, saved.QKind)
				}
				return
			}
			if saved.State != factory.StateQueued || saved.Question != "" {
				t.Fatalf("server blocked personal runner: %q %q", saved.State, saved.Question)
			}
			var pull api.WorkerPull
			o.request(t, "GET", "/v1/workers/pull", pc.Credential, nil, 200, &pull)
			if pull.Lease.Job != job.ID || pull.Lease.Handle != owner {
				t.Fatalf("wrong fallback lease: %+v", pull.Lease)
			}
		})
	}
}
