package main

import (
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/appwire"
)

// A role's spend counts only its chats' rows.
func TestRoleSpendCountsOnlyTheRolesChats(t *testing.T) {
	zone := time.FixedZone("EDT", -4*3600)
	ledgerAt(t, zone, appLedgerFixture(zone), "")
	query, err := appLedgerQuery(appwire.SpendLedgerFilter{From: "2026-10-14", To: "2026-10-15"})
	if err != nil {
		t.Fatal(err)
	}
	out, err := roleSpendOver(query, map[string]bool{"conv0000000000002": true})
	if err != nil {
		t.Fatal(err)
	}
	if out.Chats != 1 || out.Records != 8000 || out.TokensIn != 8000 || out.CostUSD == nil {
		t.Fatalf("spend = %+v", out)
	}
	none, _ := roleSpendOver(query, map[string]bool{"nobody": true})
	if none.Chats != 0 || none.Records != 0 || none.CostUSD != nil {
		t.Fatalf("an unrelated role spent: %+v", none)
	}
}

// A role's spend today is its chats' priced spend on the local day only, and
// a positive role day budget is required.
func TestRoleSpentTodayIsTheLocalDay(t *testing.T) {
	zone := time.FixedZone("EDT", -4*3600)
	ledgerAt(t, zone, appLedgerFixture(zone), "")
	day1, err := roleSpentToday(map[string]bool{"conv0000000000001": true}, time.Date(2026, 10, 14, 12, 0, 0, 0, zone))
	if err != nil || day1 <= 0 {
		t.Fatalf("today = %v (%v)", day1, err)
	}
	none, _ := roleSpentToday(map[string]bool{"conv0000000000001": true}, time.Date(2026, 10, 20, 12, 0, 0, 0, zone))
	if none != 0 {
		t.Fatalf("a day with no spend = %v", none)
	}
	zero := 0.0
	if (appwire.RoleSetup{DayBudgetUSD: &zero}).Check() == nil {
		t.Fatal("a zero day budget passed")
	}
}
