//go:build e2e

package run

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/config"
	"github.com/Agent-Field/codeaf/internal/home"
	"github.com/Agent-Field/codeaf/internal/plandb"
	"github.com/Agent-Field/codeaf/internal/session"
)

// TestMain re-roots the home and clears model credentials before tests run.
var livePartRetryKey = func() string {
	if os.Getenv("CODEAF_LIVE_FACTORY") != "1" {
		return ""
	}
	profile := strings.TrimSpace(config.ProfileDir())
	if profile == "" {
		profile = home.InheritedDir()
	}
	return strings.TrimSpace(config.APIKeyAt(profile))
}()

type livePartRetryEngine struct {
	engine
	model string
}

func (e livePartRetryEngine) Start(ctx context.Context, spec session.RunSpec) session.RunSummary {
	if spec.SinglePart {
		return e.engine.Start(ctx, spec)
	}
	_, err := spec.Store.AddMany([]plandb.TaskSpec{
		{ID: "target", Title: "Write a greeting", Description: "Run printf hello with bash, then record the result using plandb done.", Model: e.model},
		{ID: "sibling", Title: "Retained answer", Description: "Already completed"},
	})
	if err != nil {
		return session.RunSummary{Result: err.Error()}
	}
	for _, id := range []string{"target", "sibling"} {
		if _, err := spec.Store.Claim(id, "fixture"); err != nil {
			return session.RunSummary{Result: err.Error()}
		}
		if _, err := spec.Store.Done(id, "fixture", id+" prior result", nil, nil); err != nil {
			return session.RunSummary{Result: err.Error()}
		}
	}
	if err := spec.Store.CompleteRoot("Prior result"); err != nil {
		return session.RunSummary{Result: err.Error()}
	}
	return session.RunSummary{Outcome: "done", Result: "Prior result", Nodes: 3}
}

func TestLivePartRetryPinsEveryCall(t *testing.T) {
	if os.Getenv("CODEAF_LIVE_FACTORY") != "1" {
		t.Skip("opt in to a bounded OpenRouter check")
	}
	if livePartRetryKey == "" {
		t.Fatal("no configured OpenRouter credential")
	}
	const model = "deepseek/deepseek-v4.1-flash"
	upstream, err := url.Parse(config.DefaultBaseURL)
	if err != nil {
		t.Fatal(err)
	}
	proxy := httputil.NewSingleHostReverseProxy(upstream)
	director := proxy.Director
	proxy.Director = func(r *http.Request) {
		director(r)
		r.Host = upstream.Host
	}
	var calls, wrong atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/chat/completions") {
			raw, err := io.ReadAll(io.LimitReader(r.Body, 4<<20))
			if err != nil {
				http.Error(w, "cannot read request", http.StatusBadRequest)
				return
			}
			var req struct {
				Model  string          `json:"model"`
				Models json.RawMessage `json:"models"`
			}
			if json.Unmarshal(raw, &req) != nil || req.Model != model || req.Models != nil {
				wrong.Add(1)
				http.Error(w, "unexpected model route", http.StatusBadRequest)
				return
			}
			if calls.Add(1) > 20 {
				http.Error(w, "live call limit reached", http.StatusTooManyRequests)
				return
			}
			r.Body = io.NopCloser(bytes.NewReader(raw))
		}
		proxy.ServeHTTP(w, r)
	}))
	t.Cleanup(server.Close)
	t.Setenv(home.EnvVar, t.TempDir())
	t.Setenv("CODEAF_TASK_BELT", "bash")
	t.Setenv("CODEAF_PROFILE_DIR", t.TempDir())
	repo := t.TempDir()
	for _, args := range [][]string{
		{"init", "-b", "main"},
		{"config", "user.email", "test@example.invalid"},
		{"config", "user.name", "Test"},
		{"commit", "--allow-empty", "-m", "Initial"},
	} {
		cmd := exec.CommandContext(t.Context(), "git", args...)
		cmd.Dir = repo
		if err := cmd.Run(); err != nil {
			t.Fatalf("prepare fixture repository: %v", err)
		}
	}
	dir := t.TempDir()
	session.RegisterRunEngine(livePartRetryEngine{model: model})
	t.Cleanup(func() { session.RegisterRunEngine(engine{}) })
	a, err := session.New(session.Config{
		Model: model, OneModel: true, APIKey: livePartRetryKey, BaseURL: server.URL,
		Workspace: repo, Place: session.Place{Dir: dir}, SessionFile: filepath.Join(dir, "transcript.jsonl"),
		ProfileDir: config.ProfileDir(),
		// Conservative prices keep the local guard active and are above the
		// live model's rates. The provider still reports the actual cost.
		ModelPrice: func(id string) (float64, float64, bool) { return .0000001, .000001, id == model },
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = a.Close() })
	id, _, _, err := a.StartTask(t.Context(), "Seed a retained run with two parts", false)
	if err != nil {
		t.Fatal(err)
	}
	p := session.TaskPartRetry{PartID: "t-target", CapUSD: .15, Estimate: true}
	root := strconv.FormatUint(id, 10)
	var est session.TaskRoutingResult
	for deadline := time.Now().Add(30 * time.Second); time.Now().Before(deadline); time.Sleep(100 * time.Millisecond) {
		est, err = a.TaskRoutingAct(t.Context(), root, session.TaskRoutingAction{PartRetry: &p})
		if err == nil {
			break
		}
	}
	if err != nil || est.Part == nil {
		t.Fatalf("part estimate: %v", err)
	}
	p.Estimate, p.Revision, p.QuoteID = false, est.Part.Revision, est.Part.QuoteID
	result, err := a.TaskRoutingAct(t.Context(), root, session.TaskRoutingAction{PartRetry: &p})
	if err != nil || result.Part == nil || result.Part.Attempt == 0 {
		t.Fatalf("part retry: %v", err)
	}
	if len(result.Part.Siblings) != 1 || result.Part.Siblings[0].Result != "sibling prior result" {
		t.Fatal("missing retained sibling result")
	}
	attempt := strconv.FormatUint(result.Part.Attempt, 10)
	for deadline := time.Now().Add(time.Minute); time.Now().Before(deadline); time.Sleep(100 * time.Millisecond) {
		row, found, err := a.AppTask(attempt)
		if err == nil && found && (row.State == "done" || row.State == "failed") {
			if row.State != "done" || calls.Load() == 0 || wrong.Load() != 0 || row.Spent <= 0 || row.Spent > p.CapUSD {
				t.Fatalf("part ended %q, calls=%d rejected routes=%d spend=%g", row.State, calls.Load(), wrong.Load(), row.Spent)
			}
			t.Logf("%d calls with %s. Retry recorded %.8f USD.", calls.Load(), model, row.Spent)
			return
		}
	}
	t.Fatalf("part attempt did not settle, calls=%d, rejected routes=%d", calls.Load(), wrong.Load())
}
