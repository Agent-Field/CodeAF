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
	"github.com/Agent-Field/codeaf/internal/session"
)

// LIVE: the organization's Afi on the real model makes a task, the saved step
// says what it did and how to undo it, and the turn's undo takes the task back;
// a plain-words watch Afi sets up waits for its maker to switch it on; and a
// reminder fires on the server with no model.
func TestLiveOrgAfiCreatesUndoesWatchesAsksAndRemindsFire(t *testing.T) {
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
		Mode: api.FactoryTeam, Name: "Smoke", Address: "https://factory.test",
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
	call(http.MethodGet, project, -1, nil, &ws, http.StatusOK)
	rules := ws.Rules
	rules.StartWithoutAskingUSD = 1
	call(http.MethodPatch, project, ws.Rev, api.WorkstreamPatch{Rules: &rules}, nil, http.StatusOK)

	// The reminder is set first so its minute runs while Afi works.
	call(http.MethodPost, project+"/orders", -1, api.WorkstreamOrderNew{Kind: factory.OrderKindReminder, When: "in 1m", Says: "Send the venue the head count."}, nil, http.StatusCreated)

	// talk sends one message and waits for the turn to settle, answering the
	// saved lines that turn added.
	seen := 0
	talk := func(text string) []api.AgentEntry {
		t.Helper()
		call(http.MethodPost, project+"/agent/messages", -1, api.AgentMessageNew{Text: text}, nil, http.StatusAccepted)
		var agent api.WorkstreamAgent
		for deadline := time.Now().Add(liveFactoryWall); time.Now().Before(deadline); time.Sleep(time.Second) {
			call(http.MethodGet, project+"/agent?since="+strconv.Itoa(seen), -1, nil, &agent, http.StatusOK)
			// Settled is idle with the turn's last word after the person's line.
			if n := len(agent.Entries); agent.State == "idle" && n > 0 {
				if last := agent.Entries[n-1].Kind; last == api.AgentEntryAgent || last == api.AgentEntryNote || last == api.AgentEntryCards {
					seen = agent.Seq
					for _, e := range agent.Entries {
						t.Logf("  %s %s %q", e.Kind, e.Tool, e.Text)
					}
					return agent.Entries
				}
			}
		}
		t.Fatalf("Afi's turn did not settle: %+v", agent.AgentState)
		return nil
	}

	// 1. A task, its settled meaning, and the turn's undo.
	entries := talk("Create one task titled \"Book the venue\" in this workstream now. Do nothing else.")
	var made *api.AgentEntry
	for i := range entries {
		if e := entries[i]; e.Kind == api.AgentEntryStep && e.Effect != nil && e.Effect.Kind == session.EffectCreate {
			made = &entries[i]
			break
		}
	}
	if made == nil {
		t.Fatalf("no saved step made something: %+v", entries)
	}
	if made.Effect.Undo == "" || made.Effect.Words == "" || made.Intent == "" || made.Turn == "" {
		t.Fatalf("the saved creating step lacks its meaning: %+v", *made)
	}
	t.Logf("step: tool=%s intent=%q effect=%q undo=%s", made.Tool, made.Intent, made.Effect.Words, made.Effect.Undo)
	var tasks api.WorkstreamTasks
	call(http.MethodGet, project+"/tasks", -1, nil, &tasks, http.StatusOK)
	if len(tasks.Tasks) != 1 {
		t.Fatalf("tasks after Afi's create = %+v", tasks.Tasks)
	}
	rev := made.Effect.UndoRev
	var undone api.TurnUndoResult
	call(http.MethodPost, project+"/agent/turns/"+made.Turn+"/undo", -1, api.TurnUndo{Objects: []api.TurnUndoObject{{ID: made.Effect.Undo, Rev: &rev}}}, &undone, http.StatusOK)
	if len(undone.Outcomes) != 1 || undone.Outcomes[0].Status != http.StatusOK {
		t.Fatalf("undo = %+v", undone)
	}
	call(http.MethodGet, project+"/tasks", -1, nil, &tasks, http.StatusOK)
	if len(tasks.Tasks) != 0 {
		t.Fatalf("tasks after the undo = %+v", tasks.Tasks)
	}

	// 2. A plain-words watch Afi sets up asks first: it is drafted off.
	talk("Set up a watch that checks every hour whether a file in this workstream says the venue confirmed the date, and then tells me \"The venue confirmed the date.\" once. Each check may spend up to $0.20. Just set it up.")
	var orders api.WorkstreamOrders
	call(http.MethodGet, project+"/orders", -1, nil, &orders, http.StatusOK)
	var watch *api.WorkstreamOrder
	for i := range orders.Orders {
		if orders.Orders[i].Kind == factory.OrderKindWatch {
			watch = &orders.Orders[i]
		}
	}
	if watch == nil {
		t.Fatalf("Afi set up no watch: %+v", orders.Orders)
	}
	if watch.On {
		t.Fatalf("Afi's watch started without asking: %+v", *watch)
	}
	t.Logf("watch: on=%t look=%+v condition=%q", watch.On, watch.Look, watch.Condition)
	// A condition about what a file says is judged, not read off one call:
	// the plain-words look, which Afi decides at check time.
	if watch.Look == nil || !watch.Look.Afi || watch.Look.Tool != "" {
		t.Fatalf("a plain-words watch did not look in plain words: %+v", watch.Look)
	}

	// 3. The reminder fires with no model.
	var said api.OrdersSaid
	for deadline := time.Now().Add(3 * time.Minute); time.Now().Before(deadline); time.Sleep(2 * time.Second) {
		call(http.MethodGet, "/v1/orders/said", -1, nil, &said, http.StatusOK)
		if len(said.Lines) > 0 {
			break
		}
	}
	if len(said.Lines) != 1 || said.Lines[0].Kind != "reminder" || said.Lines[0].Text != "Send the venue the head count." {
		t.Fatalf("lines = %+v", said.Lines)
	}

	recorder.mu.Lock()
	defer recorder.mu.Unlock()
	if recorder.calls == 0 || recorder.requests[model] != recorder.calls || len(recorder.problems) > 0 {
		t.Fatalf("live calls=%d by model=%v problems=%v", recorder.calls, recorder.requests, recorder.problems)
	}
	t.Logf("%d priced calls, all on %s, %.6f USD", recorder.calls, model, recorder.cost)
}
