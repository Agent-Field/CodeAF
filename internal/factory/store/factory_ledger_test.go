package store

import (
	"database/sql"
	"math"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
)

// The Factory ledger is its own table: a Factory call never shows in the chat
// spend table, and a chat charge never shows in the Factory ledger.
func TestFactoryLedgerIsSeparateFromChatSpend(t *testing.T) {
	st, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.AddSpend("ws_a", Spend{At: "2026-12-01T10:00:00Z", By: "abir", USD: 1, Chat: "hosted:one", Key: "chat-1"}); err != nil {
		t.Fatal(err)
	}
	call := FactoryCall{At: "2026-12-01T10:00:01Z", Job: 7, Step: "build", Repo: "acme/api", Role: "worker",
		Model: "deepseek/deepseek-v4.1-flash", StartedBy: "abir", Team: "core", QuoteUSD: 0.02, CostUSD: 0.5,
		GenerationID: "gen-1", Key: "fc-1"}
	for range 2 { // the same key twice is kept once
		if err := st.AddFactoryCall(call); err != nil {
			t.Fatal(err)
		}
	}
	by, err := st.WorkstreamSpendSince("2026-12-01T00:00:00Z")
	if err != nil {
		t.Fatal(err)
	}
	if by["ws_a"] != 1 || len(by) != 1 {
		t.Fatalf("chat spend = %v, want only the chat's dollar", by)
	}
	job, err := st.FactoryJobSpend(7)
	if err != nil {
		t.Fatal(err)
	}
	if job.Calls != 1 || math.Abs(job.USD-0.5) > 1e-12 || math.Abs(job.QuoteUSD-0.02) > 1e-12 || job.OverQuote != 1 {
		t.Fatalf("job 7 = %+v, want one call of $0.50 against a $0.02 quote, flagged", job)
	}
}

func TestFactoryTotalsRollUp(t *testing.T) {
	st, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for i, c := range []FactoryCall{
		{At: "2026-11-20T00:00:00Z", Job: 1, Repo: "acme/api", StartedBy: "abir", Team: "core", CostUSD: 4},
		{At: "2026-12-01T00:00:00Z", Job: 1, Repo: "acme/api", StartedBy: "abir", Team: "core", CostUSD: 1, QuoteUSD: 2},
		{At: "2026-12-02T00:00:00Z", Job: 2, Repo: "acme/web", StartedBy: "bea", Team: "core", CostUSD: 3, QuoteUSD: 1},
		{At: "2026-12-02T00:00:00Z", Job: 3, Repo: "acme/web", StartedBy: "bea", Team: "", CostUSD: 0.5},
	} {
		c.Key = string(rune('a' + i))
		if err := st.AddFactoryCall(c); err != nil {
			t.Fatal(err)
		}
	}
	got := func(by FactoryGroup, startedBy string) map[string]FactoryTotal {
		rows, err := st.FactoryTotals("2026-12-01T00:00:00Z", by, startedBy)
		if err != nil {
			t.Fatal(err)
		}
		out := map[string]FactoryTotal{}
		for _, r := range rows {
			out[r.Key] = r
		}
		return out
	}
	if repos := got(FactoryByRepo, ""); repos["acme/api"].USD != 1 || repos["acme/web"].USD != 3.5 {
		t.Fatalf("by repo = %+v", repos)
	}
	if teams := got(FactoryByTeam, ""); teams["core"].USD != 4 || teams[""].USD != 0.5 {
		t.Fatalf("by team = %+v", teams)
	}
	if people := got(FactoryByPerson, "bea"); len(people) != 1 || people["bea"].USD != 3.5 || people["bea"].OverQuote != 1 {
		t.Fatalf("bea's own = %+v", people)
	}
	rows, _ := st.FactoryTotals("2026-12-01T00:00:00Z", FactoryByJob, "")
	if len(rows) != 3 || rows[0].Key != "2" {
		t.Fatalf("by job = %+v, want job 2 first (the top spender)", rows)
	}
	if spent, err := st.FactorySpendSince("2026-12-01T00:00:00Z", FactoryByRepo, "acme/web"); err != nil || spent != 3.5 {
		t.Fatalf("acme/web this month = %g, %v", spent, err)
	}
}

// A call with no job (job 0) rolls up under the empty key, the wire's "No job",
// never under a bare "0".
func TestFactoryTotalsByJobKeysNoJobAsEmpty(t *testing.T) {
	st, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for i, c := range []FactoryCall{
		{At: "2026-12-02T00:00:00Z", Job: 0, CostUSD: 0.0048},
		{At: "2026-12-02T00:00:00Z", Job: 4, Repo: "acme/web", CostUSD: 1},
	} {
		c.Key = string(rune('a' + i))
		if err := st.AddFactoryCall(c); err != nil {
			t.Fatal(err)
		}
	}
	rows, err := st.FactoryTotals("2026-12-01T00:00:00Z", FactoryByJob, "")
	if err != nil {
		t.Fatal(err)
	}
	keys := map[string]float64{}
	for _, r := range rows {
		keys[r.Key] = r.USD
	}
	if len(keys) != 2 || keys["4"] != 1 || keys[""] != 0.0048 {
		t.Fatalf("by job keys = %v, want job 4 and the empty no-job key", keys)
	}
}

