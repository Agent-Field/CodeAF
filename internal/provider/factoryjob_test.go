package provider

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"github.com/Agent-Field/codeaf/internal/factory/jobctx"
)

// A model call made under a Factory job's context names the job to the
// organization's model door; a call under no job names none, and a provider
// that is not the door is never told.
func TestAModelCallNamesTheFactoryJobItIsForToTheDoorAlone(t *testing.T) {
	var mu sync.Mutex
	seen := map[string][]string{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		seen[r.URL.Path] = append(seen[r.URL.Path], r.Header.Get(FactoryJobHeader))
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"id":"x","model":"m","choices":[{"index":0,"message":{"role":"assistant","content":"ok"},"finish_reason":"stop"}],"usage":{"prompt_tokens":1,"completion_tokens":1,"total_tokens":2}}`))
	}))
	defer server.Close()
	call := func(base string, ctx context.Context) {
		t.Helper()
		client, err := NewClient(Config{BaseURL: server.URL + base, APIKey: "cfs_test", Model: "m"})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := client.CompleteWithMessages(ctx, userMessages("hi")); err != nil {
			t.Fatal(err)
		}
	}
	job := jobctx.With(context.Background(), 17)
	call("/v1/factory/model", job)
	call("/v1/factory/model", context.Background())
	call("/api/v1", job)
	mu.Lock()
	defer mu.Unlock()
	door, other := seen["/v1/factory/model/chat/completions"], seen["/api/v1/chat/completions"]
	if len(door) != 2 || door[0] != "17" || door[1] != "" {
		t.Fatalf("the door was told %q, want 17 then none", door)
	}
	if len(other) != 1 || other[0] != "" {
		t.Fatalf("a provider that is not the door was told %q", other)
	}
}
