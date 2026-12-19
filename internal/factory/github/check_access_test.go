package github

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
	forge "github.com/Agent-Field/codeaf/internal/praf/github"
)

type checkTransport func(*http.Request) (*http.Response, error)

func (f checkTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// Check permissions and rate pauses outlive individual test fixtures.
var checkHostID atomic.Uint64

func TestFollowingPRCheckAccess(t *testing.T) {
	for _, mode := range []string{"neither", "statuses", "statuses failing", "check runs only", "checks", "limited"} {
		exercise := func(t *testing.T, mode string) {
			t.Helper()
			calls := map[string]int{}
			handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls[r.URL.Path]++
				switch {
				case strings.HasSuffix(r.URL.Path, "/check-runs"):
					if mode == "limited" {
						w.Header().Set("X-RateLimit-Remaining", "0")
						w.Header().Set("X-RateLimit-Reset", strconv.FormatInt(time.Now().Add(time.Hour).Unix(), 10))
						w.WriteHeader(403)
						fmt.Fprint(w, `{"message":"Resource not accessible by integration"}`)
						return
					}
					if mode != "checks" && mode != "check runs only" {
						w.WriteHeader(403)
						fmt.Fprint(w, `{"message":"Resource not accessible by personal access token"}`)
						return
					}
					fmt.Fprint(w, `{"total_count":1,"check_runs":[{"name":"ci","status":"completed","conclusion":"success"}]}`)
				case strings.HasSuffix(r.URL.Path, "/status"):
					if mode == "neither" || mode == "check runs only" {
						w.WriteHeader(403)
						fmt.Fprint(w, `{"message":"Resource not accessible by integration"}`)
						return
					}
					if mode == "statuses failing" {
						fmt.Fprint(w, `{"total_count":1,"statuses":[{"context":"ci","state":"failure"}]}`)
					} else if mode == "statuses" {
						fmt.Fprint(w, `{"total_count":1,"statuses":[{"context":"ci","state":"pending"}]}`)
					} else {
						fmt.Fprint(w, `{"statuses":[]}`)
					}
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
			transport := checkTransport(func(r *http.Request) (*http.Response, error) {
				w := httptest.NewRecorder()
				handler.ServeHTTP(w, r)
				return w.Result(), nil
			})
			baseURL := fmt.Sprintf("http://checks-%d.test", checkHostID.Add(1))
			api := forge.NewClient(t.Name()).WithBaseURL(baseURL).WithHTTPClient(&http.Client{Transport: transport}).WithSleep(func(context.Context, time.Duration) error { return nil })
			src := New(api, nil, nil)
			st := openStore(t)
			var jobs []int
			for n := 1; n <= 2; n++ {
				it, err := st.Create(factory.Item{Repo: "acme/api", Kind: factory.KindIssue, Num: n, State: factory.StateShipped, Publish: "pr", HeadCommit: "head", Cap: 10, PullRequest: &factory.PullRequest{Number: n, State: factory.PROpen, HeadSHA: "head"}, FollowUp: &factory.PRFollowUp{Kind: "pr", State: "watching", Limit: 3}, Stream: &factory.Stream{}})
				if err != nil {
					t.Fatal(err)
				}
				jobs = append(jobs, it.ID)
			}
			for range 5 {
				if err := followOpened(context.Background(), src, st); err != nil {
					t.Fatal(err)
				}
			}
			if n := calls["/repos/acme/api/commits/head/check-runs"]; n != 1 && mode != "checks" && mode != "check runs only" {
				t.Fatalf("check-runs called %d times", n)
			}
			if mode == "neither" && calls["/repos/acme/api/commits/head/status"] != 1 {
				t.Fatalf("statuses repeatedly probed: %v", calls)
			}
			for _, id := range jobs {
				it, err := st.Get(id)
				if err != nil {
					t.Fatal(err)
				}
				warnings := 0
				for _, line := range it.Stream.Log {
					if strings.Contains(line.Text, "This GitHub token can't read check results for acme/api.") {
						warnings++
					}
				}
				wantWarnings := 1
				if mode == "checks" || mode == "limited" {
					wantWarnings = 0
				}
				if warnings != wantWarnings {
					t.Fatalf("job %d warning count=%d want=%d: %+v", id, warnings, wantWarnings, it.Stream.Log)
				}
				switch mode {
				case "neither":
					if it.State != factory.StateNeedsYou || it.FollowUp.State != "needs_you" || !strings.Contains(it.Question, "Commit statuses: read") || !strings.Contains(it.Question, "no Checks permission") {
						t.Fatalf("job kept waiting: state=%s follow=%+v", it.State, it.FollowUp)
					}
					if it.PullRequest.NoChecks || factory.ReadinessGate(it) == nil {
						t.Fatal("unreadable CI became no CI")
					}
				case "statuses":
					if it.PullRequest.Checks.Pending != 1 || it.FollowUp.State != "watching" {
						t.Fatalf("readable statuses discarded: %+v %+v", it.PullRequest, it.FollowUp)
					}
				case "statuses failing":
					if it.PullRequest.Checks.Failed != 1 || it.State != factory.StateQueued || it.FollowUp.Attempt != 1 {
						t.Fatalf("readable failure not followed: %+v %+v", it.PullRequest, it.FollowUp)
					}
				case "check runs only":
					if it.PullRequest.Checks.Passed != 1 || it.PullRequest.ChecksRead || it.PullRequest.ReadinessKey != "" {
						t.Fatalf("partial check runs discarded or authorized readiness: %+v", it.PullRequest)
					}
				case "checks":
					if !it.PullRequest.ChecksRead || it.PullRequest.Checks.Passed != 1 || it.FollowUp.State != "healthy" {
						t.Fatalf("working token changed: %+v %+v", it.PullRequest, it.FollowUp)
					}
				case "limited":
					if len(it.PullRequest.Problems) != 1 || it.PullRequest.Problems[0].Code != "transient" || it.State != factory.StateShipped {
						t.Fatalf("quota mistaken for permission: %+v", it)
					}
				}
			}
			if mode == "neither" {
				mode = "checks"
				restored := forge.NewClient(t.Name() + "-restored").WithBaseURL(baseURL).WithHTTPClient(&http.Client{Transport: transport})
				if err := followOpened(context.Background(), New(restored, nil, nil), st); err != nil {
					t.Fatal(err)
				}
				for _, id := range jobs {
					it, _ := st.Get(id)
					if it.State != factory.StateShipped || it.FollowUp.State != "healthy" || it.Question != "" {
						t.Fatalf("credential change did not release permission pause: %+v", it)
					}
					warnings := 0
					for _, line := range it.Stream.Log {
						if strings.Contains(line.Text, "This GitHub token can't read") {
							warnings++
						}
					}
					if warnings != 1 {
						t.Fatalf("recovery repeated warning: %d", warnings)
					}
				}
			}
		}
		t.Run(mode, func(t *testing.T) {
			exercise(t, mode)
			// A fresh transport must see its own probes even when the test name repeats.
			if mode == "neither" {
				exercise(t, mode)
			}
		})
	}
}
