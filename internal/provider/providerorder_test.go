package provider

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
)

// A caller that ranks the router's machines sends that ranking as the
// request's provider order, with fallbacks as it said; a call without one
// sends no order.
func TestAProviderOrderRidesTheRequest(t *testing.T) {
	var bodies []map[string]any
	transport := roundTripFunc(func(r *http.Request) (*http.Response, error) {
		if strings.HasSuffix(r.URL.Path, "/chat/completions") {
			raw, _ := io.ReadAll(r.Body)
			var body map[string]any
			_ = json.Unmarshal(raw, &body)
			bodies = append(bodies, body)
		}
		frame := `data: {"id":"g","model":"m/x","choices":[{"index":0,"delta":{"content":"ok"},"finish_reason":"stop"}],"usage":{"prompt_tokens":1,"completion_tokens":1}}` + "\n\ndata: [DONE]\n\n"
		return &http.Response{StatusCode: http.StatusOK, Header: http.Header{"Content-Type": {"text/event-stream"}}, Body: io.NopCloser(strings.NewReader(frame))}, nil
	})
	client, err := NewClient(Config{APIKey: "k", BaseURL: "https://openrouter.ai/api/v1", Model: "m/x", HTTPClient: &http.Client{Transport: transport}})
	if err != nil {
		t.Fatal(err)
	}
	ctx := WithProviderOrder(t.Context(), []string{"Alpha", "Beta"}, true)
	if _, err := client.CompleteWithMessages(ctx, userMessages("hello")); err != nil {
		t.Fatal(err)
	}
	if len(bodies) == 0 {
		t.Fatal("no completion was sent")
	}
	prefs, _ := bodies[0]["provider"].(map[string]any)
	order, _ := prefs["order"].([]any)
	if len(order) != 2 || order[0] != "Alpha" || order[1] != "Beta" || prefs["allow_fallbacks"] != true {
		t.Fatalf("provider object = %v", bodies[0]["provider"])
	}
	bodies = nil
	if _, err := client.CompleteWithMessages(t.Context(), userMessages("hello")); err != nil {
		t.Fatal(err)
	}
	if prefs, _ := bodies[0]["provider"].(map[string]any); prefs["order"] != nil {
		t.Fatalf("an unranked call sent an order: %v", prefs)
	}
}
