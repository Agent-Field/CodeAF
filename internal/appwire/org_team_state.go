package appwire

import (
	"net/http"
	"net/url"
	"strconv"

	"github.com/Agent-Field/codeaf/internal/factory"
)

const (
	FeatureOrgTeamSpend  = "org.teams.spend"
	FeatureOrgTeamFollow = "org.teams.follow"
)

type OrgTeamSpendParams struct {
	OrgTeamParams
	Week     string `json:"week,omitempty"`
	TimeZone string `json:"tz,omitempty"`
}

type OrgTeamFollowParams struct {
	OrgTeamParams
	On       *bool `json:"on,omitempty"`
	Revision *int  `json:"revision,omitempty"`
}

func orgTeamStatePath(raw string) (string, error) {
	id, err := orgSegment("team", raw)
	if err != nil {
		return "", err
	}
	return "/v1/teams/" + url.PathEscape(id), nil
}

func init() {
	methods[FeatureOrgTeamSpend] = orgMethod[OrgTeamSpendParams, factory.OrgTeamSpend](FeatureOrgTeamSpend, func(p OrgTeamSpendParams) (OrgRequest, error) {
		path, err := orgTeamStatePath(p.Team)
		if err != nil {
			return OrgRequest{}, err
		}
		q := url.Values{}
		if p.Week != "" {
			q.Set("week", p.Week)
		}
		if p.TimeZone != "" {
			q.Set("tz", p.TimeZone)
		}
		if len(q) > 0 {
			return OrgRequest{Method: http.MethodGet, Path: path + "/spend?" + q.Encode()}, nil
		}
		return OrgRequest{Method: http.MethodGet, Path: path + "/spend"}, nil
	})
	methods[FeatureOrgTeamFollow] = orgMethod[OrgTeamFollowParams, factory.OrgTeamFollow](FeatureOrgTeamFollow, func(p OrgTeamFollowParams) (OrgRequest, error) {
		path, err := orgTeamStatePath(p.Team)
		if err != nil {
			return OrgRequest{}, err
		}
		if p.On == nil {
			return OrgRequest{Method: http.MethodGet, Path: path + "/follow"}, nil
		}
		if p.Revision == nil || *p.Revision < 0 {
			return OrgRequest{}, Errorf(CodeBadParams, "revision must name the follow revision you read")
		}
		return OrgRequest{Method: http.MethodPut, Path: path + "/follow", IfMatch: strconv.Itoa(*p.Revision),
			Body: map[string]bool{"following": *p.On}}, nil
	})
}
