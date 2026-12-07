package factory

import "time"

// OrgTeamRules are the rules an operator binds to a team, beside its
// resource policy (org_team_resources.go, which already binds repositories):
// a monthly spending limit across every project the team owns, and the one
// Library collection the team's agents read. Members read them; only the
// operator changes them.
type OrgTeamRules struct {
	// MonthlyLimitUSD stops new paid work in the team's projects once their
	// combined UTC-month spend reaches it; nil is no team limit.
	MonthlyLimitUSD *float64 `json:"monthly_limit_usd,omitempty"`
	// LibraryCollection is the Library collection (a page's first folder)
	// the team's agents read, and where pages added from its projects are
	// filed when no folder is chosen; empty is the whole Library.
	LibraryCollection string    `json:"library_collection,omitempty"`
	Revision          int       `json:"revision"`
	SetBy             string    `json:"set_by,omitempty"`
	SetAt             time.Time `json:"set_at,omitzero"`
}
