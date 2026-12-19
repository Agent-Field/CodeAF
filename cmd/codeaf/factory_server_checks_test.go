package main

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/store"
	"github.com/Agent-Field/codeaf/internal/home"
)

// checkCall is one request the stand-in saw: the access it carried and where.
type checkCall struct{ token, path string }

// serverChecksStandIn is GitHub as the organization's server and its member
// abir reach it: it serves acme/api's pull request 7 and its head's checks,
// answering by access. The server's own token (server-token) can read the
// commit's statuses but is refused its check runs, as a fine-grained token is;
// abir's (gh-abir) reads both. It keeps every call it was made with.
func serverChecksStandIn(t *testing.T) (*httptest.Server, *[]checkCall) {
	t.Helper()
	t.Cleanup(resetFactoryMemberReads)
	t.Setenv(home.EnvVar, t.TempDir())
	t.Setenv("GH_TOKEN", "server-token")
	var mu sync.Mutex
	seen := &[]checkCall{}
	record := func(r *http.Request) string {
		token := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
		mu.Lock()
		*seen = append(*seen, checkCall{token, r.URL.Path})
		mu.Unlock()
		return token
	}
	gh := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		token := record(r)
		switch {
		case strings.HasSuffix(r.URL.Path, "/check-runs"):
			if token != "gh-abir" {
				w.WriteHeader(http.StatusForbidden)
				fmt.Fprint(w, `{"message":"Resource not accessible by personal access token"}`)
				return
			}
			fmt.Fprint(w, `{"total_count":1,"check_runs":[{"name":"ci","status":"completed","conclusion":"success"}]}`)
		case strings.HasSuffix(r.URL.Path, "/status"):
			if token != "gh-abir" && token != "server-token" {
				w.WriteHeader(http.StatusUnauthorized)
				fmt.Fprint(w, `{"message":"Bad credentials"}`)
				return
			}
			fmt.Fprint(w, `{"statuses":[]}`)
		case strings.Contains(r.URL.Path, "/pulls/") && !strings.HasSuffix(r.URL.Path, "/files") && !strings.HasSuffix(r.URL.Path, "/reviews") && !strings.HasSuffix(r.URL.Path, "/comments"):
			if strings.Contains(r.Header.Get("Accept"), "diff") {
				fmt.Fprint(w, "diff --git a/a.go b/a.go\n+fixed\n")
				return
			}
			n, _ := strconv.Atoi(r.URL.Path[strings.LastIndex(r.URL.Path, "/")+1:])
			fmt.Fprintf(w, `{"number":%d,"state":"open","draft":false,"mergeable":true,"changed_files":1,"title":"Fix","body":"Verified","head":{"sha":"head"},"base":{"ref":"main","sha":"base"}}`, n)
		case strings.HasSuffix(r.URL.Path, "/files"):
			fmt.Fprint(w, `[{"filename":"a.go","status":"modified","additions":1}]`)
		case strings.Contains(r.URL.Path, "/protection"), strings.Contains(r.URL.Path, "/actions/"), strings.Contains(r.URL.Path, "/check-runs/"):
			w.WriteHeader(http.StatusNotFound)
		case strings.HasSuffix(r.URL.Path, "/reviews"), strings.HasSuffix(r.URL.Path, "/comments"), strings.Contains(r.URL.Path, "/rules/branches/"):
			fmt.Fprint(w, `[]`)
		default:
			t.Errorf("unexpected request %s %s", r.Method, r.URL)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(gh.Close)
	previousServer, previousMember := factoryServerGitHubBase, factoryMemberGitHubBase
	factoryServerGitHubBase, factoryMemberGitHubBase = gh.URL, gh.URL
	t.Cleanup(func() { factoryServerGitHubBase, factoryMemberGitHubBase = previousServer, previousMember })
	return gh, seen
}

// serverChecksJob is abir's shipped issue job whose pull request 7 is open on
// head "head", in a store watching acme/api.
func serverChecksJob(t *testing.T, starter string) (*store.Store, factory.Item) {
	t.Helper()
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := st.SetRepos([]string{"acme/api"}); err != nil {
		t.Fatal(err)
	}
	it, err := st.Create(factory.Item{Repo: "acme/api", Kind: factory.KindIssue, Num: 7, State: factory.StateShipped, Publish: "pr", HeadCommit: "head",
		Starter: starter, PullRequest: &factory.PullRequest{Number: 7, State: factory.PROpen, HeadSHA: "head"}})
	if err != nil {
		t.Fatal(err)
	}
	return st, it
}

// tokensFor is where the server's own read credential would be kept.
func tokensFor(t *testing.T) string {
	t.Helper()
	return home.Join("tokens.json")
}

func problemsText(pr factory.PullRequest) string {
	var b strings.Builder
	for _, p := range pr.Problems {
		b.WriteString(p.Code)
		b.WriteString(": ")
		b.WriteString(p.Summary)
		b.WriteString("\n")
	}
	return b.String()
}

// THE ORGANIZATION SERVER'S FOLLOW LOOP READS CHECK RUNS AS THE JOB'S PERSON:
// its own fine-grained token is refused them, so the merge gate's read asks
// once more with the member's GitHub access, for that one read only: the
// member's token reaches the head's status and check-runs endpoints and
// nothing else, and every other read is the server's own.
func TestServerChecksReadTheJobPersonsCheckRuns(t *testing.T) {
	_, seen := serverChecksStandIn(t)
	st, it := serverChecksJob(t, "abir")
	ctx := context.Background()
	asked := 0
	src := factoryServerPollSource(ctx, st, tokensFor(t), factoryServerChecks(func(handle string) (string, error) {
		asked++
		if handle != "abir" {
			t.Errorf("the server asked for %q's access; want abir", handle)
		}
		return "gh-abir", nil
	}))
	if src == nil {
		t.Fatal("no source: the server's token was not read")
	}
	pr, err := src.Follow(ctx, it)
	if err != nil {
		t.Fatal(err)
	}
	if !pr.ChecksRead || pr.Checks.Passed != 1 || len(pr.Problems) != 0 {
		t.Fatalf("the follow = %+v; want the check runs read as abir", pr)
	}
	if asked != 1 {
		t.Fatalf("the server asked for the member's access %d times; want 1", asked)
	}
	member, server := 0, 0
	for _, c := range *seen {
		switch c.token {
		case "gh-abir":
			member++
			if c.path != "/repos/acme/api/commits/head/status" && c.path != "/repos/acme/api/commits/head/check-runs" {
				t.Errorf("abir's access reached %s; want only the head's checks", c.path)
			}
		case "server-token":
			server++
		default:
			t.Errorf("GitHub was asked as %q at %s", c.token, c.path)
		}
	}
	if member == 0 || server == 0 {
		t.Fatalf("member reads %d, server reads %d of %v", member, server, *seen)
	}
	for _, path := range []string{"/repos/acme/api/pulls/7", "/repos/acme/api/pulls/7/files"} {
		memberOn := false
		for _, c := range *seen {
			memberOn = memberOn || (c.token == "gh-abir" && c.path == path)
		}
		if memberOn {
			t.Errorf("abir's access reached %s", path)
		}
	}
}

// A member with no GitHub access lends nothing: the server's own refusal is
// the one the job reports, and the member is not blamed.
func TestServerChecksWithNoMemberAccessKeepTheServersRefusal(t *testing.T) {
	_, seen := serverChecksStandIn(t)
	st, it := serverChecksJob(t, "abir")
	ctx := context.Background()
	src := factoryServerPollSource(ctx, st, tokensFor(t), factoryServerChecks(func(string) (string, error) { return "  ", nil }))
	pr, err := src.Follow(ctx, it)
	if err != nil {
		t.Fatal(err)
	}
	if pr.ChecksRead || !strings.Contains(problemsText(pr), "no Checks permission") {
		t.Fatalf("the follow = %+v; want the server's own refusal", pr)
	}
	for _, c := range *seen {
		if c.token != "server-token" {
			t.Errorf("GitHub was asked as %q at %s", c.token, c.path)
		}
	}
}

// A failed lookup is not the job's problem: the server's own refusal is.
func TestServerChecksSwallowALookupError(t *testing.T) {
	_, _ = serverChecksStandIn(t)
	st, it := serverChecksJob(t, "abir")
	ctx := context.Background()
	src := factoryServerPollSource(ctx, st, tokensFor(t), factoryServerChecks(func(string) (string, error) {
		return "", errors.New("the session store is closed")
	}))
	pr, err := src.Follow(ctx, it)
	if err != nil {
		t.Fatal(err)
	}
	if pr.ChecksRead || !strings.Contains(problemsText(pr), "no Checks permission") {
		t.Fatalf("the follow = %+v; want the server's own refusal", pr)
	}
	if strings.Contains(problemsText(pr), "the session store is closed") {
		t.Fatalf("the lookup's error became the job's problem: %+v", pr.Problems)
	}
}

// With no lookup the follow reads as it always did: the server's own refusal.
func TestServerChecksWithoutALookupReadAsBefore(t *testing.T) {
	_, seen := serverChecksStandIn(t)
	st, it := serverChecksJob(t, "abir")
	ctx := context.Background()
	src := factoryServerPollSource(ctx, st, tokensFor(t), nil)
	pr, err := src.Follow(ctx, it)
	if err != nil {
		t.Fatal(err)
	}
	if pr.ChecksRead || !strings.Contains(problemsText(pr), "no Checks permission") {
		t.Fatalf("the follow = %+v; want the server's own refusal", pr)
	}
	for _, c := range *seen {
		if c.token != "server-token" {
			t.Errorf("GitHub was asked as %q at %s", c.token, c.path)
		}
	}
}

// A job with no person has nobody's access to lend: the server asks none.
func TestServerChecksAskNoAccessForAJobWithNoPerson(t *testing.T) {
	_, _ = serverChecksStandIn(t)
	st, it := serverChecksJob(t, "")
	ctx := context.Background()
	src := factoryServerPollSource(ctx, st, tokensFor(t), factoryServerChecks(func(handle string) (string, error) {
		t.Errorf("the server asked for %q's access for a job with no person", handle)
		return "gh-abir", nil
	}))
	pr, err := src.Follow(ctx, it)
	if err != nil {
		t.Fatal(err)
	}
	if pr.ChecksRead || !strings.Contains(problemsText(pr), "no Checks permission") {
		t.Fatalf("the follow = %+v; want the server's own refusal", pr)
	}
}

// A nil lookup is no hook at all.
func TestServerChecksOfANilLookupIsNil(t *testing.T) {
	var lookup func(string) (string, error)
	if factoryServerChecks(lookup) != nil {
		t.Fatal("a nil lookup gave a MemberChecks")
	}
}
