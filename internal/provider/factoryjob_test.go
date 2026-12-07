package provider

import (
	"context"
	"errors"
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

// Before a call naming a job goes to the door, the opener makes sure the door
// holds the job's access; a call it cannot open is not sent.
func TestACallNamingAJobIsOpenedAtTheDoorFirst(t *testing.T) {
	var mu sync.Mutex
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		calls++
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"id":"x","model":"m","choices":[{"index":0,"message":{"role":"assistant","content":"ok"},"finish_reason":"stop"}],"usage":{"prompt_tokens":1,"completion_tokens":1,"total_tokens":2}}`))
	}))
	defer server.Close()
	var opened []int
	fail := false
	SetFactoryJobOpener(func(_ context.Context, job int) error {
		opened = append(opened, job)
		if fail {
			return errors.New("the door is down")
		}
		return nil
	})
	t.Cleanup(func() { SetFactoryJobOpener(nil) })
	call := func(base string, ctx context.Context) error {
		client, err := NewClient(Config{BaseURL: server.URL + base, APIKey: "cfs_test", Model: "m"})
		if err != nil {
			t.Fatal(err)
		}
		_, err = client.CompleteWithMessages(ctx, userMessages("hi"))
		return err
	}
	job := jobctx.With(context.Background(), 5)
	if err := call("/v1/factory/model", job); err != nil {
		t.Fatal(err)
	}
	if err := call("/v1/factory/model", context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := call("/api/v1", job); err != nil {
		t.Fatal(err)
	}
	if len(opened) != 1 || opened[0] != 5 {
		t.Fatalf("opened %v, want job 5 once", opened)
	}
	fail = true
	if err := call("/v1/factory/model", job); err == nil {
		t.Fatal("a call the door could not open for its job went out")
	}
	mu.Lock()
	defer mu.Unlock()
	if calls != 3 {
		t.Fatalf("%d calls reached a server, want 3", calls)
	}
}
