package main

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
	factoryrun "github.com/Agent-Field/codeaf/internal/factory/run"
)

// orgDoors is an organization server's job doors that record what reaches
// them: the API door answers abir's login, the git door refuses.
func orgDoors(t *testing.T) (*httptest.Server, func() []string) {
	t.Helper()
	var mu sync.Mutex
	var seen []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		seen = append(seen, r.Method+" "+r.URL.Path+" "+r.Header.Get("Authorization"))
		mu.Unlock()
		if r.URL.Path == "/v1/factory/github/7/user" {
			_, _ = io.WriteString(w, `{"login":"abir"}`)
			return
		}
		http.Error(w, "no", http.StatusForbidden)
	}))
	t.Cleanup(srv.Close)
	return srv, func() []string { mu.Lock(); defer mu.Unlock(); return append([]string(nil), seen...) }
}

// THE SERVER RUNNER PUBLISHES A JOB AS ITS STARTER, THROUGH THE JOB'S DOORS:
// its GitHub calls go to the job's API door and its push to the job's git
// door, both with the runner's service access, and no GitHub token of this
// machine is read.
func TestTheServerRunnerPublishesAJobThroughItsDoors(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git on this machine")
	}
	srv, seen := orgDoors(t)
	t.Setenv("GH_TOKEN", "shared-token")
	publisher := factoryServerPublisher(&factoryrun.GitDoor{Base: srv.URL, Access: "cfs_runner"})
	it := factory.Item{ID: 7, Repo: "acme/api", Starter: "abir"}
	target, err := publisher(context.Background(), it)
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(t.TempDir(), "api")
	for _, args := range [][]string{{"init", "-q", "-b", "main", dir}, {"-C", dir, "remote", "add", "origin", "https://github.com/acme/api.git"},
		{"-C", dir, "-c", "user.name=t", "-c", "user.email=t@example.invalid", "commit", "-q", "--allow-empty", "-m", "one"}} {
		if out, err := exec.Command("git", args...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %s", args, out)
		}
	}
	if err := target.Push(dir, "main"); err == nil {
		t.Fatal("the git door refused, but the push succeeded")
	}
	got := strings.Join(seen(), "\n")
	if !strings.Contains(got, "GET /v1/factory/github/7/user Bearer cfs_runner") {
		t.Fatalf("the API door saw\n%s", got)
	}
	if !strings.Contains(got, "GET /v1/factory/git/7/github.com/acme/api.git/info/refs") {
		t.Fatalf("the git door saw\n%s", got)
	}
	if strings.Contains(got, "shared-token") {
		t.Fatal("this machine's GitHub token reached the organization server")
	}
}

// A JOB WHOSE STARTER IS NOT WHOM THE DOOR SPEAKS FOR IS NOT PUBLISHED.
func TestTheServerRunnerRefusesToPublishAsSomeoneElse(t *testing.T) {
	srv, _ := orgDoors(t)
	publisher := factoryServerPublisher(&factoryrun.GitDoor{Base: srv.URL, Access: "cfs_runner"})
	if _, err := publisher(context.Background(), factory.Item{ID: 7, Repo: "acme/api", Starter: "mia"}); err == nil {
		t.Fatal("a job of mia's published through a door that speaks for abir")
	}
}

// A STEP'S NODE THAT DECLARES git_access IS HANDED THE JOB'S DOORS and the
// job's own git access (cfg_…), never a GitHub token or its model access; a node that does not declare it, or
// a job that is not the server runner's, is handed nothing.
func TestAServerRunnerStepHandsItsNodeTheJobsDoorsWhenItAsks(t *testing.T) {
	it := factory.Item{ID: 7, Repo: "acme/api", Starter: "abir"}
	r := &afRemote{door: &factoryrun.GitDoor{Base: "http://codeaf:8787", Access: "cfs_runner"}}
	opened := context.WithValue(context.Background(), factoryModelAccessKey{}, "cfj_job7")
	opened = context.WithValue(opened, factoryJobGitAccessKey{}, "cfg_job7")
	ctx := r.withGitAccess(opened, it)

	input := map[string]any{}
	afGiveAccess(ctx, map[string]string{"git_access": "object", "model_access": "string"}, input)
	got, ok := input["git_access"].(api.FactoryGitAccess)
	want := api.FactoryGitAccess{GitURL: "http://codeaf:8787/v1/factory/git/7/github.com/", APIURL: "http://codeaf:8787/v1/factory/github/7",
		Username: "x-access-token", Password: "cfg_job7", Repo: "acme/api",
		AuthorName: "abir", AuthorEmail: "abir@users.noreply.github.com"}
	if !ok || got != want {
		t.Fatalf("git_access = %#v\nwant %#v", input["git_access"], want)
	}

	// A job with no person commits as codeaf, as the job's own steps do.
	nobody := factory.Item{ID: 8, Repo: "acme/api"}
	unpersoned := map[string]any{}
	afGiveAccess(r.withGitAccess(opened, nobody), map[string]string{"git_access": "object"}, unpersoned)
	got, ok = unpersoned["git_access"].(api.FactoryGitAccess)
	if !ok || got.AuthorName != "codeaf" || got.AuthorEmail != "codeaf@users.noreply.github.com" {
		t.Fatalf("no person: git_access = %#v, want author codeaf <codeaf@users.noreply.github.com>", unpersoned["git_access"])
	}

	undeclared := map[string]any{}
	afGiveAccess(ctx, map[string]string{"model_access": "string"}, undeclared)
	if _, given := undeclared["git_access"]; given {
		t.Fatal("a node that did not declare git_access was handed it")
	}
	local := (&afRemote{}).withGitAccess(opened, it)
	notOurs := map[string]any{}
	afGiveAccess(local, map[string]string{"git_access": "object"}, notOurs)
	if _, given := notOurs["git_access"]; given {
		t.Fatal("a job that is not the server runner's was handed a door")
	}
}
