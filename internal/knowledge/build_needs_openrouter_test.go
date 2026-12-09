package knowledge_test

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/knowledge"
)

// A home with chats to learn from and no OpenRouter connection (a local model
// only) says what is missing instead of a bare failure, and calls no model.
func TestKnowledgeBuildWithoutOpenRouterSaysWhatIsMissing(t *testing.T) {
	v := knowledge.Open(t.TempDir())
	if err := v.StartBuild(); err != nil {
		t.Fatal(err)
	}
	original := http.DefaultTransport
	t.Cleanup(func() { http.DefaultTransport = original })
	http.DefaultTransport = knowledgeTransport(func(r *http.Request) (*http.Response, error) {
		t.Errorf("a build without OpenRouter called a model: %s", r.URL)
		return nil, errors.New("no model call expected")
	})
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		done <- v.Run(ctx, runtimeHistory{journals: []knowledge.Journal{{ID: "chat-1", Session: "chat", Size: 1}}}, func() string { return "" })
	}()
	defer func() {
		cancel()
		select {
		case err := <-done:
			if !errors.Is(err, context.Canceled) {
				t.Errorf("worker cancellation: %v", err)
			}
		case <-time.After(10 * time.Second):
			t.Error("the worker did not stop when cancelled")
		}
	}()
	deadline := time.Now().Add(9 * time.Second)
	var last knowledge.BuildStatus
	for time.Now().Before(deadline) {
		state, err := v.Snapshot()
		if err != nil {
			t.Fatal(err)
		}
		last = state.Build
		if last.Phase == knowledge.BuildFailed {
			if last.Error != knowledge.NeedsOpenRouterNotice {
				t.Fatalf("the stopped build does not say what is missing: %q", last.Error)
			}
			if state.Pending == 0 {
				t.Fatal("the chats waiting to be learned were dropped")
			}
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("a build without OpenRouter never stopped: %+v", last)
}
