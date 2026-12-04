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
	"strings"
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/config"
	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
	"github.com/Agent-Field/codeaf/internal/factory/serve"
	"github.com/Agent-Field/codeaf/internal/factory/store"
)

// LIVE: an organization's reminder fires on its server with no model and no
// task, and a plain-words watch checks as one capped turn of the workstream's
// agent on the real model, finds the line in the workstream's files and says
// its line to its maker, never as a task.
func TestLiveOrganizationReminderAndPlainWatchSayTheirLines(t *testing.T) {
	if os.Getenv(liveFactoryOptIn) != "1" {
		t.Skip("opt in to the priced OpenRouter check")
	}
	if liveFactoryKey == "" {
		t.Fatal("no configured OpenRouter credential")
	}
	model := liveFactoryModel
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
		Mode: api.FactoryTeam, Name: "Watch check", Address: "https://factory.test",
		AccessToken: "test-floor-token", TokensPath: filepath.Join(dir, "tokens.json"), Store: st,
		WorkstreamAgent: factoryWorkstreamAgent(st, func() (config.Config, error) { return config.Config{Model: model}, nil }),
	})
	t.Cleanup(h.Close)
	call := func(method, path string, rev int, body, out any, want int) {
		t.Helper()
		data, _ := json.Marshal(body)
		r := httptest.NewRequest(method, path, bytes.NewReader(data))
		r.Header.Set("Authorization", "Bearer test-floor-token")
		if rev >= 0 {
			r.Header.Set("If-Match", strconv.Itoa(rev))
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("%s %s returned %d, want %d: %s", method, path, w.Code, want, w.Body.String())
		}
		if out != nil {
			if err := json.Unmarshal(w.Body.Bytes(), out); err != nil {
				t.Fatal(err)
			}
		}
	}
	call(http.MethodPut, "/v1/org/keys/openrouter", -1, api.OrgKeyPut{Key: liveFactoryKey}, nil, http.StatusOK)
	var ws api.Workstream
	call(http.MethodPost, "/v1/workstreams", -1, api.WorkstreamNew{Name: "Party"}, &ws, http.StatusCreated)
	project := "/v1/workstreams/" + ws.ID
	call(http.MethodPost, project+"/files", -1, api.FileNew{Kind: "document", Name: "Venue notes", BodyMD: "Update from the venue: they confirmed our date, 12 December, by email this morning."}, nil, http.StatusCreated)
	call(http.MethodGet, project, -1, nil, &ws, http.StatusOK)
	rules := ws.Rules
	rules.StartWithoutAskingUSD = 1
	call(http.MethodPatch, project, ws.Rev, api.WorkstreamPatch{Rules: &rules}, nil, http.StatusOK)

	call(http.MethodPost, project+"/orders", -1, api.WorkstreamOrderNew{Kind: factory.OrderKindReminder, When: "in 1m", Says: "Send the venue the head count."}, nil, http.StatusCreated)
	call(http.MethodPost, project+"/orders", -1, api.WorkstreamOrderNew{Kind: factory.OrderKindWatch, When: "every 1m", Says: "The venue confirmed the date.",
		Condition: "a file in this workstream says the venue confirmed the date", Look: &factory.OrderLook{Afi: true}, BudgetPerRunUSD: 0.2, Once: true}, nil, http.StatusCreated)

	var said api.OrdersSaid
	for deadline := time.Now().Add(5 * time.Minute); time.Now().Before(deadline); time.Sleep(2 * time.Second) {
		call(http.MethodGet, "/v1/orders/said", -1, nil, &said, http.StatusOK)
		if len(said.Lines) == 2 {
			break
		}
	}
	if len(said.Lines) != 2 {
		t.Fatalf("lines after five minutes = %+v", said.Lines)
	}
	kinds := map[string]api.OrderSaidLine{}
	for _, l := range said.Lines {
		kinds[l.Kind] = l
	}
	if kinds["reminder"].Text != "Send the venue the head count." || kinds["watch"].Text != "The venue confirmed the date." {
		t.Fatalf("lines = %+v", said.Lines)
	}
	var tasks api.WorkstreamTasks
	call(http.MethodGet, project+"/tasks", -1, nil, &tasks, http.StatusOK)
	if len(tasks.Tasks) != 0 {
		t.Fatalf("a reminder or a watch made tasks: %+v", tasks.Tasks)
	}
	recorder.mu.Lock()
	defer recorder.mu.Unlock()
	if recorder.calls == 0 || recorder.requests[model] != recorder.calls || len(recorder.problems) > 0 {
		t.Fatalf("live calls=%d by model=%v problems=%v", recorder.calls, recorder.requests, recorder.problems)
	}
	t.Logf("watch saw: %s", strings.TrimSpace(kinds["watch"].Detail))
	t.Logf("%d priced calls, all on %s, %.6f USD", recorder.calls, model, recorder.cost)
}
