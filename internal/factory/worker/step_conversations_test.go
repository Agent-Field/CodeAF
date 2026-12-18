package worker

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
	"github.com/Agent-Field/codeaf/internal/factory/run"
	"github.com/Agent-Field/codeaf/internal/factory/store"
)

// A FINISHED ROUND'S CONVERSATION IS OWED ONLY TO A FACTORY THAT ADMITS IT, at
// most two a report, and once acknowledged it is not owed again. A round whose
// chat is not on this machine has nothing to send.
func TestOwedConversationsAreBoundedAdmittedAndSentOnce(t *testing.T) {
	dir := t.TempDir()
	chat := func(name, said string) string {
		path := filepath.Join(dir, name+".jsonl")
		body := strings.Join([]string{
			`{"type":"session","version":1,"id":"s","cwd":"/tmp","model":"test/model","timestamp":"2026-10-11T12:00:00Z"}`,
			`{"type":"message","role":"user","content":"` + said + `","timestamp":"2026-10-11T12:00:01Z"}`,
		}, "\n") + "\n"
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	cur := factory.Item{ID: 3, Stages: []factory.Stage{{Name: "build"}, {Name: "review"}}, Stream: &factory.Stream{Phases: []factory.Phase{
		{Name: "build", Round: 3, Rounds: []factory.RoundLine{{Round: 1, Chat: chat("b1", "first")}, {Round: 2, Chat: chat("b2", "second")}}},
		{Name: "review", Round: 1, Rounds: []factory.RoundLine{{Round: 1, Chat: filepath.Join(dir, "elsewhere.jsonl")}, {Round: 2, Chat: chat("r2", "third")}}},
	}}}

	older := &job{}
	if got, _, _ := older.owedConversations(cur); got != nil {
		t.Fatalf("an older factory is owed conversations: %+v", got)
	}

	j := &job{admits: api.ReportAdmits{StepConversations: true}}
	got, keys, more := j.owedConversations(cur)
	if len(got) != 2 || !more || got[0].Step != "build" || got[0].Round != 1 || got[1].Round != 2 || got[0].Entries[0].Text != "first" {
		t.Fatalf("first report: %+v more=%v", got, more)
	}
	// The report carrying them is acknowledged.
	for _, k := range keys {
		j.conversed[k] = true
	}
	got, _, more = j.owedConversations(cur)
	if len(got) != 1 || more || got[0].Step != "review" || got[0].Round != 2 {
		t.Fatalf("second report: %+v more=%v", got, more)
	}

	held := &job{admits: api.ReportAdmits{StepConversations: true}, threadOnly: true}
	if got, _, _ := held.owedConversations(cur); got != nil {
		t.Fatalf("a thread-only lease is owed conversations: %+v", got)
	}
}

// A STEP MESSAGE THE RUNNER WAS HANDED BECOMES A RECEIPT ONCE, sent only to a
// factory that admits it and forgotten when acknowledged. A job this runner
// does not run says the step was not running.
func TestStepMessageReceiptsAreKeptOnceAndSettled(t *testing.T) {
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	runner := run.New(run.Options{Store: st})
	j := &job{id: 1, o: Options{Runner: runner, Mirror: st}, admits: api.ReportAdmits{StepMessages: true}}
	if err := j.stepMessage("m1", "write", "use the new loader", 1); err != nil {
		t.Fatal(err)
	}
	got := j.owedStepReceipts()
	if len(got) != 1 || got[0].ID != "m1" || got[0].State != factory.StepMessageUndelivered || got[0].Why == "" {
		t.Fatalf("receipt: %+v", got)
	}
	// Handed again before the report landed: still one receipt.
	if err := j.stepMessage("m1", "write", "use the new loader", 1); err != nil || len(j.owedStepReceipts()) != 1 {
		t.Fatalf("a second hand-over: %v %+v", err, j.owedStepReceipts())
	}
	j.settleStepReceipts([]string{"m1"})
	if len(j.owedStepReceipts()) != 0 {
		t.Fatal("an acknowledged receipt is still owed")
	}
	if err := j.stepMessage("m1", "write", "use the new loader", 1); err != nil || len(j.owedStepReceipts()) != 0 {
		t.Fatal("a settled message was handed to the runner again")
	}
	older := &job{id: 1, o: Options{Runner: runner, Mirror: st}}
	if err := older.stepMessage("m2", "write", "hi", 0); err != nil || len(older.owedStepReceipts()) != 0 {
		t.Fatal("an older factory's job kept a receipt")
	}
}
