package main

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/config"
	"github.com/Agent-Field/codeaf/internal/knowledge"
)

type oneChatHistory struct{}

func (oneChatHistory) Inventory(context.Context) ([]knowledge.Journal, error) {
	return []knowledge.Journal{{ID: "chat-1", Session: "chat", Size: 1}}, nil
}

func (oneChatHistory) Read(_ context.Context, j knowledge.Journal, _ knowledge.JournalCursor) (knowledge.JournalBatch, error) {
	return knowledge.JournalBatch{Sources: []knowledge.Source{{ID: j.ID, Session: j.Session, Role: "user", TS: "2026-12-09T12:00:00Z", Text: "Cedar queues jobs."}}, Cursor: knowledge.JournalCursor{Offset: j.Size}}, nil
}

// The Library's snapshot carries why its build stopped, so the app can say it
// (a home with a local model only has no OpenRouter to build through).
func TestLibrarySnapshotSaysWhyTheBuildStopped(t *testing.T) {
	profile := t.TempDir()
	b := &appBackend{profileDir: profile}
	v := b.library()
	if err := v.StartBuild(); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- v.Run(ctx, oneChatHistory{}, func() string { return "" }) }()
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
	for time.Now().Before(deadline) {
		snapshot, err := b.KnowledgeSnapshot()
		if err != nil {
			t.Fatal(err)
		}
		if snapshot.Build.Phase == knowledge.BuildFailed {
			if snapshot.Build.Error != knowledge.NeedsOpenRouterNotice {
				t.Fatalf("the snapshot does not say why the build stopped: %q", snapshot.Build.Error)
			}
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("the build without OpenRouter never stopped")
}

// The Library builds only through OpenRouter: a home whose default source is
// something else, or OpenRouter with no key, has no key to build with.
func TestKnowledgeKeyIsOnlyAConnectedOpenRouter(t *testing.T) {
	for _, c := range []struct {
		name string
		cfg  config.Config
		want string
	}{
		{"OpenRouter with a key", config.Config{APIKey: "fixture", BaseURL: config.DefaultBaseURL}, "fixture"},
		{"OpenRouter without a key", config.Config{BaseURL: config.DefaultBaseURL}, ""},
		{"a local model only", config.Config{APIKey: "ollama", BaseURL: "http://127.0.0.1:11434/v1"}, ""},
	} {
		if got := knowledgeKey(c.cfg); got != c.want {
			t.Errorf("%s: knowledgeKey = %q, want %q", c.name, got, c.want)
		}
	}
}
