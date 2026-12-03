package prompteval

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Agent-Field/agentfield/sdk/go/ai"

	"github.com/Agent-Field/codeaf/internal/provider"
)

// testModel is an invented model id.
const testModel = "vendor/model-a"

func fakeClient(t *testing.T, answers ...string) *Client {
	t.Helper()
	c := &Client{Model: testModel, Label: "fake", Out: t.TempDir(), N: 2, Par: 2, budget: 1, models: map[string]bool{}}
	i := 0
	c.complete = func(context.Context, []ai.Message, ...ai.Option) (*ai.Response, error) {
		a := answers[i%len(answers)]
		i++
		cost := 0.001
		return &ai.Response{Model: testModel, Usage: &ai.Usage{Cost: &cost, PromptTokens: 10, CompletionTokens: 5}, Choices: []ai.Choice{{Message: ai.Message{Role: "assistant", Content: []ai.ContentPart{{Type: "text", Text: a}}}}}}, nil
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
	c.complete = func(context.Context, []ai.Message, ...ai.Option) (*ai.Response, error) {
		t.Fatal("a request was sent without a model")
		return nil, nil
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

// A tool loop crosses the funnel intact: the tools go out as options, and the model's call comes back as the next
// request's assistant turn followed by the tool's answer.
func TestLoopCarriesToolCallsThroughTheFunnel(t *testing.T) {
	c := fakeClient(t, "x")
	var seen [][]ai.Message
	var carried []provider.MessageReasoning
	c.complete = func(ctx context.Context, msgs []ai.Message, options ...ai.Option) (*ai.Response, error) {
		var req ai.Request
		for _, o := range options {
			if err := o(&req); err != nil {
				t.Fatal(err)
			}
		}
		if len(req.Tools) != 1 || req.Tools[0].Function.Name != "look" || req.Tools[0].Function.Parameters["type"] != "object" {
			t.Fatalf("tools = %+v", req.Tools)
		}
		seen = append(seen, msgs)
		cost := 0.001
		reply := ai.Message{Role: "assistant", Content: []ai.ContentPart{{Type: "text", Text: "done"}}}
		if len(seen) == 1 {
			provider.EmitReasoning(ctx, "reasoning", "think", json.RawMessage(`[{"type":"reasoning.text","text":"think"}]`))
		} else {
			carried = provider.MessageReasoningFrom(ctx)
		}
		if len(seen) == 1 {
			reply = ai.Message{Role: "assistant", ToolCalls: []ai.ToolCall{{ID: "c1", Type: "function", Function: ai.ToolCallFunction{Name: "look", Arguments: `{"q":"a"}`}}}}
		}
		return &ai.Response{Model: testModel, Usage: &ai.Usage{Cost: &cost}, Choices: []ai.Choice{{Message: reply}}}, nil
	}
	tools := []Tool{{Name: "look", Description: "look", Parameters: map[string]any{"type": "object"}}}
	o, err := c.Loop(context.Background(), "loop", []Message{{Role: "user", Content: "go"}}, tools, 3, func(name string, args map[string]any) string {
		return "seen " + args["q"].(string)
	})
	if err != nil || o.Text != "done" || len(o.Calls) != 1 || o.Calls[0].Name != "look" {
		t.Fatalf("loop = %+v, %v", o, err)
	}
	if len(seen) != 2 || len(seen[1]) != 3 {
		t.Fatalf("second request = %+v", seen)
	}
	asked, answered := seen[1][1], seen[1][2]
	if len(asked.ToolCalls) != 1 || asked.ToolCalls[0].ID != "c1" || answered.Role != "tool" || answered.ToolCallID != "c1" || answered.Content[0].Text != "seen a" {
		t.Fatalf("assistant/tool turns = %+v / %+v", asked, answered)
	}
	// The tool turn's working goes back beside the assistant message it came with.
	if len(carried) != 3 || carried[1].Field != "reasoning" || carried[1].Text != "think" || !strings.Contains(string(carried[1].Details), `"think"`) || carried[1].Model != testModel {
		t.Fatalf("carried reasoning = %+v", carried)
	}
}

// One live tool turn through the funnel: the model calls the tool, its answer and working go back, and it answers.
func TestLiveToolLoopSmoke(t *testing.T) {
	if os.Getenv("AFI_PE_SMOKE") != "1" {
		t.Skip("set AFI_PE=1 AFI_PE_SMOKE=1 for one live tool loop")
	}
	c := Open(t)
	var reasoned bool
	tools := []Tool{{Name: "lookup", Description: "Look up the release codename.", Parameters: map[string]any{"type": "object", "properties": map[string]any{}}}}
	msgs := []Message{{Role: "user", Content: "Call lookup once, then tell me the release codename in one word."}}
	first, err := c.Chat(context.Background(), "smoke-tool#0", Request{Messages: msgs, Tools: tools, MaxTokens: 2000, Reasoning: "low"})
	if err != nil || len(first.ToolCalls) == 0 {
		t.Fatalf("first turn: %v %+v", err, first)
	}
	reasoned = first.Reasoning != nil
	msgs = append(msgs, Message{Role: "assistant", Content: first.Content, ToolCalls: first.ToolCalls, Reasoning: first.Reasoning},
		Message{Role: "tool", ToolCallID: first.ToolCalls[0].ID, Content: "cedar"})
	second, err := c.Chat(context.Background(), "smoke-tool#1", Request{Messages: msgs, Tools: tools, MaxTokens: 2000, Reasoning: "low"})
	if err != nil || !strings.Contains(strings.ToLower(second.Content), "cedar") {
		t.Fatalf("second turn: %v %q", err, second.Content)
	}
	ledger, _ := os.ReadFile(filepath.Join(c.Out, "ledger.jsonl"))
	t.Logf("reasoning carried back: %v; spent $%.5f over %d calls\n%s", reasoned, c.spent, c.calls, ledger)
}
