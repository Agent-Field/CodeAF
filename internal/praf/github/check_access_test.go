package github

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// Check permissions and rate pauses outlive individual test fixtures.
var checkHostID atomic.Uint64

func TestCheckPermissionsAreSharedPerRepositoryAndCredential(t *testing.T) {
	now := holdReadCacheClock(t)
	for _, denied := range []string{"check-runs", "status", "both"} {
		exercise := func(t *testing.T, denied string) {
			t.Helper()
			f, base := newCheckForge(t, func(w http.ResponseWriter, r *http.Request) {
				area := r.URL.Path[strings.LastIndex(r.URL.Path, "/")+1:]
				if area == denied || denied == "both" {
					w.WriteHeader(403)
					fmt.Fprint(w, `{"message":"Resource not accessible by personal access token"}`)
					return
				}
				if area == "status" {
					fmt.Fprint(w, `{"total_count":1,"statuses":[{"context":"ci","state":"pending"}]}`)
				} else {
					fmt.Fprint(w, `{"total_count":1,"check_runs":[{"name":"ci","status":"in_progress"}]}`)
				}
			})
			poll := func(token, repo, sha string) {
				t.Helper()
				state, runs, err := NewClient(token).WithBaseURL(base.baseURL).WithHTTPClient(base.httpClient).CheckRuns(context.Background(), "o", repo, sha)
				if err == nil {
					t.Fatal("missing access warning")
				}
				if denied != "both" && (state != ChecksRunning || len(runs) != 1) {
					t.Fatalf("readable results discarded: %s %+v %v", state, runs, err)
				}
			}
			for range 5 {
				poll("one", "r", "a")
				poll("one", "r", "b")
			}
			area := denied
			if area == "both" {
				area = "check-runs"
			}
			path := "GET /repos/o/r/commits/a/" + area
			if n := f.calls(path); n != 1 {
				t.Fatalf("permission denial fetched %d times", n)
			}
			if n := f.calls("GET /repos/o/r/commits/b/" + area); n != 0 {
				t.Fatalf("another job probed the same permission %d times", n)
			}
			poll("two", "r", "a")
			if n := f.calls(path); n != 2 {
				t.Fatalf("new credential did not probe: %d", n)
			}
			poll("one", "other", "a")
			*now = now.Add(checkPermissionFresh + time.Second)
			poll("one", "r", "a")
			if n := f.calls(path); n != 3 {
				t.Fatalf("expired permission did not probe: %d", n)
			}
		}
		t.Run(denied, func(t *testing.T) {
			exercise(t, denied)
			// A fresh transport must see its own probes even when the test name repeats.
			if denied == "both" {
				exercise(t, denied)
			}
		})
	}
}

func TestCheckRateLimitWaitsForResetWithoutCachingPermission(t *testing.T) {
	for _, mode := range []string{"headers", "body", "429", "secondary"} {
		t.Run(mode, func(t *testing.T) {
			now := holdReadCacheClock(t)
			reset := now.Add(time.Hour)
			limited := true
			f, base := newCheckForge(t, func(w http.ResponseWriter, r *http.Request) {
				if strings.HasSuffix(r.URL.Path, "/check-runs") && limited {
					code := 403
					message := "Resource not accessible by integration"
					switch mode {
					case "headers":
						w.Header().Set("X-RateLimit-Remaining", "0")
						w.Header().Set("X-RateLimit-Reset", strconv.FormatInt(reset.Unix(), 10))
					case "body":
						message = "API rate limit exceeded"
						w.Header().Set("X-RateLimit-Reset", strconv.FormatInt(reset.Unix(), 10))
					case "429":
						code = 429
						w.Header().Set("Retry-After", "3600")
					case "secondary":
						message = "You have exceeded a secondary rate limit"
					}
					w.WriteHeader(code)
					fmt.Fprintf(w, `{"message":%q}`, message)
					return
				}
				if strings.HasSuffix(r.URL.Path, "/status") {
					fmt.Fprint(w, `{"statuses":[]}`)
				} else {
					fmt.Fprint(w, `{"total_count":1,"check_runs":[{"name":"ci","status":"completed","conclusion":"success"}]}`)
				}
			})
			c := base
			for range 5 {
				if _, _, err := c.CheckRuns(context.Background(), "o", "r", "a"); err == nil {
					t.Fatal("rate limit lost")
				}
			}
			if n := f.calls("GET /repos/o/r/commits/a/check-runs"); n != 1 {
				t.Fatalf("rate limit polled %d times before reset", n)
			}
			if _, _, err := c.CheckRuns(context.Background(), "o", "other", "b"); err == nil {
				t.Fatal("another repository ignored the token-wide rate pause")
			}
			if f.calls("GET /repos/o/other/commits/b/status") != 0 {
				t.Fatal("another repository spent a call before reset")
			}
			if mode == "secondary" {
				reset = now.Add(time.Minute)
			}
			*now = reset.Add(-time.Second)
			if _, _, err := c.CheckRuns(context.Background(), "o", "r", "a"); err == nil {
				t.Fatal("resumed before reset")
			}
			if n := f.calls("GET /repos/o/r/commits/a/check-runs"); n != 1 {
				t.Fatalf("polled just before reset: %d", n)
			}
			limited = false
			*now = reset.Add(time.Second)
			state, runs, err := c.CheckRuns(context.Background(), "o", "r", "a")
			if err != nil || state != ChecksPassed || len(runs) != 1 {
				t.Fatalf("permission poisoned by rate limit: %s %+v %v", state, runs, err)
			}
		})
	}
}

