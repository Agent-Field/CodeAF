package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/Agent-Field/codeaf/internal/home"
)

// A FACTORY STEP'S FENCE CLOSES THE FACTORY'S STORE (live round 6): its
// worktree sits inside the store, and the store's records and the service's
// token beside it are not the step's to read. Its own worktree and the job
// areas stay open.
func TestAFactoryStepsFenceClosesTheFactoryStore(t *testing.T) {
	t.Setenv(home.EnvVar, t.TempDir())
	store := v3FactoryRoot()
	where := filepath.Join(store, "work", "7")
	if err := os.MkdirAll(where, 0o700); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"7.json", "serve.json"} {
		if err := os.WriteFile(filepath.Join(store, name), []byte("{}"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	fence, err := unattendedFence(where, home.Dir())
	if err != nil || fence == nil {
		t.Fatalf("fence: %v", err)
	}
	for _, name := range []string{"7.json", "serve.json"} {
		if fence.Allows(filepath.Join(store, name), false) {
			t.Errorf("a factory step may read the store's %s", name)
		}
	}
	if !fence.Allows(filepath.Join(where, "main.go"), true) {
		t.Fatal("a factory step may not write its own worktree")
	}
}
