package session

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestModelAvailabilityOffersOnlyARecentlyObservedFallback(t *testing.T) {
	const main, backup = "fixture/main", "fixture/backup"
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !answersChatOnly(w, r) {
			return
		}
		var ask struct {
			Model string `json:"model"`
		}
		if err := json.NewDecoder(r.Body).Decode(&ask); err != nil {
			http.Error(w, "invalid fixture request", http.StatusBadRequest)
			return
		}
		if ask.Model == main {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusNotFound)
			_, _ = fmt.Fprint(w, `{"error":{"message":"Model not found","code":"model_not_found"}}`)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = fmt.Fprintf(w, "data: {\"id\":\"reply\",\"model\":%q,\"choices\":[{\"index\":0,\"delta\":{\"role\":\"assistant\",\"content\":\"ready\"},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n", ask.Model)
	}))
	t.Cleanup(upstream.Close)
	a, err := New(Config{
		Workspace: t.TempDir(), Place: Place{Dir: t.TempDir()}, Model: main, APIKey: "test",
		BaseURL: upstream.URL, ConversationModels: &ConversationModels{Main: main, Fallback: backup},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = a.Close() })
	if got := a.ModelAvailability(main); got.State != ModelUnknown || got.Fallback != nil {
		t.Fatalf("unobserved routes = %+v", got)
	}
	run := func(model string) {
		t.Helper()
		if err := a.UseModelForNow(model); err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		events, err := a.Submit(ctx, "test availability")
		if err != nil {
			t.Fatal(err)
		}
		collect(t, events)
	}
	run(backup)
	if got := a.ModelAvailability(backup); got.State != ModelAvailable || got.Provider == "" {
		t.Fatalf("successful route = %+v", got)
	}
	run(main)
	got := a.ModelAvailability(main)
	if got.State != ModelUnavailable || got.Fallback == nil || got.Fallback.Model != backup || got.Fallback.Provider == "" {
		t.Fatalf("main and verified fallback = %+v", got)
	}
}
