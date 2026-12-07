package thread

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A STEP'S ROUND IS READ AS ITS CHAT SAID IT, tool calls included. The worker
// sends this reading of a finished round to the factory, so the brief, the
// step's replies and each call it made come back in order, with the clocks
// the journal kept.
func TestReadStepKeepsBriefRepliesAndToolCallsInOrder(t *testing.T) {
	path := filepath.Join(t.TempDir(), "step.jsonl")
	lines := []string{
		`{"type":"session","version":1,"id":"s","cwd":"/tmp","model":"test/model","timestamp":"2026-10-11T12:00:00Z"}`,
		`{"type":"message","role":"user","content":"fix the loader","timestamp":"2026-10-11T12:00:01Z"}`,
		`{"type":"message","role":"assistant","content":"","toolCalls":[{"id":"call-1","type":"function","function":{"name":"bash","arguments":"{\"command\":\"go test ./...\"}"}}],"timestamp":"2026-10-11T12:00:02Z"}`,
		`{"type":"message","role":"tool","toolCallId":"call-1","content":"ok","timestamp":"2026-10-11T12:00:03Z"}`,
		`{"type":"message","role":"assistant","content":"The loader is fixed.","timestamp":"2026-10-11T12:00:04Z"}`,
	}
	if err := os.WriteFile(path, []byte(strings.Join(lines, "\n")+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	got := ReadStep(path, "build", 2)
	if got.Step != "build" || got.Round != 2 || got.Cut != 0 {
		t.Fatalf("conversation header: %+v", got)
	}
	var roles []string
	for _, e := range got.Entries {
		roles = append(roles, e.Role)
	}
	if strings.Join(roles, ",") != "user,tool,agent" {
		t.Fatalf("roles %v, want user,tool,agent: %+v", roles, got.Entries)
	}
	if got.Entries[0].Text != "fix the loader" || got.Entries[0].At.IsZero() {
		t.Fatalf("brief: %+v", got.Entries[0])
	}
	if got.Entries[1].Tool != "bash" {
		t.Fatalf("tool call: %+v", got.Entries[1])
	}
	if got.Entries[2].Text != "The loader is fixed." {
		t.Fatalf("reply: %+v", got.Entries[2])
	}
	if empty := ReadStep(filepath.Join(t.TempDir(), "absent"), "build", 1); len(empty.Entries) != 0 {
		t.Fatalf("a missing chat has no lines: %+v", empty)
	}
}
