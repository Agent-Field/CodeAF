package serve

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
)

// WHAT THE WHOLE ORGANIZATION SPENDS IS READ BY ITS ADMINISTRATORS AND NOBODY
// ELSE, by one rule on every such read: the operator and a member named an
// administrator are answered, and an ordinary member is refused in words that
// name nothing, or is answered only their own rows. Reading is all the rule
// gives: a named administrator saves no limit and no cap.
func TestOrganizationWideSpendIsReadByItsAdministratorsAndNobodyElse(t *testing.T) {
	day := time.Date(2026, time.October, 3, 10, 0, 0, 0, time.UTC)
	o := newWSOrg(t, func(seam *factory.Seam) {
		seam.Load = func() (factory.Snapshot, error) {
			return factory.Snapshot{Repos: []factory.Repo{{Name: "acme/api"}}, Items: []factory.Item{
				{ID: 1, Repo: "acme/api", State: factory.StateShipped, Stream: &factory.Stream{Started: day, Spent: .5}},
				{ID: 2, Repo: "/home/someone/src/compass", State: factory.StateShipped, Stream: &factory.Stream{Started: day, Spent: .12}},
			}}, nil
		}
	})
	if _, err := o.st.SetPersonRole("abir", roleAdmin, "owner", time.Now()); err != nil {
		t.Fatal(err)
	}
	const admin, member = "abir", "mia"

	// The reports a member is refused outright.
	for _, path := range []string{
		"/v1/spend/repos?from=2026-10-01&to=2026-10-31", "/v1/spend/models?from=2026-10-01&to=2026-10-31",
		"/v1/myspace/totals", "/v1/org/monthly-cap", "/v1/org/limits",
	} {
		for _, who := range []string{"owner", admin} {
			if w := o.raw(t, who, http.MethodGet, path, nil); w.Code != http.StatusOK {
				t.Errorf("%s read GET %s = %d %s, want 200", who, path, w.Code, w.Body)
			}
		}
		w := o.raw(t, member, http.MethodGet, path, nil)
		if w.Code != http.StatusForbidden || errorOf(t, w.Body.Bytes()) != orgSpendReadersOnly {
			t.Errorf("a member's GET %s = %d %s, want 403 in the one sentence", path, w.Code, w.Body)
		}
		for _, leak := range []string{"compass", "/home/", "acme/api"} {
			if strings.Contains(w.Body.String(), leak) {
				t.Errorf("a member's refusal on %s names %q: %s", path, leak, w.Body)
			}
		}
	}
	var repos api.SpendByRepo
	o.do(t, admin, http.MethodGet, "/v1/spend/repos?from=2026-10-01&to=2026-10-31", -1, nil, http.StatusOK, &repos)
	if len(repos.Repos) != 2 || repos.TotalUSD != .62 {
		t.Fatalf("an administrator's report by repository = %+v, want both repositories", repos)
	}

	// The reads that keep rows by person: everyone's for an administrator, their own for a member.
	var all, own api.OrgSpendLedger
	o.do(t, admin, http.MethodGet, "/v1/org/spend/ledger", -1, nil, http.StatusOK, &all)
	o.do(t, member, http.MethodGet, "/v1/org/spend/ledger", -1, nil, http.StatusOK, &own)
	if !all.Everyone || own.Everyone {
		t.Fatalf("ledger everyone: administrator %v, member %v", all.Everyone, own.Everyone)
	}
	var adminRead, memberRead api.SpendingRead
	o.do(t, admin, http.MethodGet, "/v1/spending", -1, nil, http.StatusOK, &adminRead)
	o.do(t, member, http.MethodGet, "/v1/spending", -1, nil, http.StatusOK, &memberRead)
	if adminRead.WeekSpentUSD == nil || memberRead.WeekSpentUSD != nil {
		t.Fatalf("week_spent_usd: administrator %v, member %v", adminRead.WeekSpentUSD, memberRead.WeekSpentUSD)
	}

	// Saving stays the operator's.
	for path, body := range map[string]any{
		"/v1/org/monthly-cap": map[string]any{"limit_usd": 1},
		"/v1/myspace/limit":   api.MySpaceLimitPut{LimitUSD: 50},
	} {
		if w := o.raw(t, admin, http.MethodPut, path, body); w.Code != http.StatusForbidden {
			t.Errorf("a named administrator's PUT %s = %d %s, want 403", path, w.Code, w.Body)
		}
	}
	if w := o.raw(t, admin, http.MethodPatch, "/v1/spending", map[string]float64{"default_budget_usd": 20}); w.Code != http.StatusForbidden {
		t.Errorf("a named administrator's PATCH /v1/spending = %d %s, want 403", w.Code, w.Body)
	}
}
