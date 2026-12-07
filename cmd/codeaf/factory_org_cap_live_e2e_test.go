//go:build e2e

package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/config"
	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
	"github.com/Agent-Field/codeaf/internal/factory/serve"
	"github.com/Agent-Field/codeaf/internal/factory/store"
)

func TestLiveOrgMonthlyCapStopsNewModelRequests(t *testing.T) {
	if os.Getenv(liveFactoryOptIn) != "1" {
		t.Skip("opt in to the priced OpenRouter check")
	}
	if liveFactoryKey == "" {
		t.Fatal("no configured OpenRouter credential")
	}
	const model = "deepseek/deepseek-v4.1-flash-1017"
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
	h := serve.New(factory.Seam{}, serve.Config{
		Mode: api.FactoryTeam, Name: "Cap check", Address: "https://factory.test",
		AccessToken: "test-floor-token", TokensPath: filepath.Join(dir, "tokens.json"), Store: st,
		WorkstreamAgent: factoryWorkstreamAgent(st, func() (config.Config, error) {
			return config.Config{Model: model}, nil
		}),
	})
	t.Cleanup(h.Close)
	call := func(method, path string, body any, status int, out any) {
		t.Helper()
		data, _ := json.Marshal(body)
		r := httptest.NewRequest(method, path, bytes.NewReader(data))
		r.Header.Set("Authorization", "Bearer test-floor-token")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != status {
			t.Fatalf("%s %s returned %d, want %d", method, path, w.Code, status)
		}
		if out != nil {
			if err := json.Unmarshal(w.Body.Bytes(), out); err != nil {
				t.Fatal(err)
			}
		}
	}
	call(http.MethodPut, "/v1/org/keys/openrouter", api.OrgKeyPut{Key: liveFactoryKey}, http.StatusOK, nil)
	const capPath = "/v1/org/monthly-cap"
	const messages = "/v1/org/setup/messages"
	limit := 1.0
	call(http.MethodPut, capPath, api.OrgMonthlyCapPut{LimitUSD: &limit}, http.StatusOK, nil)
	msg := api.AgentMessageNew{Text: "Reply with only the word ready. Do not use tools or propose setup changes."}
	call(http.MethodPost, messages, msg, http.StatusAccepted, nil)
	var answered bool
	for deadline := time.Now().Add(time.Minute); time.Now().Before(deadline); time.Sleep(100 * time.Millisecond) {
		var view api.OrgSetupView
		call(http.MethodGet, "/v1/org/setup", nil, http.StatusOK, &view)
		if view.Agent.State != api.AgentIdle {
			continue
		}
		for _, entry := range view.Agent.Entries {
			answered = answered || entry.Kind == api.AgentEntryAgent && strings.Contains(strings.ToLower(entry.Text), "ready")
		}
		break
	}
	if !answered {
		t.Fatal("the organization did not receive the live answer")
	}
	if spent, err := st.WorkstreamMonthSpend(time.Now()); err != nil || spent <= 0 {
		t.Fatalf("the live charge did not reach the organization's ledger: %v, %v", spent, err)
	}
	limit = 0
	var cap api.OrgMonthlyCap
	call(http.MethodPut, capPath, api.OrgMonthlyCapPut{LimitUSD: &limit}, http.StatusOK, &cap)
	if !cap.AtLimit {
		t.Fatalf("zero cap remained open: %+v", cap)
	}
	recorder.mu.Lock()
	before := recorder.calls
	recorder.mu.Unlock()
	call(http.MethodPost, messages, msg, http.StatusConflict, nil)
	recorder.mu.Lock()
	defer recorder.mu.Unlock()
	if before == 0 || recorder.calls != before || recorder.requests[model] != before ||
		recorder.replies[model] == 0 || recorder.cost <= 0 || len(recorder.problems) > 0 {
		t.Fatalf("live calls=%d before=%d priced_usd=%g statuses=%v problems=%v", recorder.calls, before, recorder.cost, recorder.statuses, recorder.problems)
	}
	t.Logf("%d priced calls using %s, %.6f USD, zero after the cap", before, model, recorder.cost)
}
