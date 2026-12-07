package appwire

import (
	"net/http"
	"net/url"

	"github.com/Agent-Field/codeaf/internal/factory"
)

const FeatureOrgLinkUnfurl = "links.unfurl"

// FeatureOrgLinkPolicy advertises the organization-wide preview switch.
const FeatureOrgLinkPolicy = "links.policy"

type orgLinkPolicy struct {
	ExternalLinkPreviews bool `json:"external_link_previews"`
	Rev                  int  `json:"external_link_previews_rev"`
}

type orgLinkPolicyParams struct {
	OrgConn
	ExternalLinkPreviews *bool `json:"external_link_previews"`
	Rev                  *int  `json:"external_link_previews_rev"`
}

type orgLinkUnfurlParams struct {
	OrgConn
	factory.OrgLinkUnfurl
}

type orgLinkDismissParams struct {
	orgDirectParams
	Message  string `json:"message"`
	Revision *int   `json:"revision"`
}

type orgAgentLinkDismissParams struct {
	OrgConn
	Workstream string `json:"workstream"`
	Chat       string `json:"chat,omitempty"`
	Turn       string `json:"turn"`
	Revision   *int   `json:"revision"`
}

func init() {
	methods[FeatureOrgLinkPolicy] = orgMethod[OrgConn, orgLinkPolicy](FeatureOrgLinkPolicy, func(OrgConn) (OrgRequest, error) {
		return OrgRequest{Method: http.MethodGet, Path: "/v1/settings"}, nil
	})
	const setPolicy = "links.policy.set"
	methods[setPolicy] = orgMethod[orgLinkPolicyParams, orgLinkPolicy](setPolicy, func(p orgLinkPolicyParams) (OrgRequest, error) {
		if p.ExternalLinkPreviews == nil || p.Rev == nil || *p.Rev < 0 {
			return OrgRequest{}, Errorf(CodeBadParams, "send external_link_previews and external_link_previews_rev")
		}
		return OrgRequest{Method: http.MethodPatch, Path: "/v1/settings", Body: orgLinkPolicy{ExternalLinkPreviews: *p.ExternalLinkPreviews, Rev: *p.Rev}}, nil
	})

	methods[FeatureOrgLinkUnfurl] = orgMethod[orgLinkUnfurlParams, factory.OrgLinkPreview](FeatureOrgLinkUnfurl, func(p orgLinkUnfurlParams) (OrgRequest, error) {
		return OrgRequest{Method: http.MethodPost, Path: "/v1/links/unfurl", Body: p.OrgLinkUnfurl}, nil
	})
	const dismiss = "links.unfurl.dismiss"
	methods[dismiss] = orgMethod[orgLinkDismissParams, factory.OrgDirectMessage](dismiss, func(p orgLinkDismissParams) (OrgRequest, error) {
		path, err := p.path()
		if err != nil {
			return OrgRequest{}, err
		}
		message, err := orgSegment("message", p.Message)
		if err != nil {
			return OrgRequest{}, err
		}
		rev, err := orgMessageRevision(p.Revision)
		return OrgRequest{Method: http.MethodDelete, Path: path + "/" + url.PathEscape(message) + "/unfurl", IfMatch: rev}, err
	})

	const dismissAgent = "links.unfurl.dismiss_agent"
	methods[dismissAgent] = orgMethod[orgAgentLinkDismissParams, factory.OrgAgentUnfurlDismissed](dismissAgent, func(p orgAgentLinkDismissParams) (OrgRequest, error) {
		path, err := orgWorkstreamPath(p.Workstream)
		if err != nil {
			return OrgRequest{}, err
		}
		turn, err := orgSegment("turn", p.Turn)
		if err != nil {
			return OrgRequest{}, err
		}
		path += "/agent/messages/" + url.PathEscape(turn) + "/unfurl"
		if p.Chat != "" {
			chat, err := orgChatID(p.Chat)
			if err != nil {
				return OrgRequest{}, err
			}
			path += "?" + url.Values{"chat": {chat}}.Encode()
		}
		rev, err := orgMessageRevision(p.Revision)
		return OrgRequest{Method: http.MethodDelete, Path: path, IfMatch: rev}, err
	})
}
