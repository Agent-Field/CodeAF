package session

import (
	"context"
	"path/filepath"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
)

// RETRY WORKS ON A RUN ROW THE PERSON CAN SEE. A run that was stopped before
// it started (the day's limit, or Stop) is a persisted row, not a node of
// this session's tree, and Retry on it answered "no task 1 in this session".
// It now starts the same work again, under the row's title and its own
// instructions, as a fresh run with its own number; the stopped row stays
// what it was.
func TestRetryOnAStoppedRunRowStartsItsWorkAgain(t *testing.T) {
	littleMemoryHost(t)
	t.Setenv("CODEAF_TASK_BELT", "bash")
	double := newBeltRunDouble("done")
	registerBeltRunEngine(t, double)
	dir := t.TempDir()
	agent, _ := newTestAgent(t, &scriptedCompleter{}, func(cfg *Config) {
		cfg.Workspace = newTestRepo(t)
		cfg.Place = Place{Dir: dir}
		cfg.SessionFile = filepath.Join(dir, placeTranscript)
		cfg.AskConsent = false
		cfg.TaskMaxLoad = 0
		cfg.TaskMinFreeMB = 1 << 40
	})
	stop := func(id uint64) {
		t.Helper()
		if _, err := agent.Cancel(CancelTask + ":" + strconv.FormatUint(id, 10)); err != nil {
			t.Fatal(err)
		}
		beltRunWaitFor(t, "the stopped run", func() bool {
			agent.beltMu.Lock()
			defer agent.beltMu.Unlock()
			return agent.beltRun == nil
		})
	}
	const brief = "Write verified.txt with W04 verified. Confirm the file contains that line."
	first, title, _, err := agent.StartTask(context.Background(), brief, false)
	if err != nil {
		t.Fatal(err)
	}
	beltRunWaitFor(t, "the held row", func() bool {
		rows := agent.graph().runRows(first)
		return len(rows) == 1 && rows[0].State == TaskQueued
	})
	stop(first)
	id := strconv.FormatUint(first, 10)
	stopped, found, err := agent.AppTask(id)
	if err != nil || !found || stopped.State != "stopped" || !stopped.Retryable {
		t.Fatalf("stopped row = %+v found %v err %v, want a retryable stopped row", stopped, found, err)
	}
	if err := agent.AppTaskAction(AppTaskIntent{ID: id, Action: "retry"}); err != nil {
		t.Fatalf("Retry on a stopped run row: %v", err)
	}
	var again AppTaskView
	beltRunWaitFor(t, "the retried run", func() bool {
		rows, err := agent.AppTasks()
		if err != nil {
			return false
		}
		for _, row := range rows {
			if row.ID != id && row.Title == title && row.State == "waiting" {
				again = row
				return true
			}
		}
		return false
	})
	if again.Brief != brief {
		t.Fatalf("the retry runs %q, want the stopped task's own instructions %q", again.Brief, brief)
	}
	if kept, _, _ := agent.AppTask(id); kept.State != "stopped" || kept.Retryable {
		t.Fatalf("the retried row = state %q retryable %v, want it kept as it ended and no longer offering Retry", kept.State, kept.Retryable)
	}
	if err := agent.AppTaskAction(AppTaskIntent{ID: id, Action: "retry"}); err == nil {
		t.Fatal("a second Retry on the same stopped row started its work twice")
	}
	next, _ := strconv.ParseUint(again.ID, 10, 64)
	stop(next)
	if err := agent.AppTaskAction(AppTaskIntent{ID: again.ID, Action: "retry"}); err != nil {
		t.Fatalf("a second Retry: %v", err)
	}
}

// RETRY STARTS A RUN ROW'S WORK ONCE, however many presses race. A press reads
// the row, and a second press holding a copy read before the first press
// marked the row retried must not start the work a second time: the row is
// read again under the retry's guard. Concurrent presses leave one new run.
func TestConcurrentRetriesOnARunRowStartOneRun(t *testing.T) {
	littleMemoryHost(t)
	t.Setenv("CODEAF_TASK_BELT", "bash")
	double := newBeltRunDouble("done")
	registerBeltRunEngine(t, double)
	dir := t.TempDir()
	agent, _ := newTestAgent(t, &scriptedCompleter{}, func(cfg *Config) {
		cfg.Workspace = newTestRepo(t)
		cfg.Place = Place{Dir: dir}
		cfg.SessionFile = filepath.Join(dir, placeTranscript)
		cfg.AskConsent = false
		cfg.TaskMaxLoad = 0
		cfg.TaskMinFreeMB = 1 << 40
	})
	first, title, _, err := agent.StartTask(context.Background(), "Write once.txt with one line. Confirm the file has it.", false)
	if err != nil {
		t.Fatal(err)
	}
	beltRunWaitFor(t, "the held row", func() bool {
		rows := agent.graph().runRows(first)
		return len(rows) == 1 && rows[0].State == TaskQueued
	})
	if _, err := agent.Cancel(CancelTask + ":" + strconv.FormatUint(first, 10)); err != nil {
		t.Fatal(err)
	}
	beltRunWaitFor(t, "the stopped run", func() bool {
		agent.beltMu.Lock()
		defer agent.beltMu.Unlock()
		return agent.beltRun == nil
	})
	stale, ok := agent.appRunRow(first)
	if !ok {
		t.Fatal("no stopped row")
	}
	var wg sync.WaitGroup
	var started atomic.Int32
	for range 4 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if agent.RetryTask(first) == nil {
				started.Add(1)
			}
		}()
	}
	wg.Wait()
	if err := agent.retryRunRow(stale); err == nil {
		started.Add(1)
	}
	if n := started.Load(); n != 1 {
		t.Fatalf("%d retries started the stopped row's work; want exactly one", n)
	}
	rows, err := agent.AppTasks()
	if err != nil {
		t.Fatal(err)
	}
	successors := 0
	for _, row := range rows {
		if row.ID != strconv.FormatUint(first, 10) && row.Title == title {
			successors++
		}
	}
	if successors != 1 {
		t.Fatalf("%d new runs carry the stopped row's work; want one: %+v", successors, rows)
	}
}
