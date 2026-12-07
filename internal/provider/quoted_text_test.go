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
	if !ok || body["max_tokens"] != float64(128) || prefs["data_collection"] != "deny" || prefs["allow_fallbacks"] != false || prefs["require_parameters"] != true {
		t.Fatalf("uncapped request: %+v", body)
	}
	cap, ok := prefs["max_price"].(map[string]any)
	if !ok || cap["prompt"] != .25 || cap["completion"] != 1.0 || cap["request"] != 0.0 {
		t.Fatalf("price limit = %+v", cap)
	}
}

func TestQuotedCompletionKeepsReceiptWhenReasoningUsesOutputCeiling(t *testing.T) {
	const model = "fixture/quoted-thinking"
	quirksAt(t, model)
	recorded := &capture{}
	cfg := Config{APIKey: "test-key", BaseURL: "https://openrouter.ai/api/v1", Model: model,
		HTTPClient: handlerClient(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			recorded.record(r)
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"model":"fixture/quoted-thinking","choices":[{"index":0,"finish_reason":"length","message":{"role":"assistant","content":""}}],"usage":{"prompt_tokens":10,"completion_tokens":128,"cost":0.0001}}`))
		})),
		SupportsParameter: func(string, string) (bool, bool) { return true, true },
	}
	ctx := WithConfiguredReasoningEffort(t.Context(), EffortOff)
	got, sent, err := CompleteQuotedText(ctx, cfg, userMessages("summarize"), QuotedTextLimit{
		PromptUSD: .25e-6, CompletionUSD: 1e-6, OutputTokens: 128,
	})
	if err != nil || !sent || got == nil || got.Model != model || got.Usage == nil ||
		got.Usage.Cost == nil || *got.Usage.Cost != .0001 || recorded.count() != 1 {
		t.Fatalf("quoted request lost its paid receipt: sent=%t err=%v requests=%d", sent, err, recorded.count())
	}
}
