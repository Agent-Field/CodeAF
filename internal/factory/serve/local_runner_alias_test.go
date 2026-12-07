package serve

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
	"github.com/Agent-Field/codeaf/internal/factory/lease"
)

// ONE COMPUTER IS ONE RUNNER, WHOEVER IT REGISTERED AS (review of live round 5).
// The runner on this Mac registered under factory.LocalRunnerHandle before
// GitHub was linked and again under the person's login after. The person at
// this computer sees one runner for it, busy with the job the first
// registration holds, under one id, and its slots change through that id.
// A person signed in on the same loopback with their own session is not the
// person at this computer and gets nothing of its runner.
func TestALocalRunnerFromBeforeGitHubIsOneRunnerItsPersonResizes(t *testing.T) {
	f := peopleV2Setup(t, api.FactorySolo)
	f.h.config.OperatorLogin = ""
	login := ""
	f.h.seam.GitHub = func(context.Context) (factory.GitHubLink, error) { return factory.GitHubLink{Login: login}, nil }
	call := func(method, path, peer, token, body string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		r.RemoteAddr, r.Host = peer, "localhost"
		if token != "" {
			r.Header.Set("Authorization", "Bearer "+token)
		}
		w := httptest.NewRecorder()
		f.h.ServeHTTP(w, r)
		return w
	}
	const here, machine = "127.0.0.1:1234", "76:b0:31:d6:e0:54"
	register := func(want string) api.WorkerAttached {
		t.Helper()
		body, _ := json.Marshal(api.WorkerAttach{Name: machine, Machine: machine, Kind: api.RunnerThisMac, LiveCapacity: true, TakesUnassigned: map[string]bool{lease.EveryRepo: true}})
		w := call("POST", "/v1/workers/attach", here, f.cfg.AccessToken, string(body))
		var attached api.WorkerAttached
		if w.Code != http.StatusCreated || json.Unmarshal(w.Body.Bytes(), &attached) != nil {
			t.Fatalf("attach: HTTP %d %s", w.Code, w.Body)
		}
		return attached
	}
	first := register(factory.LocalRunnerHandle)
	job, err := f.st.Create(factory.Item{Title: "tidy", Repo: "owner/repo", State: factory.StateQueued,
		Stages: []factory.Stage{{Name: "proof", Kind: factory.StageChat, On: true, Until: factory.UntilDone}}})
	if err != nil {
		t.Fatal(err)
	}
	var pulled api.WorkerPull
	if w := call("GET", "/v1/workers/pull", here, first.Credential, ""); w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &pulled) != nil || pulled.Lease.Handle != factory.LocalRunnerHandle {
		t.Fatalf("pull before GitHub: HTTP %d %s", w.Code, w.Body)
	}
	login = "santosh"
	register("santosh")

	roster := func(peer, token string) []api.Runner {
		t.Helper()
		var list api.Runners
		if w := call("GET", "/v1/runners", peer, token, ""); w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &list) != nil {
			t.Fatalf("runners: HTTP %d %s", w.Code, w.Body)
		}
		return list.Runners
	}
	got := roster(here, "")
	if len(got) != 1 || got[0].ID != machine || got[0].Owner != "santosh" || got[0].State != api.RunnerBusy || len(got[0].Jobs) != 1 || got[0].Jobs[0] != job.ID || !got[0].LiveCapacity {
		t.Fatalf("roster of this computer = %+v; want one live runner %s owned by santosh, busy with job %d", got, machine, job.ID)
	}
	if w := call("PUT", "/v1/runners/"+url.PathEscape(machine), here, "", `{"slots":6,"require_live_capacity":true}`); w.Code != http.StatusOK {
		t.Fatalf("slots through the roster's id: HTTP %d %s", w.Code, w.Body)
	}
	if got := roster(here, ""); len(got) != 1 || got[0].Slots != 6 {
		t.Fatalf("after setting 6 slots the roster says %+v", got)
	}
	local := httptest.NewRequest("GET", "/", nil)
	local.RemoteAddr = here
	online, _ := f.h.readinessRunnerCounts(f.h.machineOwners(local, "santosh"))
	if online > 1 {
		t.Fatalf("readiness counts %d runners for one computer", online)
	}

	g := &fakeGitHub{t: t}
	f.h.config.GitHubClientID, f.h.config.GitHubHTTPClient = "client", g.client()
	var created struct {
		Link api.AccessLink `json:"link"`
	}
	f.request(t, "POST", "/v1/access/links", "operator-secret", api.CreateAccessLink{Login: "mia", Name: "mia", ExpiresAt: f.now.Add(time.Hour)}, 201, &created)
	parsed, err := url.Parse(created.Link.URL)
	if err != nil {
		t.Fatal(err)
	}
	fragment, _ := url.ParseQuery(parsed.Fragment)
	mia := signInHandle(t, f.h, g, &f.now, "mia", fragment.Get("token"))
	if got := roster(here, mia); len(got) != 0 {
		t.Fatalf("a person signed in on this loopback saw this computer's runner as theirs: %+v", got)
	}
}
