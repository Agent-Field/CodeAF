package main

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
	factorygithub "github.com/Agent-Field/codeaf/internal/factory/github"
	"github.com/Agent-Field/codeaf/internal/factory/pipeline"
	"github.com/Agent-Field/codeaf/internal/factory/store"
	"github.com/Agent-Field/codeaf/internal/home"
)

// memberGitHubStandIn is GitHub as the organization's members reach it: it
// serves acme/api's pipeline file and keeps every access it was called with.
func memberGitHubStandIn(t *testing.T) *[]string {
	t.Helper()
	t.Cleanup(resetFactoryMemberReads)
	t.Setenv(home.EnvVar, t.TempDir())
	// The server's own connection, which a member's read must never use.
	t.Setenv("GH_TOKEN", "server-token")
	var mu sync.Mutex
	seen := &[]string{}
	gh := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		*seen = append(*seen, strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer "))
		mu.Unlock()
		if r.URL.Path == "/users/visitor" {
			_ = json.NewEncoder(w).Encode(map[string]string{"login": "visitor"})
			return
		}
		if r.URL.Path != "/repos/acme/api/contents/"+pipeline.RepoFile {
			http.NotFound(w, r)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]string{"type": "file", "encoding": "base64", "sha": "abc123",
			"content": base64.StdEncoding.EncodeToString([]byte("pipeline:\n  issue: [test]\nsteps:\n  test: The member's prompt\n"))})
	}))
	t.Cleanup(gh.Close)
	previous := factoryMemberGitHubBase
	factoryMemberGitHubBase = gh.URL
	t.Cleanup(func() { factoryMemberGitHubBase = previous })
	return seen
}

// A MEMBER'S READ OF A REPOSITORY'S PIPELINE on the organization's server goes
// to GitHub with that member's own access, never the server's connection.
func TestAMembersPipelineReadUsesTheirOwnGitHubAccess(t *testing.T) {
	seen := memberGitHubStandIn(t)
	ctx := factorygithub.WithMember(context.Background(), "abir", func() (string, error) { return "gh-abir", nil })
	f, err := factoryPipelineRead(ctx, nil, "acme/api", "")
	if err != nil || f.Source != pipeline.SourceFile || f.Steps["test"].Prompt != "The member's prompt" {
		t.Fatalf("abir's read = %+v, %v", f.Steps, err)
	}
	if len(*seen) == 0 {
		t.Fatal("abir's read never reached GitHub")
	}
	for _, token := range *seen {
		if token != "gh-abir" {
			t.Fatalf("abir's read called GitHub as %q", token)
		}
	}
}

// A member with no GitHub access is told what to add, and GitHub is not asked.
func TestAMemberWithNoGitHubAccessReadsNothing(t *testing.T) {
	seen := memberGitHubStandIn(t)
	ctx := factorygithub.WithMember(context.Background(), "abir", func() (string, error) { return "", nil })
	_, err := factoryPipelineRead(ctx, nil, "acme/api", "")
	var needs factory.NeedsGitHubAccess
	if !errors.As(err, &needs) || needs.Repo != "acme/api" {
		t.Fatalf("a member with no access = %v", err)
	}
	if len(*seen) != 0 {
		t.Fatalf("GitHub was asked as %q", *seen)
	}
}