// One read answers every job's current spend: a service's call is checked against
// all its live builds at once, and a job with no calls is simply absent.
func TestFactoryRunSpendsReadsEveryJobAtOnce(t *testing.T) {
	st, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for i, c := range []FactoryCall{
		{At: "2026-11-20T00:00:00Z", Job: 1, CostUSD: 4},
		{At: "2026-12-01T00:00:00Z", Job: 1, CostUSD: 1},
		{At: "2026-12-02T00:00:00Z", Job: 2, CostUSD: 8},
		{At: "2026-12-02T00:00:00Z", Job: 2, Run: 1, CostUSD: 3},
		{At: "2026-12-03T00:00:00Z", Job: 9, CostUSD: 7},
	} {
		c.Key = "fs-" + strconv.Itoa(i)
		if err := st.AddFactoryCall(c); err != nil {
			t.Fatal(err)
		}
	}
	got, err := st.FactoryRunSpends(map[int]int{1: 0, 2: 1, 3: 0})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[1] != 5 || got[2] != 3 {
		t.Fatalf("spends = %v, want job 1 at $5 and job 2 at $3, and nothing for job 3 or job 9", got)
	}
	if none, err := st.FactoryRunSpends(nil); err != nil || len(none) != 0 {
		t.Fatalf("no jobs = %v, %v", none, err)
	}
}

func TestRetryFirstApprovalCountsPreUpgradeSpending(t *testing.T) {
	for _, reported := range []float64{0, .3} {
		st, err := Open(t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		it, err := st.Create(factory.Item{Title: "upgrade", Repo: "acme/api", Cap: 1, SpentBefore: .6,
			Stream: &factory.Stream{Spent: reported}, ReportReceipts: []factory.WorkerReportReceipt{{Lease: "first", Handle: factory.ServerRunnerHandle, AdditionalCost: reported}}})
		if err != nil {
			t.Fatal(err)
		}
		legacyFactoryLedger(t, st, `INSERT INTO factory_spend(at, job, service, usd) VALUES ('2026-12-01', ?, 'runner', .3)`, it.ID)
		billed, jobOnly, err := st.FactoryRunSpend(it.ID, 0)
		if err != nil {
			t.Fatal(err)
		}
		if spent := factory.HostedSpent(it, billed, jobOnly); math.Abs(spent-.9) > 1e-9 || spent+.4 <= it.Cap {
			t.Errorf("reported $%.2f: first approval sees $%.2f spent, want $0.90", reported, spent)
		}
	}
}

func legacyFactoryLedger(t *testing.T, st *Store, insert string, args ...any) {
	t.Helper()
	db, err := sql.Open("sqlite", filepath.Join(st.Root(), WorkstreamsDB))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err = db.Exec(factoryLedgerSchema+`
		ALTER TABLE factory_spend DROP COLUMN run;
		ALTER TABLE factory_spend DROP COLUMN job_only;
		`+insert, args...); err != nil {
		t.Fatal(err)
	}
}

func TestRetryUpgradeKeepsBringBackBoundary(t *testing.T) {
	for _, keepActivity := range []bool{true, false} {
		st, err := Open(t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		restored := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
		job := factory.Item{Title: "restored", Repo: "acme/api", Cap: 1, SpentCleared: .8,
			ReportReceipts: []factory.WorkerReportReceipt{{Handle: factory.ServerRunnerHandle, Cleared: true,
				Archived: true, At: restored.Add(-time.Minute), AdditionalCost: .8}}}
		if keepActivity {
			// This bill arrived after the final worker report.
			job.ReportReceipts[0].At = restored.Add(-3 * time.Minute)
			job.Note(restored, "Brought back to Backlog; earlier run cleared")
		}
		it, err := st.Create(job)
		if err != nil {
			t.Fatal(err)
		}
		legacyFactoryLedger(t, st, `INSERT INTO factory_spend(at, job, service, usd) VALUES
			('2026-12-01T11:58:00Z', ?, 'runner', .8), ('2026-12-01T12:00:00.1Z', ?, 'runner', .1)`, it.ID, it.ID)
		billed, jobOnly, err := st.FactoryRunSpend(it.ID, it.MeterRun)
		if err != nil || factory.HostedSpent(it, billed, jobOnly) != .1 {
			t.Errorf("activity=%t: restored bills = %g, job only = %g, %v", keepActivity, billed, jobOnly, err)
		}
		if total, err := st.FactoryJobSpend(it.ID); err != nil || total.USD != .9 {
			t.Errorf("whole ledger = %+v, %v", total, err)
		}
	}
}
