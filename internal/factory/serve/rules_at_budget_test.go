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

// SAVING AT_BUDGET STOP SETTLES THE JOBS ALREADY ASKING: a job parked on the
// cap question is stopped in the same request, the reply counts it as
// stopped_jobs, and a save that does not change the word to stop settles
// nothing and carries no count.
func TestFactoryRulesStopSettlesJobsAlreadyOnTheCapQuestion(t *testing.T) {
	f := peopleV2Setup(t, "team")
	it, err := f.st.Create(factory.Item{Repo: "acme/api", Title: "over", State: factory.StateNeedsYou, Cap: 1, Assignee: "sam",
		QKind: "cap", Question: "budget of $1 reached · job total $1.50 · raise it to $2, or stop?", Stream: &factory.Stream{Spent: 1.5}})
	if err != nil {
		t.Fatal(err)
	}
	body := map[string]any{"rules": []string{}, "ask_first": []string{}, "never": []string{}, "at_budget": "stop"}
	var got struct {
		factory.KeptRules
		StoppedJobs *int `json:"stopped_jobs"`
	}
	f.request(t, "PUT", "/v1/rules", "operator-secret", body, 200, &got)
	if got.AtBudget != factory.AtBudgetStop || got.StoppedJobs == nil || *got.StoppedJobs != 1 {
		t.Fatalf("reply %+v stopped_jobs %v", got.KeptRules, got.StoppedJobs)
	}
	saved, err := f.st.Get(it.ID)
	if err != nil {
		t.Fatal(err)
	}
	if saved.QKind == "cap" || saved.Asking != nil || saved.State != factory.StateNew || !factory.StoppedByPerson(saved) {
		t.Fatalf("job after settle: state %q kind %q", saved.State, saved.QKind)
	}
	got.StoppedJobs = nil
	f.request(t, "PUT", "/v1/rules", "operator-secret", body, 200, &got)
	if got.StoppedJobs != nil {
		t.Fatalf("a save that kept stop counted %d", *got.StoppedJobs)
	}
}
