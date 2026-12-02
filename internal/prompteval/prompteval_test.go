package prompteval

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Agent-Field/codeaf/internal/provider"
)

const evalTestModel = "test/model"

func fakeClient(t *testing.T, answers ...string) *Client {
	t.Helper()
	c := &Client{Label: "fake", Out: t.TempDir(), N: 2, Par: 2, model: evalTestModel, budget: 1, models: map[string]bool{}}
	i := 0
	c.post = func(_ context.Context, body []byte) ([]byte, int, error) {
		var req map[string]any
		if err := json.Unmarshal(body, &req); err != nil || req["model"] != evalTestModel {
			t.Fatalf("request must name %s: %s", evalTestModel, body)
		}
		a := answers[i%len(answers)]
		i++
		res, _ := json.Marshal(map[string]any{"model": evalTestModel, "provider": "Fake", "usage": map[string]any{"cost": 0.001, "prompt_tokens": 10, "completion_tokens": 5}, "choices": []any{map[string]any{"message": map[string]any{"role": "assistant", "content": a}}}})
		return res, 200, nil
	}
	return c
}

func TestEvalRecordsTheAnswerFromTheProviderFunnel(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("Authorization"); got != "Bearer eval-test-key" {
			t.Errorf("provider request has unexpected authorization")
		}
		var req struct {
			Model string `json:"model"`
			Tools []any  `json:"tools"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.Model != evalTestModel || len(req.Tools) != 1 {
			t.Errorf("provider request = %+v, %v", req, err)
		}
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"id":"answer","model":"test/model","provider":"Baidu","usage":{"cost":0.001,"prompt_tokens":10,"completion_tokens":5},"choices":[{"index":0,"finish_reason":"tool_calls","message":{"role":"assistant","content":null,"tool_calls":[{"id":"tool-1","type":"function","function":{"name":"read_note","arguments":"{}"}}]}}]}`)
	}))
	defer upstream.Close()
	funnel, err := provider.NewClient(provider.Config{APIKey: "eval-test-key", BaseURL: upstream.URL, Model: evalTestModel})
	if err != nil {
		t.Fatal(err)
	}
	c := fakeClient(t)
	c.post = openEvalPost(t, evalTestModel, evalCompleter{funnel})
	answer, err := c.Chat(t.Context(), "tool", Request{
		Messages: []Message{{Role: "user", Content: "Read the note"}},
		Tools:    []Tool{{Name: "read_note", Parameters: map[string]any{"type": "object"}}},
	})
	if err != nil || len(answer.ToolCalls) != 1 || answer.ToolCalls[0].Function.Name != "read_note" {
		t.Fatalf("answer = %+v, %v", answer, err)
	}
	ledger, err := os.ReadFile(filepath.Join(c.Out, "ledger.jsonl"))
	if err != nil || !strings.Contains(string(ledger), `"cost":0.001`) || !strings.Contains(string(ledger), `"provider":"Baidu"`) {
		t.Fatalf("ledger = %s, %v", ledger, err)
	}
}

func TestRunRecordsEveryCallAndSummarizes(t *testing.T) {
	c := fakeClient(t, `{"score": 4, "why": "fine"}`)
	s := Scenario{ID: "s1", Group: "g", Asked: "a", Judge: "good",
		Run: func(ctx context.Context, c *Client, tag string) (Output, error) {
			m, err := c.Chat(ctx, tag, Request{Messages: []Message{{Role: "user", Content: "hi"}}})
			return Output{Text: m.Content}, err
		},
		Checks: func(o Output) []Check { return []Check{C("object", OneObject(o.Text) != ""), C("never", false)} },
	}
	rows := c.Run(t, []Scenario{s})
	if len(rows) != 2 || rows[0].Score != 0.5 || rows[0].Judge == nil || rows[0].Judge.Score != 4 {
		t.Fatalf("rows = %+v", rows)
	}
	ledger, _ := os.ReadFile(filepath.Join(c.Out, "ledger.jsonl"))
	if n := strings.Count(string(ledger), "\n"); n != 4 { // 2 runs + 2 judge calls
		t.Fatalf("ledger lines = %d, want 4", n)
	}
	if !strings.Contains(string(ledger), `"model":"`+evalTestModel+`"`) || !strings.Contains(string(ledger), `"cost":0.001`) {
		t.Fatalf("ledger misses model or cost: %s", ledger)
	}
	md, _ := os.ReadFile(filepath.Join(c.Out, "summary.md"))
	if !strings.Contains(string(md), "| g | 50% | 0% | 4.00 |") || !strings.Contains(string(md), "| s1 | 50% | 0% | 4.0 | never |") {
		t.Fatalf("summary:\n%s", md)
	}
}

func TestChatStopsAtBudget(t *testing.T) {
	c := fakeClient(t, "x")
	c.budget = 0.0015
	ctx := context.Background()
	for i := 0; i < 2; i++ {
		if _, err := c.Chat(ctx, "t", Request{}); err != nil {
			t.Fatalf("call %d: %v", i, err)
		}
	}
	if _, err := c.Chat(ctx, "t", Request{}); err == nil || !strings.Contains(err.Error(), "budget") {
		t.Fatalf("third call should stop at the budget, got %v", err)
	}
}

func TestLiveSmoke(t *testing.T) {
	if os.Getenv("AFI_PE_SMOKE") != "1" {
		t.Skip("set AFI_PE=1 AFI_PE_SMOKE=1 for one live call")
	}
	c := Open(t)
	m, err := c.Chat(context.Background(), "smoke", Request{Messages: []Message{{Role: "user", Content: `Answer {"ok": true} only.`}}, JSONObject: true, MaxTokens: 400})
	if err != nil || OneObject(m.Content) == "" {
		t.Fatalf("smoke: %v %q", err, m.Content)
	}
}
