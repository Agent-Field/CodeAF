package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/Agent-Field/codeaf/internal/factory"
)

// A STEP WHOSE AGENT RAN THE TESTS KEEPS THEIR CASES: the measured go test
// whose counts the step reports also names its tests, and the step's result
// keeps each with its verdict, time and, for a failure, its file:line. A run
// that was not measured names none.
func TestAStepsAgentRunTestsKeepTheirCases(t *testing.T) {
	file := filepath.Join(t.TempDir(), "transcript.jsonl")
	journal := `{"role":"assistant","toolCalls":[{"id":"a","function":{"name":"bash","arguments":"{\"command\":\"go test -v ./...\"}"}}]}
{"role":"tool","toolCallId":"a","content":"=== RUN   TestA\n--- PASS: TestA (0.01s)\n=== RUN   TestB\n    b_test.go:12: want 1\n--- FAIL: TestB (0.30s)\nFAIL\nCommand exited with code 1"}
`
	if err := os.WriteFile(file, []byte(journal), 0600); err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	c := stageConversation{file: file, dir: root}
	c.ExecutionNotes()
	if got := c.TestCases(); got != nil {
		t.Fatalf("an unmeasured run named cases: %+v", got)
	}
	measureStageReceipt(t, file, root, "a", "go test -v ./...", "=== RUN   TestA\n--- PASS: TestA (0.01s)\n=== RUN   TestB\n    b_test.go:12: want 1\n--- FAIL: TestB (0.30s)\nFAIL\n", 1)
	_, counts := c.ExecutionNotes()
	got := c.TestCases()
	if counts == nil || counts.Failed != 1 || len(got) != 2 {
		t.Fatalf("counts = %+v cases = %+v", counts, got)
	}
	if b := got[1]; b.Name != "TestB" || b.Verdict != factory.TestFailed || b.Where != "b_test.go:12" || b.Seconds != 0.3 {
		t.Fatalf("failed case = %+v", b)
	}
}
