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
