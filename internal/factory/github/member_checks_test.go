package github

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
	forge "github.com/Agent-Field/codeaf/internal/praf/github"
)

// memberCall is one request the stand-in GitHub answered, as (path, token).
type memberCall struct{ path, token string }

// memberForge is a stand-in GitHub that answers by the request's bearer
// token: server-token is refused check runs (a fine-grained personal access
// token) and reads statuses; member-token reads both. The fixtures cover
// every endpoint followPR touches, as TestFollowingPRCheckAccess does.
type memberForge struct {
	mu    sync.Mutex
	calls []memberCall
	// memberDenied makes member-token's check-runs answer 403 as well.
	memberDenied bool
	// serverReads makes server-token's check-runs answer 200.
	serverReads bool
	// serverStatusPending makes server-token's /status carry one pending
	// status, the partial result a refused reader still returns.
	serverStatusPending bool
}

func (f *memberForge) record(path, token string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, memberCall{path, token})
}

// withToken lists every path called with the given token, in order.
func (f *memberForge) withToken(token string) []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []string
	for _, c := range f.calls {
		if c.token == token {
			out = append(out, c.path)
		}
	}
	return out
}

func (f *memberForge) handler(t *testing.T) http.Handler {
	t.Helper()
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		token := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
		f.record(r.URL.Path, token)
		switch {
		case strings.HasSuffix(r.URL.Path, "/check-runs"):
			if (token == "member-token" && !f.memberDenied) || (token == "server-token" && f.serverReads) {
				fmt.Fprint(w, `{"total_count":1,"check_runs":[{"name":"ci","status":"completed","conclusion":"success"}]}`)
				return
			}
			w.WriteHeader(403)
			fmt.Fprint(w, `{"message":"Resource not accessible by personal access token"}`)
		case strings.HasSuffix(r.URL.Path, "/status"):
			if token == "server-token" && f.serverStatusPending {
				fmt.Fprint(w, `{"total_count":1,"statuses":[{"context":"ci","state":"pending"}]}`)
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
			w.WriteHeader(404)
		case strings.HasSuffix(r.URL.Path, "/reviews"), strings.HasSuffix(r.URL.Path, "/comments"), strings.Contains(r.URL.Path, "/rules/branches/"):
			fmt.Fprint(w, `[]`)
		default:
			t.Errorf("unexpected request %s %s", r.Method, r.URL)
			w.WriteHeader(404)
		}
	})
}

// api is this source's reader on the stand-in, with the server's token.
func (f *memberForge) api(t *testing.T) API {
	t.Helper()
	return f.open(t, "server-token")
}

// member is a reader on the stand-in with the person's token, as a
// MemberChecks hook opens one.
func (f *memberForge) member(t *testing.T) CheckReader {
	t.Helper()
	return f.open(t, "member-token")
}

// open is a forge client on this stand-in with the given token, on a host of
// its own: check-read denials are cached per credential and host.
func (f *memberForge) open(t *testing.T, token string) API {
	t.Helper()
	handler := f.handler(t)
	transport := checkTransport(func(r *http.Request) (*http.Response, error) {
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		return w.Result(), nil
	})
	baseURL := fmt.Sprintf("http://members-%d.test", checkHostID.Add(1))
	return forge.NewClient(token).WithBaseURL(baseURL).WithHTTPClient(&http.Client{Transport: transport}).WithSleep(func(context.Context, time.Duration) error { return nil })
}

// refusedProblem is the "checks" problem of a followed pull request.
func refusedProblem(t *testing.T, pr factory.PullRequest) factory.PRReadProblem {
	t.Helper()
	for _, p := range pr.Problems {
		if p.Area == "checks" {
			return p
		}
	}
	t.Fatalf("no checks problem: %+v", pr.Problems)
	return factory.PRReadProblem{}
}

// refusedText fails unless the problem is the reader's own check-run refusal
// and nothing of a member error: the stable prefix, the fine-grained token
// sentence, and none of leaked.
func refusedText(t *testing.T, p factory.PRReadProblem, leaked string) {
	t.Helper()
	if !strings.HasPrefix(p.Detail, "This GitHub token can't read check results for acme/api.") || !strings.Contains(p.Detail, "no Checks permission") {
		t.Fatalf("not the reader's refusal: %+v", p)
	}
	if leaked != "" && strings.Contains(p.Detail, leaked) {
		t.Fatalf("a member error reached the problem: %+v", p)
	}
}

