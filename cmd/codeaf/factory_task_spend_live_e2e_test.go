//go:build e2e

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/config"
	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
	"github.com/Agent-Field/codeaf/internal/factory/serve"
	"github.com/Agent-Field/codeaf/internal/factory/store"
)

func TestLiveTaskSpendAppearsOnTaskRead(t *testing.T) {
	if os.Getenv(liveFactoryOptIn) != "1" {
		t.Skip("opt in to the priced OpenRouter check")
	}
	if liveFactoryKey == "" {
		t.Fatal("no configured OpenRouter credential")
	}
	const model = "deepseek/deepseek-v4.1-flash"
	recorder := newLiveRecorderForModel(t, config.DefaultBaseURL, model)
	t.Setenv("CODEAF_BASE_URL", recorder.server.URL)
	dir := t.TempDir()
	st, err := store.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "operator.json"), []byte(`{"login":"owner","claimed_at":"2026-01-01T12:00:00Z"}`), 0600); err != nil {
		t.Fatal(err)
	}
	seam := factory.Seam{GitHub: func(context.Context) (factory.GitHubLink, error) {
		return factory.GitHubLink{Login: "owner"}, nil
	}}
	h := serve.New(seam, serve.Config{
		Mode: api.FactoryTeam, Name: "Task spend check", Address: "https://factory.test",
		AccessToken: "test-floor-token", TokensPath: filepath.Join(dir, "tokens.json"), Store: st,
		WorkstreamAgent: factoryWorkstreamAgent(st, func() (config.Config, error) {
			return config.Config{Model: model}, nil
		}),
	})
	t.Cleanup(h.Close)
	call := func(method, path string, rev int, body, out any, want int) {
		t.Helper()
		data, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		r := httptest.NewRequest(method, path, bytes.NewReader(data))
		r.Header.Set("Authorization", "Bearer test-floor-token")
		if rev >= 0 {
			r.Header.Set("If-Match", strconv.Itoa(rev))
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("%s %s returned %d, want %d", method, path, w.Code, want)
		}
		if out != nil {
			if err := json.Unmarshal(w.Body.Bytes(), out); err != nil {
				t.Fatal(err)
			}
		}
	}
	call(http.MethodPut, "/v1/org/keys/openrouter", -1, api.OrgKeyPut{Key: liveFactoryKey}, nil, http.StatusOK)
	var ws api.Workstream
	call(http.MethodPost, "/v1/workstreams", -1, api.WorkstreamNew{Name: "Task spend"}, &ws, http.StatusCreated)
	var task api.WorkstreamTask
	path := "/v1/workstreams/" + ws.ID + "/tasks"
	call(http.MethodPost, path, -1, api.TaskCreate{Title: "Add two and three", Request: "Return the sum in your final answer.", DoneBy: factory.TaskDoneBy{Kind: factory.TaskByAfi}}, &task, http.StatusCreated)
	path += "/" + task.ID
	call(http.MethodPatch, path, task.Rev, map[string]string{"state": "running"}, nil, http.StatusOK)
	for deadline := time.Now().Add(time.Minute); time.Now().Before(deadline); time.Sleep(100 * time.Millisecond) {
		var read api.WorkstreamTask
		call(http.MethodGet, path, -1, nil, &read, http.StatusOK)
		if read.SpendUSD != nil && *read.SpendUSD > 0 {
			recorder.mu.Lock()
			defer recorder.mu.Unlock()
			if recorder.calls == 0 || recorder.calls != recorder.requests[model] || recorder.replies[model] == 0 || len(recorder.problems) > 0 {
				t.Fatalf("calls=%d statuses=%v problems=%d", recorder.calls, recorder.statuses, len(recorder.problems))
			}
			t.Logf("%d calls using %s. Task recorded %.8f USD.", recorder.calls, model, *read.SpendUSD)
			return
		}
	}
	recorder.mu.Lock()
	defer recorder.mu.Unlock()
	t.Fatalf("task spend missing after live run. Calls=%d statuses=%v problems=%d", recorder.calls, recorder.statuses, len(recorder.problems))
}
