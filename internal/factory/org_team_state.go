package factory

import "time"

type OrgTeamFollow struct {
	Following bool `json:"following"`
	Revision  int  `json:"revision"`
}

type OrgTeamSpend struct {
	Team     string  `json:"team"`
	Start    string  `json:"start"`
	End      string  `json:"end"`
	TimeZone string  `json:"tz"`
	Currency string  `json:"currency"`
	USD      float64 `json:"usd"`
}

// OrgTeamLimit is a team's weekly spending limit: what the projects the team
// owns may spend together in one UTC week, Monday to Monday, counted from
// the spend each post attributed to the team. WeekUSD is absent when the
// team has no limit. SpentUSD is this week's attributed spend.
type OrgTeamLimit struct {
	Team     string   `json:"team"`
	WeekUSD  *float64 `json:"week_usd,omitempty"`
	Revision int      `json:"revision"`
	Start    string   `json:"start"`
	SpentUSD float64  `json:"spent_usd"`
	CanEdit  bool     `json:"can_edit"`
}

// OrgTeamLimitSet is PUT /v1/teams/{id}/limit, with the revision read in
// If-Match. A null week_usd clears it.
type OrgTeamLimitSet struct {
	WeekUSD *float64 `json:"week_usd"`
}

// OrgTeamWeekStart is the UTC Monday that opens the week holding now.
func OrgTeamWeekStart(now time.Time) time.Time {
	now = now.UTC()
	return time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC).AddDate(0, 0, -(int(now.Weekday())+6)%7)
}