// THE ORGANIZATION SERVER'S OWN RECIPE READ (the queue, a repository list)
// asks GitHub nothing: it shows what a member's read last found.
func TestTheServersRecipeReadAsksGitHubNothing(t *testing.T) {
	seen := memberGitHubStandIn(t)
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	seam := factory.LocalSeam(st, time.Now(), factoryServerPipelineOption(st), factory.WithRepoDirs(st.CheckoutDir))
	if _, _, _, err := seam.RecipeAt("acme/api"); err != nil {
		t.Fatalf("the server's recipe before any member read = %v", err)
	}
	if len(*seen) != 0 {
		t.Fatalf("the server's recipe asked GitHub as %q", *seen)
	}
	ctx := factorygithub.WithMember(context.Background(), "abir", func() (string, error) { return "gh-abir", nil })
	if _, err := factoryPipelineRead(ctx, nil, "acme/api", ""); err != nil {
		t.Fatal(err)
	}
	asked := len(*seen)
	r, _, _, err := seam.RecipeAt("acme/api")
	if err != nil || len(r.Stages) != 1 || r.Stages[0].Ask != "The member's prompt" {
		t.Fatalf("the server's recipe after abir's read = %+v, %v", r, err)
	}
	if len(*seen) != asked {
		t.Fatalf("the server's recipe asked GitHub again as %q", (*seen)[asked:])
	}
}

func TestSharedAppPipelineLoaderRenewsAccess(t *testing.T) {
	seen := memberGitHubStandIn(t)
	current := "first"
	ctx := factorygithub.WithMember(context.Background(), "abir", func() (string, error) { return current, nil })
	loader := factoryMemberRules(ctx, current)
	current = "renewed"
	if _, err := loader.Load(ctx, "acme/api", "", ""); err != nil {
		t.Fatal(err)
	}
	if len(*seen) == 0 || (*seen)[0] != current {
		t.Fatal("loader retained stale access")
	}
}

func TestMemberLoadersSeparateSharedCredentials(t *testing.T) {
	seen := memberGitHubStandIn(t)
	current := "shared"
	member := func(name string) context.Context {
		return factorygithub.WithCaller(t.Context(), func() (string, error) { return name, nil }, func(handle string) (string, error) {
			if handle == "first" {
				return current, nil
			}
			return "shared", nil
		})
	}
	first, second := member("first"), member("second")
	factoryMemberRules(first, current)
	factoryMemberPeople(first, current)
	current = "replacement"
	if _, err := factoryMainRead(second, "acme/api", "", ""); err != nil {
		t.Fatal(err)
	}
	pipelineCalls := len(*seen)
	if _, err := factoryMemberProfile(nil)(second, "visitor"); err != nil {
		t.Fatal(err)
	}
	if pipelineCalls == 0 || len(*seen) == pipelineCalls {
		t.Fatal("expected both uncached reads")
	}
	for i, token := range *seen {
		if token != "shared" {
			t.Errorf("request %d used another member's replacement", i)
		}
	}
}

func TestPipelineRefusalByConnection(t *testing.T) {
	for _, tc := range []struct {
		status        int
		local, member string
	}{
		{403, "GitHub answered 403 when asked for it; check this computer's GitHub connection",
			"GitHub answered 403. Check your GitHub sign-in to this organization"},
		{404, "GitHub can't show this repository with this computer's connection",
			"GitHub can't show this repository with your GitHub sign-in to this organization"},
	} {
		t.Run(http.StatusText(tc.status), func(t *testing.T) {
			gh := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(tc.status)
			}))
			defer gh.Close()
			previous := factoryMemberGitHubBase
			factoryMemberGitHubBase = gh.URL
			defer func() { factoryMemberGitHubBase = previous }()
			defer resetFactoryMemberReads()

			read := func() (string, error) { return "gh-abir", nil }
			local := factorygithub.NewPipelineLoader(func(context.Context) factorygithub.PipelineAPI {
				return factoryMemberClient(read)
			})
			defer local.Close()
			_, err := local.Load(context.Background(), "acme/api", "", "")
			if got := pipeline.UnreadWhy(err); got != pipeline.RepoFile+": "+tc.local {
				t.Errorf("local refusal = %q, want %q", got, tc.local)
			}
			ctx := factorygithub.WithMember(context.Background(), "abir", read)
			_, err = factoryMainRead(ctx, "acme/api", "", "")
			if got := pipeline.UnreadWhy(err); got != pipeline.RepoFile+": "+tc.member {
				t.Errorf("member refusal = %q, want %q", got, tc.member)
			}
		})
	}
}