// memberOnlyCheckResults fails unless every call the person's token made was
// a check-result read of the job's own head commit: its check runs and the
// commit statuses client.CheckRuns reads beside them, and nothing else.
func memberOnlyCheckResults(t *testing.T, f *memberForge) {
	t.Helper()
	paths := f.withToken("member-token")
	if !slices.Contains(paths, "/repos/acme/api/commits/head/check-runs") {
		t.Fatalf("the member token never read the check runs: %v", paths)
	}
	for _, p := range paths {
		if p != "/repos/acme/api/commits/head/check-runs" && p != "/repos/acme/api/commits/head/status" {
			t.Fatalf("the member token was used beyond the head's check results: %v", paths)
		}
	}
}

// personSource is a source on the stand-in whose hook records each handle it
// is asked for and lends member-token. onFail, when set, is the hook's error.
func personSource(t *testing.T, f *memberForge, onFail error) (*Source, *[]string) {
	t.Helper()
	src := New(f.api(t), nil, nil)
	asked := &[]string{}
	src.SetMemberChecks(func(ctx context.Context, handle string) (CheckReader, error) {
		*asked = append(*asked, handle)
		if onFail != nil {
			return nil, onFail
		}
		return f.member(t), nil
	})
	return src, asked
}

// The server's token is refused check runs; the job's person's access is lent
// for that one read of that one commit, and only then.
func TestMemberChecksReadAsPerson(t *testing.T) {
	t.Run("person has access", func(t *testing.T) {
		f := &memberForge{}
		src, asked := personSource(t, f, nil)
		pr, err := src.followPR(context.Background(), "acme", "api", 7, nil, "abir")
		if err != nil {
			t.Fatal(err)
		}
		if !pr.ChecksRead || len(pr.CheckRuns) != 1 || pr.CheckRuns[0].Name != "ci" || pr.Checks.Passed != 1 || pr.CI != "ci ✓" {
			t.Fatalf("the member read was not used: %+v", pr)
		}
		for _, p := range pr.Problems {
			if p.Area == "checks" {
				t.Fatalf("a problem stayed after the member read: %+v", p)
			}
		}
		if got := fmt.Sprint(*asked); got != "[abir]" {
			t.Fatalf("member reader asked for %s", got)
		}
		memberOnlyCheckResults(t, f)
	})

	t.Run("person empty", func(t *testing.T) {
		f := &memberForge{}
		src, asked := personSource(t, f, nil)
		pr, _ := src.followPR(context.Background(), "acme", "api", 7, nil, "")
		if pr.ChecksRead {
			t.Fatal("a job with no person read checks")
		}
		refusedText(t, refusedProblem(t, pr), "")
		if len(*asked) != 0 || len(f.withToken("member-token")) != 0 {
			t.Fatalf("the member reader was opened for a job with no person: %v", *asked)
		}
	})

	t.Run("open hook errors", func(t *testing.T) {
		f := &memberForge{}
		src, _ := personSource(t, f, errors.New("vault sealed"))
		pr, _ := src.followPR(context.Background(), "acme", "api", 7, nil, "abir")
		if pr.ChecksRead {
			t.Fatal("a failed open read checks")
		}
		refusedText(t, refusedProblem(t, pr), "vault sealed")
		if len(f.withToken("member-token")) != 0 {
			t.Fatal("a token was used though the hook failed")
		}
	})

	t.Run("person has no access", func(t *testing.T) {
		f := &memberForge{}
		src := New(f.api(t), nil, nil)
		src.SetMemberChecks(func(ctx context.Context, handle string) (CheckReader, error) { return nil, nil })
		pr, _ := src.followPR(context.Background(), "acme", "api", 7, nil, "abir")
		if pr.ChecksRead {
			t.Fatal("a person without access read checks")
		}
		refusedText(t, refusedProblem(t, pr), "")
		if len(f.withToken("member-token")) != 0 {
			t.Fatal("a token was used though the person has none")
		}
	})

	t.Run("member also refused", func(t *testing.T) {
		f := &memberForge{memberDenied: true, serverStatusPending: true}
		src, _ := personSource(t, f, nil)
		pr, _ := src.followPR(context.Background(), "acme", "api", 7, nil, "abir")
		if pr.ChecksRead {
			t.Fatal("a second refusal read checks")
		}
		if len(pr.Problems) != 1 {
			t.Fatalf("the member's refusal added a problem: %+v", pr.Problems)
		}
		refusedText(t, refusedProblem(t, pr), "")
		// The reader's partial statuses are still stored, and never grant
		// readiness: the gate's own word refuses them.
		if pr.Checks.Pending != 1 || len(pr.CheckRuns) != 1 || pr.CheckRuns[0].Name != "ci" || pr.CI != "" {
			t.Fatalf("partial results not kept as partial: %+v", pr)
		}
		memberOnlyCheckResults(t, f)
	})

	t.Run("reader can read check runs", func(t *testing.T) {
		f := &memberForge{serverReads: true}
		src, asked := personSource(t, f, nil)
		pr, err := src.followPR(context.Background(), "acme", "api", 7, nil, "abir")
		if err != nil {
			t.Fatal(err)
		}
		if !pr.ChecksRead || pr.Checks.Passed != 1 {
			t.Fatalf("a readable reader did not read: %+v", pr)
		}
		if len(*asked) != 0 || len(f.withToken("member-token")) != 0 {
			t.Fatalf("the member reader was opened though the reader could read: %v", *asked)
		}
	})

	t.Run("no hook set", func(t *testing.T) {
		f := &memberForge{}
		src := New(f.api(t), nil, nil)
		pr, _ := src.followPR(context.Background(), "acme", "api", 7, nil, "abir")
		if pr.ChecksRead {
			t.Fatal("checks were read with no hook")
		}
		refusedText(t, refusedProblem(t, pr), "")
		if len(f.withToken("member-token")) != 0 {
			t.Fatal("a token was used with no hook set")
		}
	})

	t.Run("merge gate follow passes the person", func(t *testing.T) {
		f := &memberForge{}
		src, asked := personSource(t, f, nil)
		it := factory.Item{Repo: "acme/api", Starter: "abir", PullRequest: &factory.PullRequest{Number: 7, State: factory.PROpen, HeadSHA: "head"}}
		pr, err := src.Follow(context.Background(), it)
		if err != nil {
			t.Fatal(err)
		}
		if !pr.ChecksRead || len(pr.CheckRuns) != 1 || pr.Checks.Passed != 1 {
			t.Fatalf("the merge gate's read did not use the person: %+v", pr)
		}
		if got := fmt.Sprint(*asked); got != "[abir]" {
			t.Fatalf("member reader asked for %s", got)
		}
		memberOnlyCheckResults(t, f)
	})

	t.Run("opened follow passes the person", func(t *testing.T) {
		f := &memberForge{}
		src, asked := personSource(t, f, nil)
		st := openStore(t)
		it, err := st.Create(factory.Item{Repo: "acme/api", Taker: "abir", Kind: factory.KindIssue, Num: 7, State: factory.StateShipped, Publish: "pr", HeadCommit: "head", Cap: 10, PullRequest: &factory.PullRequest{Number: 7, State: factory.PROpen, HeadSHA: "head"}, FollowUp: &factory.PRFollowUp{Kind: "pr", State: "watching", Limit: 3}, Stream: &factory.Stream{}})
		if err != nil {
			t.Fatal(err)
		}
		if err := followOpened(context.Background(), src, st); err != nil {
			t.Fatal(err)
		}
		got, err := st.Get(it.ID)
		if err != nil {
			t.Fatal(err)
		}
		if got.PullRequest == nil || !got.PullRequest.ChecksRead || got.PullRequest.Checks.Passed != 1 {
			t.Fatalf("followOpened did not read as the person: %+v", got.PullRequest)
		}
		if got.State != factory.StateShipped || got.FollowUp == nil || got.FollowUp.State != "healthy" {
			t.Fatalf("a followed job did not settle healthy: %s %+v", got.State, got.FollowUp)
		}
		if got := fmt.Sprint(*asked); got != "[abir]" {
			t.Fatalf("member reader asked for %s", got)
		}
		memberOnlyCheckResults(t, f)
	})
}
