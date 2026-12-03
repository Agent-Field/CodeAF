package route

import (
	"testing"

	"github.com/Agent-Field/codeaf/internal/factory"
)

// "Jira · ticket in BILL" is a rule that holds for a Jira ticket whose key is
// in project BILL, read from the ticket's own key (BILL-12), without regard
// to case. It never holds for a GitHub issue or a trigger's job, whatever
// their ids look like, and a blank or malformed project is refused when the
// table is kept.
func TestAJiraProjectConditionHoldsForThatProjectsTicketsOnly(t *testing.T) {
	jira := func(key string) factory.Item {
		return factory.Item{Origin: "jira", SourceRef: "jira:" + key, Title: "t"}
	}
	m := Match{JiraProjects: []string{"BILL"}}
	for _, c := range []struct {
		it   factory.Item
		want bool
	}{
		{jira("BILL-12"), true},
		{jira("bill-7"), true},
		{jira("BILLING-3"), false},
		{jira("OPS-12"), false},
		{factory.Item{Origin: "inbox:ops", SourceRef: "inbox:ops:BILL-12"}, false},
		{factory.Item{Repo: "acme/bill", GitHubIssueID: 12}, false},
	} {
		if got := Matches(m, c.it); got != c.want {
			t.Errorf("Matches(%q) = %v, want %v", c.it.SourceRef, got, c.want)
		}
	}

	rules, err := Clean([]Rule{{Name: "billing", When: Match{JiraProjects: []string{" bill "}}, Then: Action{Start: StartAsk}}})
	if err != nil || len(rules[0].When.JiraProjects) != 1 || rules[0].When.JiraProjects[0] != "BILL" {
		t.Fatalf("Clean = %+v, %v", rules, err)
	}
	if _, err := Clean([]Rule{{Name: "bad", When: Match{JiraProjects: []string{"BILL-12"}}, Then: Action{Start: StartAsk}}}); err == nil {
		t.Fatal("a ticket key was kept as a project")
	}
}
