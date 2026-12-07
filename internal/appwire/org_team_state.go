package appwire

import (
	"encoding/json"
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

const (
	FeatureOrgTeamResourcesGet = "org.teams.resources_get"
	FeatureOrgTeamResourcesSet = "org.teams.resources_set"
)

type OrgTeamResourcesSetParams struct {
	OrgTeamParams
	Revision *int                `json:"revision"`
	Allowed  map[string][]string `json:"allowed"`
}

func init() {
	methods[FeatureOrgTeamResourcesGet] = orgMethod[OrgTeamParams, factory.OrgTeamResources](FeatureOrgTeamResourcesGet, func(p OrgTeamParams) (OrgRequest, error) {
		path, err := orgTeamStatePath(p.Team)
		return OrgRequest{Method: http.MethodGet, Path: path + "/resources"}, err
	})
	methods[FeatureOrgTeamResourcesSet] = orgMethod[OrgTeamResourcesSetParams, factory.OrgTeamResources](FeatureOrgTeamResourcesSet, func(p OrgTeamResourcesSetParams) (OrgRequest, error) {
		path, err := orgTeamStatePath(p.Team)
		if err != nil {
			return OrgRequest{}, err
		}
		if p.Revision == nil || *p.Revision < 0 || len(p.Allowed) == 0 {
			return OrgRequest{}, Errorf(CodeBadParams, "send a resource change with the revision you read")
		}
		return OrgRequest{Method: http.MethodPut, Path: path + "/resources", IfMatch: strconv.Itoa(*p.Revision), Body: p.Allowed}, nil
	})
}

// FeatureOrgTeamLimit says org.teams.limit exists: a team's weekly spending
// limit over the projects it owns, read by its members and the operator and
// set by the operator, and enforced wherever a project's budget is.
const FeatureOrgTeamLimit = "org.teams.limit"

// OrgTeamLimitParams reads the limit, or with set changes it: week_usd sets
// it and its absence clears it. revision names the revision read.
type OrgTeamLimitParams struct {
	OrgTeamParams
	Set      bool     `json:"set,omitempty"`
	WeekUSD  *float64 `json:"week_usd,omitempty"`
	Revision *int     `json:"revision,omitempty"`
}

func init() {
	methods[FeatureOrgTeamLimit] = orgMethod[OrgTeamLimitParams, factory.OrgTeamLimit](FeatureOrgTeamLimit, func(p OrgTeamLimitParams) (OrgRequest, error) {
		path, err := orgTeamStatePath(p.Team)
		if err != nil {
			return OrgRequest{}, err
		}
		if !p.Set {
			return OrgRequest{Method: http.MethodGet, Path: path + "/limit"}, nil
		}
		if p.Revision == nil || *p.Revision < 0 {
			return OrgRequest{}, Errorf(CodeBadParams, "revision must name the limit revision you read")
		}
		return OrgRequest{Method: http.MethodPut, Path: path + "/limit", IfMatch: strconv.Itoa(*p.Revision),
			Body: factory.OrgTeamLimitSet{WeekUSD: p.WeekUSD}}, nil
	})
}

// FeatureOrgTeamRules names an engine that serves org.teams.rules_get and
// org.teams.rules_set: a team's monthly spending limit (enforced on every
// paid start in its projects) and the Library collection its agents read.
const FeatureOrgTeamRules = "org.teams.rules"

type OrgTeamRulesSetParams struct {
	OrgTeamParams
	Revision          *int     `json:"revision"`
	MonthlyLimitUSD   *float64 `json:"monthly_limit_usd"`
	LibraryCollection string   `json:"library_collection"`
}

func init() {
	const get, set = "org.teams.rules_get", "org.teams.rules_set"
	methods[get] = orgMethod[OrgTeamParams, json.RawMessage](get, func(p OrgTeamParams) (OrgRequest, error) {
		path, err := orgTeamStatePath(p.Team)
		return OrgRequest{Method: http.MethodGet, Path: path + "/rules"}, err
	})
	methods[set] = orgMethod[OrgTeamRulesSetParams, json.RawMessage](set, func(p OrgTeamRulesSetParams) (OrgRequest, error) {
		path, err := orgTeamStatePath(p.Team)
		if err != nil {
			return OrgRequest{}, err
		}
		if p.Revision == nil || *p.Revision < 0 {
			return OrgRequest{}, Errorf(CodeBadParams, "revision must name the rules revision you read")
		}
		return OrgRequest{Method: http.MethodPut, Path: path + "/rules", IfMatch: strconv.Itoa(*p.Revision),
			Body: map[string]any{"monthly_limit_usd": p.MonthlyLimitUSD, "library_collection": p.LibraryCollection}}, nil
	})
}
