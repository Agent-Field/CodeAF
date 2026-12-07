package route

import (
	"fmt"
	"slices"
	"strings"

	"github.com/Agent-Field/codeaf/internal/factory"
)

// MaxJiraJQL is the longest JQL query a rule may route by ([Match.JiraJQL]).
const MaxJiraJQL = 1000

// jiraJQLFound says whether the factory's Jira read found this job's ticket
// with jql, as the read recorded on the job. It never holds for a job from
// anywhere but Jira, and a ticket's labels never say so.
func jiraJQLFound(it factory.Item, jql string) bool {
	if _, ok := factory.JiraProject(it); !ok {
		return false
	}
	return slices.Contains(it.JiraJQLMatched, factory.JiraJQLKey(jql))
}

// cleanJiraJQL trims a rule's query and refuses one too long or holding a
// character no query is written with.
func cleanJiraJQL(jql string) (string, error) {
	jql = strings.TrimSpace(jql)
	if len(jql) > MaxJiraJQL || strings.ContainsRune(jql, 0) {
		return jql, fmt.Errorf("when jira_jql is a query of at most %d characters", MaxJiraJQL)
	}
	return jql, nil
}

// JiraQueries are the distinct JQL queries the rules route by, in table
// order, each as its first rule spells it. The Jira read runs each over the
// tickets it read, so a rule decides on the job alone.
func JiraQueries(rules []Rule) []string {
	var out []string
	seen := map[string]bool{}
	for _, r := range rules {
		jql := strings.TrimSpace(r.When.JiraJQL)
		key := factory.JiraJQLKey(jql)
		if key == "" || seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, jql)
	}
	return out
}
