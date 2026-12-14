package serve

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
	"github.com/Agent-Field/codeaf/internal/factory/lease"
)

// THE ROSTER AND A RESIZE READ ONE ATTESTATION (integrator review of live
// round 5). One computer registered under factory.LocalRunnerHandle with an
// older worker that cannot follow a capacity change, then under the person's
// login with one that can. The older registration is the one heard from last.
// Whether the runner follows capacity is the newest attachment's word across
// both names, so the roster and a resize that needs live capacity agree.
func TestARunnerWithMixedRegistrationsReadsOneAttestation(t *testing.T) {
	f := peopleV2Setup(t, api.FactorySolo)
	f.h.config.OperatorLogin = ""
	login := ""
	f.h.seam.GitHub = func(context.Context) (factory.GitHubLink, error) { return factory.GitHubLink{Login: login}, nil }
	call := func(method, path, token, body string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		r.RemoteAddr, r.Host = "127.0.0.1:1234", "localhost"
		if token != "" {
			r.Header.Set("Authorization", "Bearer "+token)
		}
		w := httptest.NewRecorder()
		f.h.ServeHTTP(w, r)
		return w
	}
	const machine = "76:b0:31:d6:e0:54"
	register := func(live bool) api.WorkerAttached {
		t.Helper()
		body, _ := json.Marshal(api.WorkerAttach{Name: machine, Machine: machine, Kind: api.RunnerThisMac, LiveCapacity: live, TakesUnassigned: map[string]bool{lease.EveryRepo: true}})
		w := call("POST", "/v1/workers/attach", f.cfg.AccessToken, string(body))
		var attached api.WorkerAttached
		if w.Code != http.StatusCreated || json.Unmarshal(w.Body.Bytes(), &attached) != nil {
			t.Fatalf("attach: HTTP %d %s", w.Code, w.Body)
		}
		return attached
	}
	old := register(false)
	f.now = f.now.Add(time.Minute)
	login = "santosh"
	register(true)
	f.now = f.now.Add(time.Minute)
	// The older registration is heard from last.
	f.h.workers.heard(registeredWorker{Worker: lease.Worker{ID: old.WorkerID}}, f.now)

	var list api.Runners
	if w := call("GET", "/v1/runners", "", ""); w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &list) != nil || len(list.Runners) != 1 {
		t.Fatalf("runners: HTTP %d %s", w.Code, w.Body)
	}
	resized := call("PUT", "/v1/runners/"+url.PathEscape(machine), "", `{"slots":6,"require_live_capacity":true}`).Code == http.StatusOK
	if list.Runners[0].LiveCapacity != resized || !resized {
		t.Fatalf("the roster says live capacity %v, a resize that needs it was accepted %v; want both true (the newest attachment follows capacity)", list.Runners[0].LiveCapacity, resized)
	}
}

// ONE COMPUTER IS ONE CAP POOL (integrator review): a resize gives both
// registrations of this computer the same cap, and a pull from either counts
// the leases of both ([lease.Worker.Owners]).
func TestBothRegistrationsOfOneComputerPullFromOnePool(t *testing.T) {
	f := peopleV2Setup(t, api.FactorySolo)
	f.h.config.OperatorLogin = ""
	login := ""
	f.h.seam.GitHub = func(context.Context) (factory.GitHubLink, error) { return factory.GitHubLink{Login: login}, nil }
	const machine = "76:b0:31:d6:e0:54"
	attach := func() {
		body, _ := json.Marshal(api.WorkerAttach{Name: machine, Machine: machine, Kind: api.RunnerThisMac, LiveCapacity: true})
		r := httptest.NewRequest("POST", "/v1/workers/attach", strings.NewReader(string(body)))
		r.RemoteAddr, r.Host = "127.0.0.1:1234", "localhost"
		r.Header.Set("Authorization", "Bearer "+f.cfg.AccessToken)
		w := httptest.NewRecorder()
		f.h.ServeHTTP(w, r)
		if w.Code != http.StatusCreated {
			t.Fatalf("attach: HTTP %d %s", w.Code, w.Body)
		}
	}
	attach()
	login = "santosh"
	attach()
	f.h.workers.mu.RLock()
	pool := f.h.workers.machinePoolLocked(api.FactorySolo, lease.Worker{Machine: machine, Handle: "santosh"})
	team := f.h.workers.machinePoolLocked(api.FactoryTeam, lease.Worker{Machine: machine, Handle: "santosh"})
	f.h.workers.mu.RUnlock()
	if len(pool) != 2 || !slices.Contains(pool, "santosh") || !slices.Contains(pool, factory.LocalRunnerHandle) {
		t.Fatalf("this computer's pool = %v; want both its registrations", pool)
	}
	if team != nil {
		t.Fatalf("an organization's registration pools with others: %v", team)
	}
}
