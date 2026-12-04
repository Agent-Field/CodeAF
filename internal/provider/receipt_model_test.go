package provider

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

// A receipt fetched later names the model the router served; the row is
// filed under it with the alias that was asked for kept beside it, as a live
// answer's row is.
func TestALateReceiptNamesTheServedModelAndKeepsTheAlias(t *testing.T) {
	defer shortenStallBounds(t, time.Second, 30*time.Millisecond)()
	const alias, served = "~deepseek/deepseek-v4-flash-latest", "deepseek/deepseek-v4-flash-0731"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/chat/completions":
			writeReceiptCut(w, r, "generation-m1")
		case "/generation":
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprintf(w, `{"data":{"model":%q,"total_cost":0.02,"tokens_prompt":9,"tokens_completion":3}}`, served)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(server.Close)
	client, err := NewClient(Config{APIKey: "receipt-key", BaseURL: server.URL, Model: alias, HTTPClient: server.Client()})
	if err != nil {
		t.Fatal(err)
	}
	client.velocity = newVelocityLedger()
	client.wait = func(context.Context, time.Duration) error { return nil }
	results := make(chan Reconciled, 1)
	ctx := WithReconcile(WithStreamObserver(t.Context(), func(StreamEvent) {}), func(result Reconciled) { results <- result })
	if _, err := client.CompleteWithMessages(ctx, userMessages("hello")); err == nil {
		t.Fatal("the stream did not reach its cut")
	}
	result := receiptResult(t, results)
	if !result.Found || result.Model != served || result.Requested != alias || result.ResolvedFrom() != alias {
		t.Fatalf("receipt = model %q requested %q found %v, want model %q requested %q", result.Model, result.Requested, result.Found, served, alias)
	}
}
