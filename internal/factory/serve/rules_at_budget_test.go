package serve

import (
	"testing"

	"github.com/Agent-Field/codeaf/internal/factory"
)

// AT_BUDGET IS OPTIONAL ON A PUT: stop is saved, an omitted word keeps the
// factory's, "ask" and "" both say ask (the default, kept as none), and any
// other word is refused.
func TestFactoryRulesRouteKeepsAtBudgetUnlessItIsSent(t *testing.T) {
	f := peopleV2Setup(t, "team")
	lists := func(more map[string]any) map[string]any {
		body := map[string]any{"rules": []string{}, "ask_first": []string{}, "never": []string{}}
		for k, v := range more {
			body[k] = v
		}
		return body
	}
	var got factory.HouseRules
	f.request(t, "PUT", "/v1/rules", "operator-secret", lists(map[string]any{"at_budget": "stop"}), 200, &got)
	if got.AtBudget != factory.AtBudgetStop || got.Empty() {
		t.Fatalf("saved at_budget %q", got.AtBudget)
	}
	f.request(t, "PUT", "/v1/rules", "operator-secret", lists(map[string]any{"rules": []string{"x"}}), 200, &got)
	if got.AtBudget != factory.AtBudgetStop {
		t.Fatalf("an omitted at_budget changed the word: %#v", got)
	}
	// A fresh answer: "ask" is kept as none, so the reply omits at_budget
	// and decoding into the earlier answer would keep its stale word.
	got = factory.HouseRules{}
	f.request(t, "PUT", "/v1/rules", "operator-secret", lists(map[string]any{"at_budget": "ask"}), 200, &got)
	if got.AtBudget != "" {
		t.Fatalf("ask kept %q", got.AtBudget)
	}
	f.request(t, "PUT", "/v1/rules", "operator-secret", lists(map[string]any{"at_budget": "spend"}), 422, nil)
}
