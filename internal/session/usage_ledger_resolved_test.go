package session

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/provider"
)

// A ROW NAMES THE MODEL THAT SERVED IT AND KEEPS THE ALIAS IT ASKED FOR. A
// floating alias resolves on the router's side, per request, so the alias alone
// cannot say which model did the work; the answer can.
func TestALedgerRowNamesTheResolvedModelAndKeepsTheAlias(t *testing.T) {
	const alias, resolved = "~deepseek/deepseek-v4-flash-latest", "deepseek/deepseek-v4-flash-0731"
	ledger := filepath.Join(t.TempDir(), UsageLedgerName)
	agent, _ := ledgerAgent(t, ledger)

	var turn Usage
	agent.addUsage(&turn, billedCall(resolved, 900, 120, 0.31), alias, "", laneFacts{}, provider.BillingFact{})
	agent.addUsageAs(billedCall(resolved, 100, 20, 0.01), alias, 1, "title", true, false)
	agent.addUsageAs(billedCall("", 100, 20, 0.01), alias, 1, "title", true, false)
	agent.addUsage(&turn, billedCall("vendor/plain", 10, 2, 0.01), "vendor/plain", "", laneFacts{}, provider.BillingFact{})
	FlushUsage()

	lines, err := ReadUsage(ledger, time.Time{})
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	want := [][2]string{{resolved, alias}, {resolved, alias}, {alias, ""}, {"vendor/plain", ""}}
	if len(lines) != len(want) {
		t.Fatalf("got %d rows, want %d: %+v", len(lines), len(want), lines)
	}
	for i, line := range lines {
		if line.Model != want[i][0] || line.ModelRequested != want[i][1] {
			t.Fatalf("row %d names model %q requested %q, want %q and %q", i, line.Model, line.ModelRequested, want[i][0], want[i][1])
		}
	}
}
