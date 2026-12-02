package appwire

import (
	"net/http"
	"strings"
)

// FeatureFactoryTeamLead is announced in hello when factory.teams answers
// each team's lead and created_by, and factory.team_set_lead names a team's
// lead.
const FeatureFactoryTeamLead = "factory.team_lead"

// OrgTeamLeadParams names one team and the member who leads it; "" for none.
type OrgTeamLeadParams struct {
	OrgConn
	Team string `json:"team"`
	Lead string `json:"lead"`
}

func init() {
	methods["factory.team_set_lead"] = filled(orgMethod[OrgTeamLeadParams, OrgTeam]("factory.team_set_lead", OrgTeamLeadParams.request), func(t *OrgTeam) { t.fill() })
}

// request keeps both lead-setting methods on the same route and lets a blank
// lead clear the role without going through handle validation.
func (p OrgTeamLeadParams) request() (OrgRequest, error) {
	path, err := orgTeamPath(p.Team)
	if err != nil {
		return OrgRequest{}, err
	}
	lead := ""
	if strings.TrimSpace(p.Lead) != "" {
		if lead, err = orgHandle(p.Lead); err != nil {
			return OrgRequest{}, err
		}
	}
	return OrgRequest{Method: http.MethodPut, Path: path + "/lead", Body: map[string]string{"lead": lead}}, nil
}
