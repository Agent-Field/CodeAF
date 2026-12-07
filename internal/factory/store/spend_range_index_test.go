package store

import (
	"database/sql"
	"math"
	"strings"
	"testing"
	"time"
)

func explainQueryPlan(t *testing.T, db *sql.DB, query string, args ...any) string {
	t.Helper()
	rows, err := db.Query("EXPLAIN QUERY PLAN "+query, args...)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var lines []string
	for rows.Next() {
		var id, parent, unused int
		var detail string
		if err := rows.Scan(&id, &parent, &unused, &detail); err != nil {
			t.Fatal(err)
		}
		lines = append(lines, detail)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return strings.Join(lines, " / ")
}

// Spend values are REAL and may have fractional cents. A different traversal
// order must not change the total returned by the store.
func TestSpendRangeIndexChangesExactReceiptTotals(t *testing.T) {
	st := open(t)
	db, err := st.wsDB(true)
	if err != nil {
		t.Fatal(err)
	}
	tx, err := db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	for i := range 120 {
		at := time.Date(2025, time.Month(i/12+1), i%12+1, 0, 0, 0, 0, time.UTC).Format(time.RFC3339)
		if _, err := tx.Exec(`INSERT INTO spend (ws, at, by, usd) VALUES ('old', ?, 'owner', 1.00)`, at); err != nil {
			t.Fatal(err)
		}
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	for _, row := range []struct {
		ws, at string
		usd    float64
	}{
		{"one", "2026-02-01T00:00:00Z", 0.25},
		{"one", "2026-02-28T23:59:59.999Z", 0.10},
		{"two", "2026-02-20T00:00:00Z", 0.05},
		{"fractional", "2026-03-01T00:00:00Z", 0x1p-145},
		{"fractional", "2026-03-03T00:00:00Z", 0x1p-53},
		{"fractional", "2026-03-04T00:00:00Z", 1},
		{"fractional", "2026-03-02T00:00:00Z", 0x1p-106},
	} {
		if _, err := st.AddSpend(row.ws, Spend{At: row.at, By: "owner", USD: row.usd}); err != nil {
			t.Fatal(err)
		}
	}
	queries := []struct {
		name, sql, before, withCandidate string
		args                             []any
	}{
		{"range", workstreamSpendSinceSQL, "SCAN spend USING INDEX spend_ws", "SCAN spend USING INDEX spend_ws", []any{"2026-03"}},
		{"all month", workstreamMonthSpendSQL, "SCAN spend", "SEARCH spend USING COVERING INDEX spend_at_ws_usd", []any{"2026-03", "2026-04"}},
		{"project month", projectMonthSpendSQL, "SEARCH spend USING INDEX spend_ws", "SEARCH spend USING INDEX spend_ws", []any{"fractional", "2026-03", "2026-04"}},
	}
	checkPlans := func(withCandidate bool) {
		for _, q := range queries {
			want := q.before
			if withCandidate {
				want = q.withCandidate
			}
			got := explainQueryPlan(t, db, q.sql, q.args...)
			t.Logf("candidate=%t %s: %s", withCandidate, q.name, got)
			if !strings.Contains(got, want) || strings.HasPrefix(want, "SEARCH") && strings.Contains(got, "SCAN spend") {
				t.Errorf("%s plan = %q, want %q", q.name, got, want)
			}
		}
	}

	// These local times are both February dates. The second is March in UTC.
	zone := time.FixedZone("fixture", -5*60*60)
	feb := time.Date(2026, time.February, 28, 18, 0, 0, 0, zone)
	mar := feb.Add(2 * time.Hour)
	checkCents := func() {
		if got, err := st.WorkstreamMonthSpend(feb); err != nil || got != 0.40 {
			t.Errorf("February organization spend = %.17g, %v", got, err)
		}
		if got, err := st.ProjectMonthSpend("one", feb); err != nil || got != 0.35 {
			t.Errorf("February project spend = %.17g, %v", got, err)
		}
		if got, err := st.ProjectMonthSpend("one", mar); err != nil || got != 0 {
			t.Errorf("March project spend = %.17g, %v", got, err)
		}
	}
	checkFractional := func(want float64) {
		if got, err := st.WorkstreamSpendSince("2026-03"); err != nil || len(got) != 1 || got["fractional"] != 1 {
			t.Errorf("March range spend = %v, %v, want 1", got, err)
		}
		if got, err := st.WorkstreamMonthSpend(mar); err != nil || got != want {
			t.Errorf("March organization spend = %.17g, %v, want %.17g", got, err, want)
		}
		if got, err := st.ProjectMonthSpend("fractional", mar); err != nil || got != 1 {
			t.Errorf("March project spend = %.17g, %v, want 1", got, err)
		}
	}
	checkPlans(false)
	checkCents()
	checkFractional(1)
	// Try the index on this disposable ledger and keep its exact-result proof
	// beside the query plans. The candidate changes which sum SQLite returns.
	if _, err := db.Exec(`CREATE INDEX IF NOT EXISTS spend_at_ws_usd ON spend (at, ws, usd)`); err != nil {
		t.Fatal(err)
	}
	checkPlans(true)
	checkCents()
	checkFractional(math.Nextafter(1, 2))
}
