package serve_test

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
	"github.com/Agent-Field/codeaf/internal/factory/record"
)

func newCreateExtrasJobs(t *testing.T) *v2Jobs {
	t.Helper()
	f := newV2Jobs(t)
	f.seam.NewJob = factory.LocalSeam(f.st, now).NewJob
	reopenJobs(t, f)
	return f
}

func createExtrasJob(t *testing.T, f *v2Jobs, path string, body api.NewJob) factory.Item {
	t.Helper()
	raw, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	w := verbRequest(f.h, http.MethodPost, path, string(raw))
	checkJSON(t, w, http.StatusCreated)
	var made api.JobCreated
	if err := json.Unmarshal(w.Body.Bytes(), &made); err != nil {
		t.Fatal(err)
	}
	it, err := f.st.Get(made.ID)
	if err != nil {
		t.Fatal(err)
	}
	return it
}

// E5/E6: labels persist and budget survives starts.
func TestNewJobExtrasPersistAndBudgetPrecedesStart(t *testing.T) {
	for _, start := range []string{"", "now"} {
		t.Run("start="+start, func(t *testing.T) {
			f := newCreateExtrasJobs(t)
			budget, assignee := 10.0, "sam"
			text := strings.Repeat("d", 20000)
			it := createExtrasJob(t, f, "/v1/jobs", api.NewJob{
				Repo: "acme/api", Title: "Fix", Text: text, Source: factory.AskApp, Start: start, Assignee: &assignee,
				Group: " batch ", Milestone: " release ", Budget: &budget,
			})
			if it.Group != "batch" || it.Milestone != "release" || it.Cap != 10 || it.Body != text || it.Ask.Text != text {
				t.Fatal("created job lost extras or mixed them into the description")
			}
			events, err := f.rec.Since(context.Background(), time.Time{})
			if err != nil {
				t.Fatal(err)
			}
			budgetAt, startedAt := -1, -1
			for i, e := range events {
				if e.Job == it.ID && e.Kind == record.BudgetChanged {
					budgetAt = i
					if e.Detail != "$10.00" || e.Handle != "sam" {
						t.Fatalf("budget activity: %+v", e)
					}
				}
				if e.Job == it.ID && e.Kind == record.AutoStarted {
					startedAt = i
				}
			}
			if budgetAt < 0 || start == "now" && (startedAt < 0 || budgetAt >= startedAt) {
				t.Fatalf("activity order: budget=%d start=%d", budgetAt, startedAt)
			}
			if start == "" {
				if it.State != factory.StateNew {
					t.Fatalf("backlog state %s", it.State)
				}
				f.post(t, it, "run", "", http.StatusOK)
			}
			if got := f.read(t, it); got.Budget != 10 || got.Group != "batch" || got.Milestone != "release" || got.State != api.StateQueued {
				t.Fatalf("read after start: budget=%v group=%q milestone=%q state=%q", got.Budget, got.Group, got.Milestone, got.State)
			}
			for _, path := range []string{fmt.Sprintf("/v1/jobs/%d", it.ID), "/v1/queue"} {
				w := verbRequest(f.h, http.MethodGet, path, "")
				checkJSON(t, w, http.StatusOK)
				if strings.Contains(w.Body.String(), `"context"`) {
					t.Fatalf("create unexpectedly stored context: %s", path)
				}
			}
		})
	}
}

