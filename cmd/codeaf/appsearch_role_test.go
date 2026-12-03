package main

import (
	"encoding/json"
	"testing"

	"github.com/Agent-Field/codeaf/internal/appwire"
	"github.com/Agent-Field/codeaf/internal/store"
)

func TestSearchAllPreservesConversationHitRole(t *testing.T) {
	world := newLocalSetup(t)
	world.backend.searchWords = func(string, int) ([]store.ConversationHit, error) {
		return []store.ConversationHit{
			{MessageHit: store.MessageHit{Seq: 1, SessionID: "chat", Role: store.RoleUser, Body: "Launch Review Notes"}},
			{MessageHit: store.MessageHit{Seq: 2, SessionID: "chat", Role: store.RoleAgent, Body: "Launch Review Notes is ready"}},
			{MessageHit: store.MessageHit{Seq: 3, SessionID: "chat", Role: "tool_call", ToolName: "ws_file_create", Body: "Launch Review Notes"}},
			{MessageHit: store.MessageHit{Seq: 4, SessionID: "chat", Role: "tool_result", ToolName: "ws_file_create", Body: "Launch Review Notes"}},
		}, nil
	}
	reply, err := appwire.Call(world.backend, "search.all", json.RawMessage(`{"query":"Launch Review Notes"}`))
	if err != nil {
		t.Fatal(err)
	}
	data, err := json.Marshal(reply)
	if err != nil {
		t.Fatal(err)
	}
	var decoded struct {
		Groups []struct {
			Kind string
			Hits []struct {
				Role string
				Tool string `json:"tool_name"`
			}
		}
	}
	if err := json.Unmarshal(data, &decoded); err != nil {
		t.Fatal(err)
	}
	for _, group := range decoded.Groups {
		if group.Kind == "message" {
			if len(group.Hits) != 4 || group.Hits[0].Role != "user" || group.Hits[1].Role != "agent" ||
				group.Hits[0].Tool != "" || group.Hits[1].Tool != "" ||
				group.Hits[2].Role != "tool_call" || group.Hits[3].Role != "tool_result" ||
				group.Hits[2].Tool != "ws_file_create" || group.Hits[3].Tool != "ws_file_create" {
				t.Fatalf("message roles absent or wrong: %s", data)
			}
			return
		}
	}
	t.Fatalf("missing message group: %s", data)
}
