package appwire

import (
	"net/http"
	"net/url"

	"github.com/Agent-Field/codeaf/internal/factory"
)

// ── A PERSON LINKS THEIR OWN OUTSIDE ACCOUNT ────────────────────────────────
//
// org.identity_links.{list,start,confirm,revoke} carry a member's links to
// outside accounts (a Slack user today) to the factory's
// /v1/people/{handle}/identity-links. Start answers a one-time code the person
// posts from that account; the factory's Slack trigger proves the link with
// the sender id Slack verified, and the person then confirms it. THE FACTORY
// DECIDES WHO MAY: only the person starts or confirms, and the person or the
// operator lists and revokes. This wire refuses only what can never be sent.

// FeatureOrgIdentityLinks is announced in hello when the engine serves
// org.identity_links.*.
const FeatureOrgIdentityLinks = "org.identity_links"

type orgIdentityLinksParams struct {
	OrgConn
	Person string `json:"person"`
}

func (p orgIdentityLinksParams) path() (string, error) {
	handle, err := orgHandle(p.Person)
	if err != nil {
		return "", err
	}
	return "/v1/people/" + url.PathEscape(handle) + "/identity-links", nil
}

type orgIdentityLinkStartParams struct {
	orgIdentityLinksParams
	Provider string `json:"provider"`
}

type orgIdentityLinkParams struct {
	orgIdentityLinksParams
	ID string `json:"id"`
}

func (p orgIdentityLinkParams) linkPath() (string, error) {
	base, err := p.path()
	if err != nil {
		return "", err
	}
	id, err := orgSegment("id", p.ID)
	if err != nil {
		return "", err
	}
	return base + "/" + url.PathEscape(id), nil
}

func init() {
	const list = "org.identity_links.list"
	methods[list] = orgMethod[orgIdentityLinksParams, factory.IdentityLinks](list, func(p orgIdentityLinksParams) (OrgRequest, error) {
		path, err := p.path()
		return OrgRequest{Method: http.MethodGet, Path: path}, err
	})
	const start = "org.identity_links.start"
	methods[start] = orgMethod[orgIdentityLinkStartParams, factory.IdentityLinkStarted](start, func(p orgIdentityLinkStartParams) (OrgRequest, error) {
		path, err := p.path()
		if err != nil {
			return OrgRequest{}, err
		}
		if p.Provider == "" {
			return OrgRequest{}, Errorf(CodeBadParams, "provider is required")
		}
		return OrgRequest{Method: http.MethodPost, Path: path, Body: map[string]string{"provider": p.Provider}}, nil
	})
	const confirm = "org.identity_links.confirm"
	methods[confirm] = orgMethod[orgIdentityLinkParams, factory.IdentityLink](confirm, func(p orgIdentityLinkParams) (OrgRequest, error) {
		path, err := p.linkPath()
		return OrgRequest{Method: http.MethodPost, Path: path + "/confirm"}, err
	})
	const revoke = "org.identity_links.revoke"
	methods[revoke] = orgMethod[orgIdentityLinkParams, Empty](revoke, func(p orgIdentityLinkParams) (OrgRequest, error) {
		path, err := p.linkPath()
		return OrgRequest{Method: http.MethodDelete, Path: path}, err
	})
}
