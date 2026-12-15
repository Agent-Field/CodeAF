package serve

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
)

func TestRepoInventoryVisibility(t *testing.T) {
	f, walks := newTeamReposFixture(t)
	saved, err := f.st.AvailableRepos()
	if err != nil {
		t.Fatal(err)
	}
	saved.Repos = nil
	for i := 0; i < 74; i++ {
		saved.Repos = append(saved.Repos, factory.RepoInfo{Full: fmt.Sprintf("acme/r%d", i)})
	}
	if err = f.st.SetAvailableRepos(saved); err != nil {
		t.Fatal(err)
	}
	if err = f.st.SetRepos([]string{"acme/r0", "acme/r1"}); err != nil {
		t.Fatal(err)
	}
	var active, peak, calls atomic.Int32
	f.h.config.GitHubHTTPClient = &http.Client{Transport: githubTransport(func(r *http.Request) (*http.Response, error) {
		calls.Add(1)
		n := active.Add(1)
		defer active.Add(-1)
		for p := peak.Load(); n > p && !peak.CompareAndSwap(p, n); p = peak.Load() {
		}
		time.Sleep(time.Millisecond * 5)
		status := http.StatusOK
		if r.URL.Path == "/repos/acme/r10" {
			status = http.StatusNotFound
		}
		return &http.Response{StatusCode: status, Header: http.Header{}, Body: io.NopCloser(strings.NewReader("{}"))}, nil
	})}
	// A team member with a GitHub session sees the watched set plus their own grants.
	f.h.sessions.mu.Lock()
	s := f.h.sessions.ids[sessionHash("member-session")]
	s.githubToken = "fake-viewer"
	f.h.sessions.ids[sessionHash("member-session")] = s
	f.h.sessions.mu.Unlock()
	get := func(path string) *httptest.ResponseRecorder {
		return identityRequest(f.h, "GET", path, "", "member-session", nil)
	}
	watched := []string{"acme/r0", "acme/r1"}
	assertReposList(t, get("/v1/repos?watched=1"), saved.ReadAt, watched, watched)
	if got := calls.Load(); got != 2 {
		t.Fatalf("watched asked for %d grants", got)
	}
	peak.Store(0)
	var visible []string
	for i, repo := range saved.Repos {
		if i != 10 {
			visible = append(visible, repo.Full)
		}
	}
	assertReposList(t, get("/v1/repos"), saved.ReadAt, watched, visible)
	if peak.Load() < 2 || peak.Load() > 8 || calls.Load() != 74 {
		t.Fatalf("peak=%d calls=%d", peak.Load(), calls.Load())
	}
	assertReposList(t, get("/v1/repos"), saved.ReadAt, watched, visible)
	if calls.Load() != 74 || walks.Load() != 0 {
		t.Fatalf("cached inventory repeated checks or discovery")
	}
}

func TestWatchedReposSkipsDiscoveryOnColdStore(t *testing.T) {
	f, walks := newTeamReposFixture(t)
	saved, err := f.st.AvailableRepos()
	if err != nil {
		t.Fatal(err)
	}
	saved.Credential = "another-account"
	saved.Repos = []factory.RepoInfo{{Full: "acme/on"}}
	if err = f.st.SetAvailableRepos(saved); err != nil {
		t.Fatal(err)
	}
	w := identityRequest(f.h, "GET", "/v1/repos?watched=1", "", "member-session", nil)
	assertReposList(t, w, time.Time{}, []string{"acme/on"}, nil)
	if walks.Load() != 0 {
		t.Fatal("watched list triggered discovery")
	}
}

func TestRepoInventoryStopsAfterExpiredSignIn(t *testing.T) {
	f, _ := newTeamReposFixture(t)
	names := make([]string, 20)
	for i := range names {
		names[i] = fmt.Sprintf("acme/r%d", i)
	}
	if err := f.st.SetRepos(names); err != nil {
		t.Fatal(err)
	}
	var calls atomic.Int32
	f.h.config.GitHubHTTPClient = &http.Client{Transport: githubTransport(func(r *http.Request) (*http.Response, error) {
		calls.Add(1)
		return &http.Response{StatusCode: http.StatusUnauthorized, Header: http.Header{}, Body: io.NopCloser(strings.NewReader("{}"))}, nil
	})}
	w := identityRequest(f.h, "GET", "/v1/repos?watched=1", "", "owner-session", nil)
	if w.Code != http.StatusUnauthorized || strings.Contains(w.Body.String(), "acme/") || calls.Load() > inventoryBatch {
		t.Fatalf("expired inventory: status=%d probes=%d", w.Code, calls.Load())
	}
}

func TestRepoInventoryPreservesDiscoverySignInRefusal(t *testing.T) {
	f, walks := newTeamReposFixture(t)
	saved, err := f.st.AvailableRepos()
	if err != nil {
		t.Fatal(err)
	}
	f.h.reposRead.mu.Lock()
	f.h.reposRead.key = saved.Credential
	f.h.reposRead.err = githubStatusError(http.StatusUnauthorized)
	f.h.reposRead.mu.Unlock()
	w := identityRequest(f.h, "GET", "/v1/repos?watched=1", "", "owner-session", nil)
	if w.Code == http.StatusOK || strings.Contains(w.Body.String(), "acme/") || walks.Load() != 0 {
		t.Fatalf("refused inventory: status=%d walks=%d", w.Code, walks.Load())
	}
}
