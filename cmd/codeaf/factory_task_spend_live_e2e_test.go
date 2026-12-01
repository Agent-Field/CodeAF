//go:build e2e

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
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
	liveTaskSpend(t, liveFactoryModel, "", false, false)
}

func TestLiveTaskRetryUsesApprovedModel(t *testing.T) {
	liveTaskSpend(t, liveFactoryModel, "retry", false, false)
}

func TestLiveTaskRetryOnFilesUsesApprovedModel(t *testing.T) {
	liveTaskSpend(t, liveFactoryModel, "files", false, false)
}

func TestLiveRestrictedCrewSpendUsesExactModel(t *testing.T) {
	liveTaskSpend(t, "deepseek/deepseek-v4.1-flash-1017", "", true, false)
}

func TestLiveWorkstreamFailureSettlesTaskDetailAndList(t *testing.T) {
	liveTaskSpend(t, liveFactoryModel, "", false, true)
}

func liveTaskSpend(t *testing.T, model string, retry string, restrictedCrew, failedRun bool) {
	t.Helper()
	if os.Getenv(liveFactoryOptIn) != "1" {
		t.Skip("opt in to the priced OpenRouter check")
	}
	if liveFactoryKey == "" {
		t.Fatal("no configured OpenRouter credential")
	}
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
	runner := factoryWorkstreamAgent(st, func() (config.Config, error) {
		return config.Config{Model: model}, nil
	})
	if failedRun {
		liveRunner := runner
		runner = func(ctx context.Context, turn serve.AgentTurn) (serve.AgentTurnEnd, error) {
			// Dispatch to the real model, then simulate a terminal failure.
			// The fixture removes the tool so the model cannot settle the task.
			turn.Door = nil
			end, err := liveRunner(ctx, turn)
			if err == nil {
				err = errors.New("fixture: task runner failed after dispatch")
			}
			end.Transient = false
			return end, err
		}
	}
	h := serve.New(seam, serve.Config{
		Mode: api.FactoryTeam, Name: "Task spend check", Address: "https://factory.test",
		AccessToken: "test-floor-token", TokensPath: filepath.Join(dir, "tokens.json"), Store: st,
		TaskCommentEstimate: factoryTaskCommentEstimate(dir),
		WorkstreamAgent:     runner,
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
			var refusal struct{ Error string }
			_ = json.Unmarshal(w.Body.Bytes(), &refusal)
			t.Fatalf("%s %s returned %d, want %d (%s)", method, path, w.Code, want, refusal.Error)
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
	project := "/v1/workstreams/" + ws.ID
	doer := factory.TaskDoneBy{Kind: factory.TaskByAfi}
	var crewID string
	if restrictedCrew {
		crewID = liveRestrictedCrew(t, st, ws, call)
		doer = factory.TaskDoneBy{Kind: factory.TaskByCrew, CrewID: crewID}
	}
	var task api.WorkstreamTask
	path := project + "/tasks"
	call(http.MethodPost, path, -1, api.TaskCreate{Title: "Add two and three", Request: "Return the sum in your final answer.", DoneBy: doer}, &task, http.StatusCreated)
	path += "/" + task.ID
	if retry != "" {
		var failed api.WorkstreamTask
		call(http.MethodPatch, path, task.Rev, map[string]string{"state": "failed", "state_reason": "Earlier attempt failed"}, &failed, http.StatusOK)
		input := api.TaskRetry{Model: model, CapUSD: 0.05, Scope: "project"}
		if retry == "files" {
			input.FileRequirements = []string{"Retry notes"}
		}
		var quote api.TaskRetryEstimate
		call(http.MethodPost, path+"/retry/estimate", failed.Rev, input, &quote, http.StatusOK)
		input.QuoteID = quote.QuoteID
		if retry == "files" {
			var armed api.TaskRetryTriggerState
			call(http.MethodPost, path+"/retry_on_files", failed.Rev, api.TaskRetryOnFiles{Action: "arm", TaskRetry: input}, &armed, http.StatusOK)
			if armed.State != "armed" {
				t.Fatalf("retry trigger = %q", armed.State)
			}
			call(http.MethodPost, "/v1/workstreams/"+ws.ID+"/files", -1,
				api.FileNew{Kind: "document", Name: "Retry notes", BodyMD: "The two inputs are 2 and 3."}, nil, http.StatusCreated)
		} else {
			var result api.TaskRetryResult
			call(http.MethodPost, path+"/retry", failed.Rev, input, &result, http.StatusOK)
			if result.Attempt.PriorReason != failed.StateReason || result.Attempt.Model != model {
				t.Fatal("retry receipt lost the earlier failure or the approved model")
			}
		}
	} else {
		call(http.MethodPatch, path, task.Rev, map[string]string{"state": "running"}, nil, http.StatusOK)
	}
	for deadline := time.Now().Add(time.Minute); time.Now().Before(deadline); time.Sleep(100 * time.Millisecond) {
		var read api.WorkstreamTask
		call(http.MethodGet, path, -1, nil, &read, http.StatusOK)
		if read.SpendUSD != nil && *read.SpendUSD > 0 {
			if failedRun {
				if read.State == factory.TaskRunning {
					continue
				}
				var listed api.WorkstreamTasks
				call(http.MethodGet, project+"/tasks", -1, nil, &listed, http.StatusOK)
				i := slices.IndexFunc(listed.Tasks, func(task api.WorkstreamTask) bool { return task.ID == read.ID })
				if read.State != factory.TaskFailed || i < 0 || listed.Tasks[i].State != read.State || listed.Tasks[i].Rev != read.Rev {
					t.Fatalf("detail state=%s revision=%d, list=%+v", read.State, read.Rev, listed.Tasks)
				}
			}
			if retry == "files" && (read.RetryTrigger == nil || read.RetryTrigger.State != "fired" || len(read.RetryAttempts) != 1) {
				t.Fatal("the trigger did not record exactly one execution")
			}
			if restrictedCrew {
				var limit api.ScopeLimit
				call(http.MethodGet, "/v1/agents/"+crewID+"/limits", -1, nil, &limit, http.StatusOK)
				spent, err := st.CrewMonthSpend(crewID, time.Now())
				if err != nil || spent <= 0 || limit.AtLimit {
					t.Fatalf("crew spend was not booked under its cap: %v (%v)", spent, err)
				}
			}
			recorder.mu.Lock()
			defer recorder.mu.Unlock()
			if restrictedCrew && recorder.statuses[http.StatusOK] < 2 {
				t.Fatalf("expected successful helper and primary calls. Statuses=%v", recorder.statuses)
			}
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

func liveRestrictedCrew(t *testing.T, st *store.Store, ws api.Workstream, call func(string, string, int, any, any, int)) string {
	t.Helper()
	var agent api.OrgAgent
	call(http.MethodPost, "/v1/agents", -1, api.OrgAgentNew{Name: "Metering crew", Instructions: "Give a short answer."}, &agent, http.StatusCreated)
	if _, err := st.EditOrgAgents(func(all factory.OrgAgents) error {
		crew := all[agent.ID]
		crew.Helper = "Confirm the arithmetic concisely."
		all[agent.ID] = crew
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	project := "/v1/workstreams/" + ws.ID
	call(http.MethodPut, project+"/agents/"+agent.ID, -1, nil, nil, http.StatusOK)
	call(http.MethodGet, project, -1, nil, &ws, http.StatusOK)
	scope := factory.AgentReadScope{FileIDs: []string{}, RepositoryIDs: []string{}, CollectionIDs: []string{}}
	call(http.MethodPut, project+"/agent-read-scope", ws.Rev, map[string]any{"scope": scope}, nil, http.StatusOK)
	var cap api.ScopeLimit
	capPath := "/v1/agents/" + agent.ID + "/limits"
	call(http.MethodGet, capPath, -1, nil, &cap, http.StatusOK)
	usd := 0.05
	call(http.MethodPut, capPath, cap.Rev, api.ScopeLimitPut{Month: cap.Month, LimitUSD: &usd}, nil, http.StatusOK)
	return agent.ID
}
