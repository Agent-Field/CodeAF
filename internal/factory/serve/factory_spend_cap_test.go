package serve

import (
	"net/http"
	"strconv"
	"testing"

	"github.com/Agent-Field/codeaf/internal/factory"
)

func TestFactoryPeriodCapsBlockStartsAtEitherLimit(t *testing.T) {
	o := newWSOrg(t, func(s *factory.Seam) { s.Launch = func(int) error { return nil } })
	item, err := o.st.Create(factory.Item{Title: "start", Repo: "acme/api", Assignee: "abir"})
	if err != nil {
		t.Fatal(err)
	}
	path := "/v1/jobs/" + strconv.Itoa(item.ID) + "/run"
	for _, policy := range []map[string]any{
		{"repo_daily_caps_usd": map[string]float64{"acme/api": 0}, "expect": map[string]any{}},
		{"repo_daily_caps_usd": nil, "weekly_limit_usd": 0, "expect": map[string]any{"repo_daily_caps_usd": map[string]float64{"acme/api": 0}}},
	} {
		o.do(t, "abir", "PATCH", "/v1/spending", -1, policy, http.StatusForbidden, nil)
		o.do(t, "owner", "PATCH", "/v1/spending", -1, policy, http.StatusOK, nil)
		o.do(t, "abir", "POST", path, -1, nil, http.StatusPaymentRequired, nil)
	}
}