// A create's budget is the person's choice even at the default's $5, so the
// rules read after a clone keep it (run.settledCap); a copy made with Run as
// new keeps that choice with the amount. A create without one chose nothing.
func TestACreateBudgetIsMarkedAsChosen(t *testing.T) {
	f := newCreateExtrasJobs(t)
	five := factory.DefaultJobBudget
	chosen := createExtrasJob(t, f, "/v1/jobs", api.NewJob{Repo: "acme/api", Title: "Fix", Source: factory.AskApp, Budget: &five})
	if chosen.Cap != five || !chosen.CapChosen {
		t.Fatalf("create budget: cap=%v chosen=%v", chosen.Cap, chosen.CapChosen)
	}
	if plain := createExtrasJob(t, f, "/v1/jobs", api.NewJob{Repo: "acme/api", Title: "Fix", Source: factory.AskApp}); plain.CapChosen {
		t.Fatal("a create without a budget is marked as chosen")
	}
	if err := f.st.Update(chosen.ID, func(it *factory.Item) error {
		it.State, it.DoneHow, it.Stream = factory.StateShipped, "answered", &factory.Stream{Ended: now}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	ended, err := f.st.Get(chosen.ID)
	if err != nil {
		t.Fatal(err)
	}
	w := f.post(t, ended, "run-as-new", "", http.StatusCreated)
	var made api.JobCreated
	if err := json.Unmarshal(w.Body.Bytes(), &made); err != nil {
		t.Fatal(err)
	}
	if again, err := f.st.Get(made.ID); err != nil || again.Cap != five || !again.CapChosen {
		t.Fatalf("Run as new: cap=%v chosen=%v err=%v", again.Cap, again.CapChosen, err)
	}
}

// E2/E5: omitted extras stay absent on ordinary job reads.
func TestNewJobWithoutExtrasKeepsReadShape(t *testing.T) {
	f := newCreateExtrasJobs(t)
	it := createExtrasJob(t, f, "/v1/jobs", api.NewJob{Repo: "acme/api", Title: "Fix", Source: factory.AskApp})
	w := verbRequest(f.h, http.MethodGet, fmt.Sprintf("/v1/jobs/%d", it.ID), "")
	checkJSON(t, w, http.StatusOK)
	var got map[string]json.RawMessage
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	for _, field := range []string{"group", "milestone", "context"} {
		if _, ok := got[field]; ok {
			t.Errorf("absent %s appeared in read", field)
		}
	}
}

// E3/E10: one issue is opened with text alone, and replay preserves its job number.
func TestNewIssueJobExtrasAndReplay(t *testing.T) {
	f := newCreateExtrasJobs(t)
	f.cfg.Mode = api.FactorySolo
	f.cfg.GitHubToken = func(context.Context) string { return "issue-fixture-credential" }
	calls := 0
	f.cfg.GitHubHTTPClient = &http.Client{Transport: jobsTransport(func(r *http.Request) (*http.Response, error) {
		calls++
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Fatal(err)
		}
		if r.Method != http.MethodPost || r.URL.Path != "/repos/acme/api/issues" || body["title"] != "Fix" || body["body"] != "description only" || len(body) != 3 {
			t.Fatalf("GitHub request: %s %s %+v", r.Method, r.URL.Path, body)
		}
		return &http.Response{StatusCode: http.StatusCreated, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(`{"number":42,"title":"Fix","html_url":"https://github.com/acme/api/issues/42"}`))}, nil
	})}
	reopenJobs(t, f)
	body := `{"repo":"acme/api","title":"Fix","text":"description only","source":"app","group":"batch","milestone":"release","budget":10}`
	first := keyedRequest(f.h, "/v1/issues", body, "k1")
	second := keyedRequest(f.h, "/v1/issues", body, "k1")
	checkJSON(t, first, http.StatusCreated)
	checkJSON(t, second, http.StatusCreated)
	if first.Body.String() != second.Body.String() || calls != 1 {
		t.Fatalf("issue replay changed the receipt or opened %d issues", calls)
	}
	items, err := f.st.List()
	if err != nil || len(items) != 1 {
		t.Fatalf("jobs=%d err=%v", len(items), err)
	}
	it := items[0]
	if it.Num != 42 || it.Origin != factory.OriginForge || it.Group != "batch" || it.Cap != 10 {
		t.Fatalf("issue job: %+v", it)
	}
	checkJSON(t, verbRequest(f.h, http.MethodPost, "/v1/jobs", body), http.StatusCreated)
	if calls != 1 {
		t.Fatal("plain job opened an issue")
	}
}

