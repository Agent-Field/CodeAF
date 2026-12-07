package run

import (
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/Agent-Field/codeaf/internal/factory"
)

// doorServer is an organization server's job git door that records what
// reaches it and refuses everything, so git fails after its first request.
func doorServer(t *testing.T) (*httptest.Server, func() []string) {
	t.Helper()
	var mu sync.Mutex
	var seen []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		seen = append(seen, r.Method+" "+r.URL.RequestURI()+" "+r.Header.Get("Authorization"))
		mu.Unlock()
		http.Error(w, "no", http.StatusForbidden)
	}))
	t.Cleanup(srv.Close)
	return srv, func() []string { mu.Lock(); defer mu.Unlock(); return append([]string(nil), seen...) }
}

// A GIT BOUND TO A JOB ON THE SERVER RUNNER GOES THROUGH THAT JOB'S DOOR:
// github.com is rewritten to the job's git door, which is opened with the
// runner's service access, and the profile's own token is never sent.
func TestAJobBoundGitFetchesAndPushesThroughTheJobsDoor(t *testing.T) {
	dir := gitRig(t)
	mustGit(t, dir, "remote", "add", "origin", "https://github.com/acme/api.git")
	srv, seen := doorServer(t)
	git := ExecGit{Token: func() string { return "shared-token" }, Door: &GitDoor{Base: srv.URL, Access: "cfs_runner"}}

	bound := JobGit(git, factory.Item{ID: 7, Repo: "acme/api"})
	if _, err := bound.Run(dir, "fetch", "origin", "main"); err == nil {
		t.Fatal("the door refused, but the fetch succeeded")
	}
	if _, err := bound.Run(dir, "push", "origin", "main"); err == nil {
		t.Fatal("the door refused, but the push succeeded")
	}
	basic := "basic " + base64.StdEncoding.EncodeToString([]byte("x-access-token:cfs_runner"))
	got := seen()
	want := []string{
		"GET /v1/factory/git/7/github.com/acme/api.git/info/refs?service=git-upload-pack " + basic,
		"GET /v1/factory/git/7/github.com/acme/api.git/info/refs?service=git-receive-pack " + basic,
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("the door saw\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	for _, line := range got {
		if strings.Contains(line, base64.StdEncoding.EncodeToString([]byte("x-access-token:shared-token"))) {
			t.Fatal("the shared token reached the door")
		}
	}
}

// A GIT ON THE SERVER RUNNER THAT NAMES NO JOB CARRIES NO CREDENTIAL AT ALL:
// it never falls back to a shared token.
func TestTheServerRunnersGitWithoutAJobCarriesNoCredential(t *testing.T) {
	git := ExecGit{Token: func() string { return "shared-token" }, Door: &GitDoor{Base: "http://codeaf:8787", Access: "cfs_runner"}}
	for _, kv := range git.env() {
		if strings.HasPrefix(kv, "GIT_CONFIG_") && strings.Contains(kv, "extraheader") {
			t.Fatalf("a git with no job carries %q", kv)
		}
	}
}
