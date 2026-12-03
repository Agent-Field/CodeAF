package acl

import (
	"encoding/json"
	"math"
	"strings"
	"testing"
)

// The Factory's limits are optional: a default policy says nothing about them,
// a repo's or team's monthly cap is found case aside, and a limit that is not a
// sane number of dollars is refused.
func TestFactoryLimitsDefaultsLookupAndValidation(t *testing.T) {
	p := DefaultPolicy()
	data, _ := json.Marshal(p)
	if strings.Contains(string(data), `"factory"`) {
		t.Fatalf("default policy includes factory limits: %s", data)
	}
	p.Factory = FactoryLimits{JobBudgetUSD: 2, MonthlyCapUSD: 100,
		RepoMonthlyCapUSD: map[string]float64{"Acme/API": 20}, TeamMonthlyCapUSD: map[string]float64{"core": 50}}
	if err := p.Validate(Policy{}, nil); err != nil {
		t.Fatal(err)
	}
	if got := p.Factory.RepoCap("acme/api"); got != 20 {
		t.Fatalf("repo cap = %g, want 20", got)
	}
	if got := p.Factory.TeamCap("CORE"); got != 50 {
		t.Fatalf("team cap = %g, want 50", got)
	}
	if got := p.Factory.RepoCap("acme/web"); got != 0 {
		t.Fatalf("an unnamed repo has cap %g, want none", got)
	}
	for _, bad := range []FactoryLimits{
		{JobBudgetUSD: -1}, {MonthlyCapUSD: math.NaN()}, {RepoMonthlyCapUSD: map[string]float64{"a/b": 2_000_000}},
		{TeamMonthlyCapUSD: map[string]float64{"": 5}},
	} {
		p.Factory = bad
		if err := p.Validate(Policy{}, nil); err == nil {
			t.Fatalf("limits %+v were accepted", bad)
		}
	}
}
