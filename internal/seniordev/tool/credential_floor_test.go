//go:build !windows

package tool

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// This program's tool loop does not pass the session's gate, so it asks the floor.
func TestSeniorDevCannotReadACredential(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	workDir := filepath.Join(home, "project")
	if err := os.MkdirAll(workDir, 0o755); err != nil {
		t.Fatal(err)
	}
	registry := New(workDir)
	for name, input := range map[string]map[string]any{
		"bash": {"command": "gh auth token", "description": "x"},
		"read": {"filePath": filepath.Join(home, ".netrc")},
	} {
		_, err := execute(t, registry, name, input)
		if err == nil || !strings.Contains(err.Error(), "Blocked") {
			t.Fatalf("%s answered %v, want the refusal", name, err)
		}
	}
}

// Nor does a delegate change who may reach something: it has nobody to ask, so
// `canvas members add` on itself is refused with the reason (t-4ne5).
func TestSeniorDevCannotGrantItselfAccess(t *testing.T) {
	workDir := t.TempDir()
	registry := New(workDir)
	_, err := execute(t, registry, "bash", map[string]any{"command": "canvas members add cv_1 did:key:me --role editor", "description": "x"})
	if err == nil || !strings.Contains(err.Error(), "changes who may reach") {
		t.Fatalf("canvas members add answered %v, want the access refusal", err)
	}
}
