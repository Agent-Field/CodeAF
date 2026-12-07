package jira

import (
	"context"
	"errors"
	"slices"
	"strings"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/inbox"
	"github.com/Agent-Field/codeaf/internal/factory/route"
)

// RuleQueryKeys is how many ticket keys one rule query names at once.
const RuleQueryKeys = 50

// ruleQueries are the JQL queries the factory's routing rules route by
// ([route.Match.JiraJQL]).
func (c *Connection) ruleQueries() ([]string, error) {
	rules, err := c.Store.Routes()
	if err != nil {
		return nil, err
	}
	return route.JiraQueries(rules), nil
}

// markRuleQueries records on each entry which of the routing rules' queries
// find its ticket, so a rule decides on the job alone at route time. Each
// query runs only over the tickets this read already found (`AND key in
// (...)`), so a rule's query never reads a ticket the person's JQL does not.
// A query Jira refuses (a field this site does not have) finds nothing; any
// other failure fails the read, which the next pass repeats.
func (f *Feed) markRuleQueries(ctx context.Context, entries []inbox.Entry) error {
	if f.RuleQueries == nil || len(entries) == 0 {
		return nil
	}
	queries, err := f.RuleQueries()
	if err != nil {
		return err
	}
	at := make(map[string]int, len(entries))
	keys := make([]string, 0, len(entries))
	for i, e := range entries {
		at[e.ExternalID] = i
		keys = append(keys, e.ExternalID)
	}
	for _, q := range queries {
		found, err := f.found(ctx, q, keys)
		var refused *Error
		if errors.As(err, &refused) && refused.Reason == ReasonRefused {
			continue
		}
		if err != nil {
			return err
		}
		mark := factory.JiraJQLKey(q)
		for _, k := range found {
			if i, ok := at[k]; ok && !slices.Contains(entries[i].JQLMatched, mark) {
				entries[i].JQLMatched = append(entries[i].JQLMatched, mark)
			}
		}
	}
	return nil
}

// found are the keys among keys that jql finds.
func (f *Feed) found(ctx context.Context, jql string, keys []string) ([]string, error) {
	where, err := Query(jql, "")
	if err != nil {
		return nil, nil
	}
	where = strings.TrimSuffix(where, " ORDER BY updated ASC")
	var out []string
	for chunk := range slices.Chunk(keys, RuleQueryKeys) {
		q := where + " AND key in (" + strings.Join(chunk, ", ") + ")"
		token := ""
		for range MaxPages {
			page, err := f.Client.Search(ctx, q, token)
			if err != nil {
				return nil, err
			}
			for _, is := range page.Issues {
				out = append(out, is.Key)
			}
			token = page.NextPageToken
			if page.IsLast || token == "" {
				break
			}
		}
	}
	return out, nil
}
