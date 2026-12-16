package serve

import (
	"github.com/Agent-Field/codeaf/internal/factory/api"
	"github.com/Agent-Field/codeaf/internal/factory/lease"
	"testing"
	"time"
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
