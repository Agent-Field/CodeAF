package session

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/Agent-Field/agentfield/sdk/go/ai"

	"github.com/Agent-Field/codeaf/internal/factory"
)

// A COPY'S TEST RECEIPTS ARE WHAT ITS WORKER'S OWN TEST RUNS SAID: each test
// command's latest run, counted from the outcomes its output stated. A run
// whose output was cut counts nothing unless its whole output, spilled beside
// the worker's journal, is read back; nothing is counted from a command that
// stated no outcomes, and a node keeps its receipts across a checkpoint.
func TestNodeKeepsEachTestCommandsLatestOutcomesFromItsWorker(t *testing.T) {
	dir := t.TempDir()
	head := "--- PASS: TestHead\n"
	whole := head + strings.Repeat("--- PASS: TestMiddle\n", 40) + "--- FAIL: TestTail\n"
	spill := filepath.Join(dir, "action-000001.txt")
	if err := os.WriteFile(spill, []byte(whole), 0o644); err != nil {
		t.Fatal(err)
	}
	cut := head + "\n[output truncated; full output: " + spill + "]\n--- FAIL: TestTail\n"
	messages := []ai.Message{
		contextReplayCall("c1", "bash", `{"command":"go test -v ./ledger"}`),
		contextReplayResult("c1", "--- PASS: TestA\n--- FAIL: TestB\n--- SKIP: TestC\nFAIL"),
		contextReplayCall("c2", "bash", `{"command":"ls"}`),
		contextReplayResult("c2", "ledger.go ledger_test.go"),
		contextReplayCall("c3", "read", `{"path":"out.txt"}`),
		contextReplayResult("c3", "--- PASS: TestRead"),
		contextReplayCall("c4", "bash", `{"command":"go test -v ./ledger"}`),
		contextReplayResult("c4", "--- PASS: TestA\n--- PASS: TestB\n--- SKIP: TestC\nok"),
		contextReplayCall("c5", "bash", `{"command":"pytest"}`),
		contextReplayResult("c5", "--- PASS: TestX… (900 more bytes)"),
		contextReplayCall("c6", "bash", `{"command":"go test -v ./big"}`),
		contextReplayResult("c6", cut),
		contextReplayCall("c7", "bash", `{"command":"go test -v ./gone"}`),
		contextReplayResult("c7", "--- PASS: TestGone\n[output truncated; full output: unavailable]\n--- PASS: TestGone2"),
	}
	got := testReceiptsOf(messages, dir)
	want := []factory.TestCounts{
		{Command: "go test -v ./ledger", Passed: 2, Skipped: 1},
		{Command: "go test -v ./big", Passed: 41, Failed: 1},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("receipts = %+v, want %+v", got, want)
	}
	// A spill outside the worker's own folder, or one that does not begin
	// with what the worker was shown, is not that run's output.
	if other := testReceiptsOf(messages[10:12], t.TempDir()); len(other) != 0 {
		t.Fatalf("a spill outside the journal folder counted: %+v", other)
	}

	node := loneTestNode(t, "fix the ledger")
	node.keepTestReceipts(got)
	node.graph.mu.Lock()
	record := node.recordLocked()
	node.graph.mu.Unlock()
	restored := restoreNode(&TaskGraph{nodes: map[uint64]*TaskNode{}}, record)
	if !reflect.DeepEqual(restored.testReceipts(), want) {
		t.Fatalf("restored receipts = %+v", restored.testReceipts())
	}
	node.keepTestReceipts(nil)
	if len(node.testReceipts()) != 0 {
		t.Fatal("a later worker that ran no tests kept the earlier worker's receipts")
	}
}
