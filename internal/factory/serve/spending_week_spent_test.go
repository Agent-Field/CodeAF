package serve

import (
	"net/http"
	"testing"

	"github.com/Agent-Field/codeaf/internal/factory/api"
)

// The operator's spending read carries the week's job spend as the weekly
// limit counts it; a member's read never does.
func TestSpendingReadWeekSpentIsOperatorOnly(t *testing.T) {
	o := newWSOrg(t)
	var owner api.SpendingRead
	o.do(t, "owner", "GET", "/v1/spending", -1, nil, http.StatusOK, &owner)
	if owner.WeekSpentUSD == nil || *owner.WeekSpentUSD != 0 {
		t.Fatalf("operator week_spent_usd = %v", owner.WeekSpentUSD)
	}
	var member api.SpendingRead
	o.do(t, "abir", "GET", "/v1/spending", -1, nil, http.StatusOK, &member)
	if member.WeekSpentUSD != nil {
		t.Fatalf("a member read the organization's week: %v", *member.WeekSpentUSD)
	}
}