// E10: store-backed creates replay for the same caller and key, including after reopening.
func TestNewJobCreateKeyReplay(t *testing.T) {
	f := newCreateExtrasJobs(t)
	body := `{"repo":"acme/api","title":"Fix","source":"app"}`
	first := keyedRequest(f.h, "/v1/jobs", body, "k1")
	checkJSON(t, first, http.StatusCreated)
	reopenJobs(t, f)
	second := keyedRequest(f.h, "/v1/jobs", body, "k1")
	checkJSON(t, second, http.StatusCreated)
	if first.Body.String() != second.Body.String() {
		t.Fatal("replay named a different job")
	}
	third := keyedRequest(f.h, "/v1/jobs", body, "k2")
	checkJSON(t, third, http.StatusCreated)
	items, err := f.st.List()
	if err != nil || len(items) != 2 || first.Body.String() == third.Body.String() {
		t.Fatalf("different key did not make a second job: count=%d err=%v", len(items), err)
	}
}

// E12/E5/E6/E15: invalid extras and the removed context field have no effects on either create route.
func TestNewJobInvalidExtrasHaveNoEffects(t *testing.T) {
	f := newCreateExtrasJobs(t)
	f.cfg.Mode = api.FactorySolo
	f.cfg.GitHubToken = func(context.Context) string { return "issue-fixture-credential" }
	calls := 0
	f.cfg.GitHubHTTPClient = &http.Client{Transport: jobsTransport(func(r *http.Request) (*http.Response, error) {
		calls++
		return nil, fmt.Errorf("invalid extras reached GitHub")
	})}
	reopenJobs(t, f)
	for _, path := range []string{"/v1/jobs", "/v1/issues"} {
		for field, value := range map[string]any{
			"budget": 0.5, "group": strings.Repeat("g", 201), "milestone": "bad\x00label",
			"context": []factory.JobContext{{Title: "reference", Markdown: strings.Repeat("x", 100001)}},
		} {
			raw, err := json.Marshal(map[string]any{"repo": "acme/api", "title": "Fix", "issue": true, field: value})
			if err != nil {
				t.Fatal(err)
			}
			w := verbRequest(f.h, http.MethodPost, path, string(raw))
			checkJSON(t, w, http.StatusUnprocessableEntity)
			if !strings.Contains(w.Body.String(), field) {
				t.Fatalf("refusal did not name %s: %s", field, w.Body)
			}
		}
	}
	items, err := f.st.List()
	if err != nil || len(items) != 0 || calls != 0 {
		t.Fatalf("invalid extras: jobs=%d GitHub=%d err=%v", len(items), calls, err)
	}
}

