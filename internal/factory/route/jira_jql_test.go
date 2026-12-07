package route

import (
	"testing"

	"github.com/Agent-Field/codeaf/internal/factory"
)

// "Jira · tickets this query finds" is a rule that holds for a Jira ticket
// the factory's Jira read found with the rule's JQL. The read records it on
// the job (JiraJQLMatched), so the rule decides on the job alone. A ticket's
// own labels can never say it matched, a job from anywhere else never
// matches, and the query's spacing does not matter.
func TestAJiraQueryConditionHoldsForTicketsTheReadFoundWithIt(t *testing.T) {
	const jql = "project = BILL AND priority = High"
	jira := func(matched ...string) factory.Item {
		return factory.Item{Origin: "jira", SourceRef: "jira:BILL-12", Title: "t", JiraJQLMatched: matched}
	}
	key := factory.JiraJQLKey(jql)
	if key == "" || factory.JiraJQLKey("project  =  BILL\n AND priority = High ") != key || factory.JiraJQLKey("project = OPS") == key {
		t.Fatalf("query key %q is not the query's", key)
	}
	m := Match{JiraJQL: jql}
	for name, c := range map[string]struct {
		it   factory.Item
		want bool
	}{
		"found by it":         {jira(key), true},
		"found by another":    {jira(factory.JiraJQLKey("project = OPS")), false},
		"never read with it":  {jira(), false},
		"a label claiming it": {factory.Item{Origin: "jira", SourceRef: "jira:BILL-12", Labels: []string{"jira-jql:" + key, key}}, false},
		"not from Jira":       {factory.Item{Origin: "inbox:ops", SourceRef: "inbox:ops:BILL-12", JiraJQLMatched: []string{key}}, false},
	} {
		if got := Matches(m, c.it); got != c.want {
			t.Errorf("%s: Matches = %v, want %v", name, got, c.want)
		}
	}

	rules, err := Clean([]Rule{{Name: "billing", When: Match{JiraJQL: "  " + jql + "\n"}, Then: Action{Start: StartAsk}}})
	if err != nil || rules[0].When.JiraJQL != jql {
		t.Fatalf("Clean = %+v, %v", rules, err)
	}
	long := make([]byte, MaxJiraJQL+1)
	for i := range long {
		long[i] = 'a'
	}
	if _, err := Clean([]Rule{{Name: "bad", When: Match{JiraJQL: string(long)}, Then: Action{Start: StartAsk}}}); err == nil {
		t.Fatal("a query past the limit was kept")
	}
	if got := JiraQueries([]Rule{{When: Match{JiraJQL: jql}}, {When: Match{JiraJQL: "project  = BILL AND priority = High"}}, {When: Match{}}}); len(got) != 1 || got[0] != jql {
		t.Fatalf("JiraQueries = %q", got)
	}
}
