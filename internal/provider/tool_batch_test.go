package provider

import (
	"encoding/json"
	"reflect"
	"testing"

	"github.com/Agent-Field/agentfield/sdk/go/ai"
)

func TestWireKeepsToolBatchTogetherAcrossNotifications(t *testing.T) {
	call := func(id string) ai.ToolCall {
		return ai.ToolCall{ID: id, Type: "function", Function: ai.ToolCallFunction{Name: "read", Arguments: "{}"}}
	}
	note := func(text string) ai.Message {
		return ai.Message{Role: "user", Content: []ai.ContentPart{{Type: "text", Text: text}}}
	}
	history := []ai.Message{
		{Role: "assistant", ToolCalls: []ai.ToolCall{call("a"), call("b")}},
		note("task stopped"),
		{Role: "tool", ToolCallID: "b"},
		note("task finished"),
		{Role: "tool", ToolCallID: "a"},
		note("next turn"),
	}
	before := append([]ai.Message(nil), history...)
	client, recorded := newTestClient(t, Config{Model: "review/tools"})
	tools := ai.WithTools([]ai.ToolDefinition{{Type: "function", Function: ai.ToolFunction{Name: "read"}}})
	if _, err := client.CompleteWithMessages(t.Context(), history, tools); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(history, before) {
		t.Fatal("request changed the caller's history")
	}
	if len(recorded.raw) != 1 {
		t.Fatalf("requests = %d, want one", len(recorded.raw))
	}
	var body struct {
		Messages []json.RawMessage `json:"messages"`
	}
	if err := json.Unmarshal(recorded.raw[0], &body); err != nil {
		t.Fatal(err)
	}
	if len(body.Messages) != len(before) {
		t.Fatalf("got %d messages, want %d", len(body.Messages), len(before))
	}
	for i, j := range []int{0, 2, 4, 1, 3, 5} {
		want, err := json.Marshal(before[j])
		if err != nil {
			t.Fatal(err)
		}
		var gotValue, wantValue any
		if json.Unmarshal(body.Messages[i], &gotValue) != nil || json.Unmarshal(want, &wantValue) != nil || !reflect.DeepEqual(gotValue, wantValue) {
			t.Errorf("message %d = %s, want %s", i, body.Messages[i], want)
		}
	}
}

func TestGroupToolResultsLeavesUnbrokenAndAmbiguousHistoryAlone(t *testing.T) {
	call := ai.Message{Role: "assistant", ToolCalls: []ai.ToolCall{{ID: "a"}, {ID: "b"}}}
	a, b := ai.Message{Role: "tool", ToolCallID: "a"}, ai.Message{Role: "tool", ToolCallID: "b"}
	note := ai.Message{Role: "user"}
	for name, history := range map[string][]ai.Message{
		"adjacent":   {call, a, b, note},
		"incomplete": {call, note, a},
		"duplicate":  {call, note, a, a},
		"unknown":    {call, note, a, {Role: "tool", ToolCallID: "c"}},
		"next turn":  {call, note, a, {Role: "assistant"}, b},
		"system":     {call, note, a, {Role: "system"}, b},
	} {
		before := append([]ai.Message(nil), history...)
		if got := groupToolResults(history); !reflect.DeepEqual(got, before) || &got[0] != &history[0] {
			t.Errorf("%s: changed history", name)
		}
	}
}
