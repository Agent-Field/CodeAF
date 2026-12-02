package appwire

import (
	"encoding/json"
	"net/http"
	"net/url"
	"time"
)

// ── ONE TEAM'S RECENT CHANGES (S07 team Recent) ─────────────────────────────
//
//	factory.org_team_activity  OrgTeamActivityParams -> {events[], people?}  GET /v1/activity?on=team:<id>
//
// The organization's record of changes to one team (members added and
// removed, renamed, its details changed), newest last, read with the
// record's own rules. A project's changes are factory.org_workstream_activity.
// Hello "org_team_activity".

// OrgTeamActivityParams names the team and, optionally, where to start.
type OrgTeamActivityParams struct {
	OrgConn
	Team  string     `json:"team"`
	Since *time.Time `json:"since,omitempty"`
}

func init() {
	methods["factory.org_team_activity"] = orgMethod[OrgTeamActivityParams, json.RawMessage]("factory.org_team_activity", func(p OrgTeamActivityParams) (OrgRequest, error) {
		team, err := orgSegment("team", p.Team)
		if err != nil {
			return OrgRequest{}, err
		}
		v := url.Values{"on": {"team:" + team}}
		if p.Since != nil {
			v.Set("since", p.Since.UTC().Format(time.RFC3339Nano))
		}
		return OrgRequest{Method: http.MethodGet, Path: "/v1/activity?" + v.Encode()}, nil
	})
}