func TestReadableCheckPollingRevalidatesETags(t *testing.T) {
	f, base := newCheckForge(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("If-None-Match") == `"v1"` {
			w.WriteHeader(304)
			return
		}
		w.Header().Set("ETag", `"v1"`)
		if strings.HasSuffix(r.URL.Path, "/status") {
			fmt.Fprint(w, `{"statuses":[]}`)
		} else {
			fmt.Fprint(w, `{"total_count":1,"check_runs":[{"name":"ci","status":"completed","conclusion":"success"}]}`)
		}
	})
	c := base
	for range 4 {
		state, runs, err := c.CheckRuns(context.Background(), "o", "r", "a")
		if err != nil || state != ChecksPassed || len(runs) != 1 {
			t.Fatalf("readable checks changed: %s %+v %v", state, runs, err)
		}
	}
	if n := f.countedCalls(); n != 2 {
		t.Fatalf("unchanged polling spent %d full reads", n)
	}
}

// A handler-backed fake exercises real requests, headers and JSON without a
// listening socket, so the regression also runs in a network-disabled sandbox.
type checkRoundTripper func(*http.Request) (*http.Response, error)

func (f checkRoundTripper) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func newCheckForge(t *testing.T, answer func(http.ResponseWriter, *http.Request)) (*countingForge, *client) {
	t.Helper()
	f := &countingForge{asked: map[string]int{}}
	transport := checkRoundTripper(func(r *http.Request) (*http.Response, error) {
		f.mu.Lock()
		defer f.mu.Unlock()
		f.asked[r.Method+" "+r.URL.Path]++
		w := httptest.NewRecorder()
		answer(w, r)
		if w.Code != 304 {
			f.counted++
		}
		return w.Result(), nil
	})
	baseURL := fmt.Sprintf("http://checks-%d.test", checkHostID.Add(1))
	c := NewClient("token-" + t.Name()).WithBaseURL(baseURL).WithHTTPClient(&http.Client{Transport: transport}).WithSleep(func(context.Context, time.Duration) error { return nil })
	return f, c
}

func TestCheckPollingPausesWhenSuccessfulReadSpendsLimit(t *testing.T) {
	now := holdReadCacheClock(t)
	reset := now.Add(time.Hour)
	f, c := newCheckForge(t, func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/status") {
			if now.Before(reset) {
				w.Header().Set("X-RateLimit-Remaining", "0")
				w.Header().Set("X-RateLimit-Reset", strconv.FormatInt(reset.Unix(), 10))
			}
			fmt.Fprint(w, `{"statuses":[]}`)
		} else {
			fmt.Fprint(w, `{"total_count":1,"check_runs":[{"name":"ci","status":"completed","conclusion":"success"}]}`)
		}
	})
	for range 3 {
		_, _, _ = c.CheckRuns(context.Background(), "o", "r", "a")
	}
	if f.calls("GET /repos/o/r/commits/a/status") != 1 || f.calls("GET /repos/o/r/commits/a/check-runs") != 0 {
		t.Fatalf("spent successful response did not pause polling: %+v", f.asked)
	}
	*now = reset.Add(time.Second)
	state, _, err := c.CheckRuns(context.Background(), "o", "r", "a")
	if err != nil || state != ChecksPassed {
		t.Fatalf("did not resume at reset: %s %v", state, err)
	}
}

