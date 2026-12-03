package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Agent-Field/agentfield/sdk/go/ai"
	"github.com/Agent-Field/codeaf/internal/provider"
)

// A live Catch me up on a chat ask came back empty every time: the app's model
// client carried its own pinned effort (low), the pin outranked the summary's
// "off", and the whole small answer budget went to reasoning. The summary's
// reasoning-off must hold past a client's pinned effort.
func TestAskContextSummaryTurnsReasoningOffPastAPinnedEffort(t *testing.T) {
	var body map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewDecoder(r.Body).Decode(&body)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"model":"sim/model","choices":[{"index":0,"finish_reason":"stop","message":{"role":"assistant","content":"{}"}}],"usage":{"prompt_tokens":10,"completion_tokens":2,"total_tokens":12}}`))
	}))
	defer server.Close()
	client, err := provider.NewClient(provider.Config{APIKey: "test-key", BaseURL: server.URL, Model: "sim/model", Effort: provider.EffortLow})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := client.CompleteWithMessages(afiAskContextEffort(context.Background()),
		[]ai.Message{{Role: "user", Content: []ai.ContentPart{{Type: "text", Text: "ask"}}}}); err != nil {
		t.Fatal(err)
	}
	reasoning, _ := body["reasoning"].(map[string]any)
	if enabled, present := reasoning["enabled"].(bool); !present || enabled {
		t.Fatalf("reasoning = %#v, want the summary's disable to win over the client's pinned effort", body["reasoning"])
	}
}
