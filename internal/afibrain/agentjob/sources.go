package agentjob

import (
	"fmt"
	"strings"

	ab "github.com/Agent-Field/codeaf/internal/afibrain"
)

// Sources a job may read that no connector has a constant for yet.
const (
	SourceWeb = "web"
	SourceRSS = "rss"
)

// jobSource is one source id a job may name, and what the prompt calls it.
type jobSource struct{ ID, Label string }

// jobSources are the source ids a job names: the same ids the signal log and
// the host's Connected use, so drafting, steering, the look and the
// connected/missing split all compare one name space.
var jobSources = []jobSource{
	{ab.SourceGmail, "Gmail"},
	{ab.SourceCalendar, "Google Calendar"},
	{ab.SourceSlack, "Slack"},
	{ab.SourceGitHub, "GitHub"},
	{SourceWeb, "web pages"},
	{SourceRSS, "RSS feeds"},
}

// sourceIDs are the jobSources ids, in order, for the schema's enum.
var sourceIDs = func() []string {
	out := make([]string, len(jobSources))
	for i, s := range jobSources {
		out[i] = s.ID
	}
	return out
}()

// sourceMenu says the jobSources to the model: "gmail (Gmail), gcal (Google Calendar), …".
var sourceMenu = func() string {
	parts := make([]string, len(jobSources))
	for i, s := range jobSources {
		parts[i] = fmt.Sprintf("%s (%s)", s.ID, s.Label)
	}
	return strings.Join(parts, ", ")
}()

// sourceAliases are older or looser spellings of a source id, read on jobs
// saved before the ids were enumerated and on a look's args.
var sourceAliases = map[string]string{"calendar": ab.SourceCalendar, "google calendar": ab.SourceCalendar, "mail": ab.SourceGmail, "email": ab.SourceGmail}

// sourceID is the canonical id of a source spelling, lowercased and trimmed.
func sourceID(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	if id, ok := sourceAliases[s]; ok {
		return id
	}
	return s
}

// sourceIDsOf maps a list to canonical ids, deduped, keeping its order.
func sourceIDsOf(list []string) []string {
	out := make([]string, 0, len(list))
	for _, s := range list {
		out = append(out, sourceID(s))
	}
	return clean(out)
}
