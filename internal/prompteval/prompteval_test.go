package prompteval

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// testModel is an invented model id.
const testModel = "vendor/model-a"

func fakeClient(t *testing.T, answers ...string) *Client {
	t.Helper()
	c := &Client{Model: testModel, Label: "fake", Out: t.TempDir(), N: 2, Par: 2, budget: 1, models: map[string]bool{}}
	i := 0
	c.post = func(_ context.Context, body []byte) ([]byte, int, error) {
		var req map[string]any
		if err := json.Unmarshal(body, &req); err != nil || req["model"] != testModel {
			t.Fatalf("request must name %s: %s", testModel, body)
		}
		a := answers[i%len(answers)]
		i++
		res, _ := json.Marshal(map[string]any{"model": testModel, "provider": "Fake", "usage": map[string]any{"cost": 0.001, "prompt_tokens": 10, "completion_tokens": 5}, "choices": []any{map[string]any{"message": map[string]any{"role": "assistant", "content": a}}}})
		return res, 200, nil
	}
	return c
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
	if !strings.Contains(string(ledger), `"model":"`+testModel+`"`) || !strings.Contains(string(ledger), `"cost":0.001`) {
		t.Fatalf("ledger misses model or cost: %s", ledger)
	}
	md, _ := os.ReadFile(filepath.Join(c.Out, "summary.md"))
	if !strings.Contains(string(md), "| g | 50% | 0% | 4.00 |") || !strings.Contains(string(md), "| s1 | 50% | 0% | 4.0 | never |") {
		t.Fatalf("summary:\n%s", md)
	}
}

// The model is configuration: a client without one sends nothing.
func TestChatRefusesWithoutAConfiguredModel(t *testing.T) {
	c := fakeClient(t, "x")
	c.Model = ""
	c.post = func(context.Context, []byte) ([]byte, int, error) {
		t.Fatal("a request was sent without a model")
		return nil, 0, nil
	}
	if _, err := c.Chat(context.Background(), "t", Request{}); err == nil || !strings.Contains(err.Error(), "AFI_PE_MODEL") {
		t.Fatalf("err = %v", err)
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
