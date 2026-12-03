package appwire

import (
	"encoding/json"
	"net/http"
	"net/url"

	"github.com/Agent-Field/codeaf/internal/factory/api"
)

// FeatureSpendingScopeLimits advertises revisioned calendar-month spending limits.
const FeatureSpendingScopeLimits = "spending_scope_limits"

// FeatureCrewMonthlyLimits advertises crew attribution and monthly admission.
const FeatureCrewMonthlyLimits = "crew_monthly_limits"

// FeatureProjectAtCapChoice advertises a project's choice at its monthly
// limit (at_cap_behavior: pause, ask or continue) and its owner's Keep going
// (approve_past_limit) on limits.scope_set.
const FeatureProjectAtCapChoice = "project_at_cap_choice"

// FeatureProjectSettings advertises the scoped project settings read.
const FeatureProjectSettings = "project_settings"

type scopeLimitParams struct {
	OrgConn
	Scope string `json:"scope"`
	ID    string `json:"id"`
	Month string `json:"month"`
}

func (p scopeLimitParams) path() (string, error) {
	switch p.Scope {
	case "org":
		if p.ID == "" {
			return "/v1/org/limits", nil
		}
	case "crew":
		path, err := orgAgentPath(p.ID)
		return path + "/limits", err
	case "project":
		path, err := orgWorkstreamPath(p.ID)
		return path + "/limits", err
	}
	return "", Errorf(CodeBadParams, "scope must be org (without id), project or crew (with id)")
}

type scopeLimitSetParams struct {
	scopeLimitParams
	Rev             *int            `json:"rev"`
	LimitUSD        json.RawMessage `json:"limit_usd"`
	AlertThresholds *[]int          `json:"alert_thresholds,omitempty"`
	AtCapBehavior   *string         `json:"at_cap_behavior,omitempty"`
	ApprovePast     bool            `json:"approve_past_limit,omitempty"`
}

func init() {
	const get = "limits.scope_get"
	methods[get] = orgMethod[scopeLimitParams, api.ScopeLimit](get, func(p scopeLimitParams) (OrgRequest, error) {
		path, err := p.path()
		if p.Month != "" {
			path += "?month=" + url.QueryEscape(p.Month)
		}
		return OrgRequest{Method: http.MethodGet, Path: path}, err
	})
	const set = "limits.scope_set"
	methods[set] = orgMethod[scopeLimitSetParams, api.ScopeLimit](set, func(p scopeLimitSetParams) (OrgRequest, error) {
		path, err := p.path()
		if err != nil {
			return OrgRequest{}, err
		}
		if p.Rev == nil || p.Month == "" {
			return OrgRequest{}, Errorf(CodeBadParams, "rev and month are required")
		}
		rev, err := orgRev(*p.Rev, true)
		if err != nil {
			return OrgRequest{}, err
		}
		var limit *float64
		if json.Unmarshal(p.LimitUSD, &limit) != nil || limit != nil && (*limit < 0 || *limit > api.OrgMonthlyCapMaxUSD) {
			return OrgRequest{}, Errorf(CodeBadParams, "limit_usd must be null or between 0 and 1000000")
		}
		return OrgRequest{Method: http.MethodPut, Path: path, IfMatch: rev, Body: api.ScopeLimitPut{Month: p.Month, LimitUSD: limit, AlertThresholds: p.AlertThresholds, AtCapBehavior: p.AtCapBehavior, ApprovePastLimit: p.ApprovePast}}, nil
	})
	const settings = "project.settings_get"
	methods[settings] = filled(orgMethod[OrgWorkstreamParams, OrgWorkstream](settings, func(p OrgWorkstreamParams) (OrgRequest, error) {
		path, err := orgWorkstreamPath(p.ID)
		return OrgRequest{Method: http.MethodGet, Path: path}, err
	}), func(ws *OrgWorkstream) { ws.fill() })
}
