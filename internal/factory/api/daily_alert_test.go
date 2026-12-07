package api

import (
	"encoding/json"
	"testing"

	"github.com/Agent-Field/codeaf/internal/factory"
)

// "TELL ME AT 80%" IS A SHARE OF A REPOSITORY'S DAILY CAP. The operator keeps
// a percentage, 1 to 99, beside a repository's daily cap; a repository with no
// cap has nothing to share, null clears every alert, and changing an alert is
// a limit change that needs expect.
func TestADailyAlertIsAShareOfARepositorysCap(t *testing.T) {
	capped := factory.Spending{RepoDailyCapsUSD: map[string]float64{"acme/api": 20}}
	patch := SpendingPatch{RepoDailyAlertPct: json.RawMessage(`{"acme/api": 80}`)}
	if !patch.ChangesPeriodCaps() {
		t.Fatal("an alert change did not count as a limit change")
	}
	next, err := patch.Apply(capped)
	if err != nil || next.RepoDailyAlertPct["acme/api"] != 80 || next.Check() != nil {
		t.Fatalf("kept %+v, %v, check %v", next.RepoDailyAlertPct, err, next.Check())
	}
	if next.SamePeriodCaps(capped) {
		t.Fatal("an alert change read as the same limits")
	}
	for _, bad := range []string{`{"acme/api": 0}`, `{"acme/api": 100}`, `{"acme/web": 80}`} {
		got, err := SpendingPatch{RepoDailyAlertPct: json.RawMessage(bad)}.Apply(capped)
		if err == nil && got.Check() == nil && got.AlertsCapped() == nil {
			t.Fatalf("%s was kept", bad)
		}
	}
	uncapped, err := SpendingPatch{RepoDailyCapsUSD: json.RawMessage(`{}`)}.Apply(next)
	if err != nil || len(uncapped.RepoDailyAlertPct) != 0 {
		t.Fatalf("a cap taken away left its alert: %+v, %v", uncapped.RepoDailyAlertPct, err)
	}
	cleared, err := SpendingPatch{RepoDailyAlertPct: json.RawMessage(`null`)}.Apply(next)
	if err != nil || len(cleared.RepoDailyAlertPct) != 0 {
		t.Fatalf("null kept %+v, %v", cleared.RepoDailyAlertPct, err)
	}
}
