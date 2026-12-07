package factory

import (
	"crypto/sha256"
	"encoding/hex"
	"strings"
)

// JiraJQLKey is how a job records that the factory's Jira read found its
// ticket with one JQL query ([Item.JiraJQLMatched]): "jql:" and the first 16
// hex digits of the query's SHA-256, its words joined by single spaces so a
// query's spacing does not matter. A blank query has no key.
func JiraJQLKey(jql string) string {
	words := strings.Join(strings.Fields(jql), " ")
	if words == "" {
		return ""
	}
	sum := sha256.Sum256([]byte(words))
	return "jql:" + hex.EncodeToString(sum[:8])
}