func TestCheckRateLimitDeadlines(t *testing.T) {
	now := time.Unix(1800000000, 0).UTC()
	for _, tc := range []struct {
		name, remaining, retry string
		want                   time.Duration
	}{
		{"primary", "0", "60", time.Hour},
		{"secondary", "42", "60", time.Minute},
		{"date", "42", now.Add(2 * time.Minute).Format(http.TimeFormat), 2 * time.Minute},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := http.Header{}
			h.Set("X-RateLimit-Remaining", tc.remaining)
			h.Set("X-RateLimit-Reset", strconv.FormatInt(now.Add(time.Hour).Unix(), 10))
			h.Set("Retry-After", tc.retry)
			if got := retryAfter(h, now); got != tc.want {
				t.Fatalf("pause %s, want %s", got, tc.want)
			}
		})
	}
}

func TestConcurrentJobsShareOneCheckPermissionProbe(t *testing.T) {
	f, c := newCheckForge(t, func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/status") {
			fmt.Fprint(w, `{"statuses":[]}`)
			return
		}
		w.WriteHeader(403)
		fmt.Fprint(w, `{"message":"Resource not accessible by integration"}`)
	})
	var wg sync.WaitGroup
	for n := range 32 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			other := NewClient(c.token).WithBaseURL(c.baseURL).WithHTTPClient(c.httpClient)
			if _, _, err := other.CheckRuns(context.Background(), "o", "r", strconv.Itoa(n)); err == nil {
				t.Error("permission warning lost")
			}
		}()
	}
	wg.Wait()
	calls := 0
	for path, n := range f.asked {
		if strings.HasSuffix(path, "/check-runs") {
			calls += n
		}
	}
	if calls != 1 {
		t.Fatalf("concurrent jobs probed check permission %d times", calls)
	}
}

// An organization's SAML enforcement is not a missing permission: it is not
// shared, so a token authorized afterwards is read again on the next poll.
func TestCheckSAMLRefusalIsNotSharedAsAPermission(t *testing.T) {
	holdReadCacheClock(t)
	f, base := newCheckForge(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(403)
		fmt.Fprint(w, `{"message":"Resource protected by organization SAML enforcement. You must grant your Personal Access token access to this organization."}`)
	})
	for range 3 {
		_, _, _ = NewClient("saml").WithBaseURL(base.baseURL).WithHTTPClient(base.httpClient).CheckRuns(context.Background(), "o", "r", "a")
	}
	if n := f.calls("GET /repos/o/r/commits/a/status"); n != 3 {
		t.Fatalf("a SAML refusal was remembered as a permission: %d reads (%v)", n, f.asked)
	}
}

// Outside check polling a rate limit that names no reset keeps RetryAfter at
// zero, so ordinary reads keep their own short retries.
func TestRateLimitWithoutResetOutsideCheckPollingNamesNoPause(t *testing.T) {
	holdReadCacheClock(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(403)
		fmt.Fprint(w, `{"message":"API rate limit exceeded"}`)
	}))
	t.Cleanup(srv.Close)
	c := idleClient(t, srv)
	_, _, err := c.requestTagged(context.Background(), http.MethodGet, srv.URL+"/repos/o/r/pulls/1", nil, nil, 10*time.Second, "")
	var ae *APIError
	if !errors.As(err, &ae) || !ae.IsRateLimited() || ae.RetryAfter != 0 {
		t.Fatalf("ordinary read: %v (RetryAfter %v)", err, ae)
	}
	_, _, err = c.requestTagged(context.WithValue(context.Background(), checkPolling{}, true), http.MethodGet, srv.URL+"/repos/o/r/commits/a/check-runs", nil, nil, 10*time.Second, "")
	if !errors.As(err, &ae) || ae.RetryAfter != time.Minute {
		t.Fatalf("check polling: %v", err)
	}
}
