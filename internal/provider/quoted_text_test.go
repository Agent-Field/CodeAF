package provider

import (
	"net/http"
	"testing"
)

func TestQuotedCompletionNeverSendsAnUncappedRetry(t *testing.T) {
	recorded := &capture{}
	cfg := Config{APIKey: "test-key", BaseURL: "https://openrouter.ai/api/v1", Model: "fixture/model",
		HTTPClient: handlerClient(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			recorded.record(r)
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"error":{"message":"No endpoints available matching your guardrail restrictions and data policy","code":404}}`))
		})),
	}
	_, sent, err := CompleteQuotedText(t.Context(), cfg, userMessages("summarize"), QuotedTextLimit{
		PromptUSD: .25e-6, CompletionUSD: 1e-6, OutputTokens: 128,
	})
	if err == nil || !sent || len(recorded.bodies) != 1 {
		t.Fatalf("completion: sent=%t err=%v requests=%d", sent, err, len(recorded.bodies))
	}
	body := recorded.body(0)
	prefs, ok := body["provider"].(map[string]any)
	if !ok || body["max_tokens"] != float64(128) || prefs["allow_fallbacks"] != false || prefs["require_parameters"] != true {
		t.Fatalf("uncapped request: %+v", body)
	}
	cap, ok := prefs["max_price"].(map[string]any)
	if !ok || cap["prompt"] != .25 || cap["completion"] != 1.0 || cap["request"] != 0.0 {
		t.Fatalf("price limit = %+v", cap)
	}
}
