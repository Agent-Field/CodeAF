package provider

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
)

// A model call made under a Factory job's context names the job to the
// organization's model door; a call under no job names none.
func TestAModelCallNamesTheFactoryJobItIsFor(t *testing.T) {
	var mu sync.Mutex
	var seen []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		seen = append(seen, r.Header.Get(FactoryJobHeader))
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"id":"x","model":"m","choices":[{"index":0,"message":{"role":"assistant","content":"ok"},"finish_reason":"stop"}],"usage":{"prompt_tokens":1,"completion_tokens":1,"total_tokens":2}}`))
	}))
	defer server.Close()
	client, err := NewClient(Config{BaseURL: server.URL + "/v1", APIKey: "cfs_test", Model: "m"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := client.CompleteWithMessages(WithFactoryJob(context.Background(), 17), userMessages("hi")); err != nil {
		t.Fatal(err)
	}
	if _, err := client.CompleteWithMessages(context.Background(), userMessages("hi")); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(seen) < 2 || seen[0] != "17" || seen[len(seen)-1] != "" {
		t.Fatalf("job headers seen = %q, want 17 then none", seen)
	}
}
