package appwire

import (
	"net/http"
	"net/url"

	"github.com/Agent-Field/codeaf/internal/factory/api"
)

const FeatureAfiTaskPolicy = "afi_task_policy"
const FeatureAfiSpendPolicy = "afi_spend_policy"
const FeatureAfiReplyPreferences = "afi_reply_preferences"
const FeatureAfiAskAnswerQuote = "afi_ask_answer_quote"

type afiSettingsParams struct {
	OrgConn
	WS  string `json:"ws"`
	Rev *int   `json:"rev"`
}

func (p afiSettingsParams) request(suffix string, body any) (OrgRequest, error) {
	base, err := orgWorkstreamPath(p.WS)
	if err != nil {
		return OrgRequest{}, err
	}
	req := OrgRequest{Method: http.MethodGet, Path: base + "/agent/" + suffix}
	if body != nil {
		if p.Rev == nil {
			return OrgRequest{}, Errorf(CodeBadParams, "rev is required")
		}
		req.Method, req.Body = http.MethodPut, body
		req.IfMatch, err = orgRev(*p.Rev, true)
	}
	return req, err
}

type afiPermissionParams struct {
	afiSettingsParams
	Action string `json:"action"`
	api.AfiPermissionSet
}

func (p afiPermissionParams) request(body any) (OrgRequest, error) {
	action, err := orgSegment("action", p.Action)
	if err != nil {
		return OrgRequest{}, err
	}
	return p.afiSettingsParams.request("permissions/"+url.PathEscape(action), body)
}

func init() {
	type answerQuoteParams struct {
		OrgTaskParams
		Rev int `json:"rev"`
		api.AfiAskAnswerQuoteRequest
	}
	const answerQuote = "afi.ask_answer.quote"
	methods[answerQuote] = orgMethod[answerQuoteParams, api.AfiAskAnswerQuote](answerQuote, func(p answerQuoteParams) (OrgRequest, error) {
		path, err := orgTaskPath(p.WS, p.ID)
		if err != nil {
			return OrgRequest{}, err
		}
		rev, err := orgRev(p.Rev, false)
		return OrgRequest{Method: http.MethodPost, Path: path + "/afi-answer-quote", Body: p.AfiAskAnswerQuoteRequest, IfMatch: rev}, err
	})
	const permissionGet = "afi.permissions.get"
	methods[permissionGet] = orgMethod[afiPermissionParams, api.AfiPermission](permissionGet, func(p afiPermissionParams) (OrgRequest, error) {
		return p.request(nil)
	})
	const permissionSet = "afi.permissions.set"
	methods[permissionSet] = orgMethod[afiPermissionParams, api.AfiPermission](permissionSet, func(p afiPermissionParams) (OrgRequest, error) {
		return p.request(p.AfiPermissionSet)
	})
	const preferencesGet = "afi.preferences.get"
	methods[preferencesGet] = orgMethod[afiSettingsParams, api.AfiPreferences](preferencesGet, func(p afiSettingsParams) (OrgRequest, error) {
		return p.request("preferences", nil)
	})
	type prefsParams struct {
		afiSettingsParams
		api.AfiPreferencesSet
	}
	const preferencesSet = "afi.preferences.set"
	methods[preferencesSet] = orgMethod[prefsParams, api.AfiPreferences](preferencesSet, func(p prefsParams) (OrgRequest, error) {
		return p.request("preferences", p.AfiPreferencesSet)
	})
}