func TestClientJobCreateStatusMatchesCallerAndPayload(t *testing.T) {
	f := newCreateExtrasJobs(t)
	newJob := f.seam.NewJob
	started, release := make(chan struct{}), make(chan struct{})
	f.seam.NewJob = func(repo, title, text string) (int, error) {
		close(started)
		<-release
		return newJob(repo, title, text)
	}
	reopenJobs(t, f)
	const id = "fe7b77b6-7904-4fc8-996b-deaeb8a2fda8"
	const status = "/v1/jobs/create-status?client_id=" + id
	checkStatus := func(want string, job int) {
		t.Helper()
		resp := verbRequest(f.h, http.MethodGet, status, "")
		checkJSON(t, resp, http.StatusOK)
		var got struct {
			State    string `json:"state"`
			Job      int    `json:"job"`
			ClientID string `json:"client_id"`
		}
		if err := json.Unmarshal(resp.Body.Bytes(), &got); err != nil || got.State != want || got.Job != job || got.ClientID != id {
			t.Fatalf("status = %s, %v", resp.Body, err)
		}
	}
	create := func(title string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodPost, "/v1/jobs", strings.NewReader(`{"repo":"acme/api","title":"`+title+`","source":"app"}`))
		r.Header.Set("X-Codeaf-Create-Client-ID", id)
		r.RemoteAddr = "127.0.0.1:1234"
		w := httptest.NewRecorder()
		f.h.ServeHTTP(w, r)
		return w
	}
	checkStatus("absent", 0)
	var made *httptest.ResponseRecorder
	func() {
		defer func() {
			if release != nil {
				close(release)
			}
		}()
		done := make(chan *httptest.ResponseRecorder, 1)
		go func() { done <- create("Fix") }()
		select {
		case <-started:
		case early := <-done:
			t.Fatalf("create did not reach the write: %s", early.Body)
		case <-time.After(10 * time.Second):
			t.Fatal("create did not reach the write")
		}
		checkStatus("pending", 0)
		close(release)
		made = <-done
		release = nil
	}()
	f.seam.NewJob = newJob
	checkJSON(t, made, http.StatusCreated)
	var receipt struct {
		ID       int    `json:"id"`
		ClientID string `json:"client_id"`
	}
	if err := json.Unmarshal(made.Body.Bytes(), &receipt); err != nil || receipt.ID < 1 || receipt.ClientID != id {
		t.Fatalf("receipt = %s, %v", made.Body, err)
	}
	reopenJobs(t, f)
	checkStatus("created", receipt.ID)
	second := create("Fix")
	checkJSON(t, second, http.StatusCreated)
	if made.Body.String() != second.Body.String() {
		t.Fatalf("replay = %s, want %s", second.Body, made.Body)
	}
	checkJSON(t, create("Different"), http.StatusConflict)
	original := f.person
	f.person = "another-person"
	checkStatus("absent", 0)
	f.person = original
	items, err := f.st.List()
	if err != nil || len(items) != 1 {
		t.Fatalf("jobs = %d, %v", len(items), err)
	}
}

func TestClientJobCreateRecoversCommittedJobAfterLostResponse(t *testing.T) {
	f := newCreateExtrasJobs(t)
	tracked := factory.LocalSeam(f.st, now).NewJobTracked
	f.seam.NewJobTracked = func(repo, title, text, marker string) (int, error) {
		id, err := tracked(repo, title, text, marker)
		if err != nil {
			return id, err
		}
		return id, fmt.Errorf("fixture stopped after committing the job")
	}
	reopenJobs(t, f)
	const id = "fe7b77b6-7904-4fc8-996b-deaeb8a2fda8"
	create := func() *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodPost, "/v1/jobs", strings.NewReader(`{"repo":"acme/api","title":"Create once","source":"app"}`))
		r.RemoteAddr = "127.0.0.1:1234"
		r.Header.Set(api.JobCreateClientIDHeader, id)
		w := httptest.NewRecorder()
		f.h.ServeHTTP(w, r)
		return w
	}
	checkJSON(t, create(), http.StatusInternalServerError)
	reopenJobs(t, f)
	var status api.JobCreateStatus
	got := verbRequest(f.h, http.MethodGet, "/v1/jobs/create-status?client_id="+id, "")
	checkJSON(t, got, http.StatusOK)
	if err := json.Unmarshal(got.Body.Bytes(), &status); err != nil || status.State != "created" ||
		status.ClientID != id || status.Job < 1 {
		t.Fatalf("create status = %s, %v", got.Body, err)
	}
	var receipt api.JobCreated
	retry := create()
	checkJSON(t, retry, http.StatusCreated)
	if err := json.Unmarshal(retry.Body.Bytes(), &receipt); err != nil || receipt.ClientID != id || receipt.ID != status.Job {
		t.Fatalf("receipt = %s, %v", retry.Body, err)
	}
	items, err := f.st.List()
	if err != nil || len(items) != 1 {
		t.Fatalf("jobs = %d, %v", len(items), err)
	}
}
