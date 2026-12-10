package session

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// TestRecoverUsageReplaysAPendingJournalUnderTheGenerationLock is the
// regression for the Windows engine-boot wedge of 2026-12-10: journal replay
// holds the exclusive generation lock and then appends through the identity
// cursor, whose reader lock deadlocked against that same lock on Windows
// (LockFileEx conflicts across handles in one process). Every `codeaf chat`
// launch with a pending journal hung in Rebuild -> RecoverUsage -> recover
// -> appendLocked forever, and the surface read the wedged daemon as an
// older engine that could not answer. The replay must complete, book the
// pending row exactly once, and leave the journal drained.
func TestRecoverUsageReplaysAPendingJournalUnderTheGenerationLock(t *testing.T) {
	path := filepath.Join(t.TempDir(), UsageLedgerName)
	line, err := json.Marshal(UsageLine{
		At: time.Now().UTC(), ID: "replay-one", Model: "m", Input: 100, Output: 10, USD: .001,
	})
	if err != nil {
		t.Fatal(err)
	}
	pending := path + usagePendingSuffix
	if err := os.WriteFile(pending, append(line, '\n'), 0o600); err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		RecoverUsage(path)
	}()
	select {
	case <-done:
	case <-time.After(20 * time.Second):
		t.Fatal("recovery did not return: replay under the generation lock deadlocked")
	}
	rows, err := ReadUsage(path, time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 || rows[0].ID != "replay-one" {
		raw, _ := os.ReadFile(path + usagePendingSuffix)
		ledger, _ := os.ReadFile(path)
		t.Fatalf("rows = %+v, want the single replayed row; pending now %q ledger %q", rows, raw, ledger)
	}
	if raw, err := os.ReadFile(pending); err == nil && len(raw) > 0 {
		if strings.Contains(string(raw), "replay-one") {
			t.Fatalf("pending journal still holds the replayed row: %q", raw)
		}
	}
	// A second recovery is a no-op: the row is booked once, never twice.
	RecoverUsage(path)
	rows, err = ReadUsage(path, time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 {
		t.Fatalf("after second recovery rows = %d, want 1", len(rows))
	}
}
