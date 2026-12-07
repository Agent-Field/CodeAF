package session

import (
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/Agent-Field/agentfield/sdk/go/ai"

	"github.com/Agent-Field/codeaf/internal/factory"
)

// ── WHAT A COPY'S WORKER'S OWN TEST RUNS SAID ───────────────────────────────
//
// A task node (one fan-out copy) keeps, per test command its last worker ran,
// the outcomes that run's own output stated ([factory.ParseTestCounts]: Go
// verbose or JSON, TAP, a pytest summary). They are RECEIPTS, the worker's own
// copy's word, kept for a reader to say "unit 162 · integration 38" per copy;
// they are never a verdict, which only the checker gives.
//
// NOTHING IS COUNTED FROM A CUT OUTPUT. A result the belt cut in the middle
// is read back whole from the spill it names, and only when that spill is in
// the worker's own journal folder and begins with exactly what the worker was
// shown; any other cut result counts nothing, because a count of half a log
// is a wrong number, not a smaller one.

// testReceiptSpillLimit bounds one spilled output read back for counting.
const testReceiptSpillLimit = 64 << 20

// cutTail is the generic tool-result cut's mark ([capBytes]).
var cutTail = regexp.MustCompile(`… \([0-9]+ more bytes\)\s*$`)

// spillMark finds the branch belt's cut mark ([bashTruncationMarker]).
var spillMark = regexp.MustCompile(`\n\[output truncated; full output: ([^\]\n]+)\]\n`)

// testReceiptsOf reads the test receipts out of a worker's transcript: each
// bash command's latest run that stated outcomes, in the order the commands
// first ran. journal is the worker's own journal folder, empty when it has
// none.
func testReceiptsOf(messages []ai.Message, journal string) []factory.TestCounts {
	calls := toolResultCalls(messages)
	var out []factory.TestCounts
	at := map[string]int{}
	for index, message := range messages {
		call, ok := calls[index]
		if !ok || !strings.EqualFold(message.Role, "tool") || call.Function.Name != "bash" {
			continue
		}
		var args struct {
			Command string `json:"command"`
		}
		if json.Unmarshal([]byte(call.Function.Arguments), &args) != nil || strings.TrimSpace(args.Command) == "" {
			continue
		}
		output, whole := wholeBashOutput(messageContentText(message), journal)
		if !whole {
			continue
		}
		counts := factory.ParseTestCounts(output)
		if counts == nil {
			continue
		}
		counts.Command = strings.TrimSpace(args.Command)
		if i, seen := at[counts.Command]; seen {
			out[i] = *counts
			continue
		}
		at[counts.Command] = len(out)
		out = append(out, *counts)
	}
	return out
}

// wholeBashOutput is a bash result's whole output and true, or false when the
// whole of it cannot be had.
func wholeBashOutput(text, journal string) (string, bool) {
	if cutTail.MatchString(text) {
		return "", false
	}
	mark := spillMark.FindStringSubmatchIndex(text)
	if mark == nil {
		return text, !strings.Contains(text, "[output truncated; full output: ")
	}
	path := text[mark[2]:mark[3]]
	if journal == "" || filepath.Clean(filepath.Dir(path)) != filepath.Clean(journal) || !strings.HasPrefix(filepath.Base(path), "action-") {
		return "", false
	}
	file, err := os.Open(path)
	if err != nil {
		return "", false
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, testReceiptSpillLimit+1))
	if err != nil || len(data) > testReceiptSpillLimit || !strings.HasPrefix(string(data), text[:mark[0]]) {
		return "", false
	}
	return string(data), true
}

// lastTestReceipts is the receipts of what child ran.
func lastTestReceipts(child *Agent) []factory.TestCounts {
	if child == nil {
		return nil
	}
	return testReceiptsOf(child.snapshot(), child.logDirectory())
}

// keepTestReceipts and testReceipts are how a node carries its last worker's
// test receipts. Whichever worker spoke last wins, as with [TaskNode.keepReceipts]:
// a later worker that ran no test leaves none, rather than lending an earlier
// worker's run to a tree that has since changed.
func (n *TaskNode) keepTestReceipts(tests []factory.TestCounts) {
	n.graph.mu.Lock()
	n.tests = tests
	n.graph.mu.Unlock()
}

func (n *TaskNode) testReceipts() []factory.TestCounts {
	if n == nil || n.graph == nil {
		return nil
	}
	n.graph.mu.Lock()
	defer n.graph.mu.Unlock()
	return append([]factory.TestCounts(nil), n.tests...)
}
