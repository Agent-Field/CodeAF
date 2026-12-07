package appwire

import (
	"net/http"
	"net/url"
	"strconv"

	"github.com/Agent-Field/codeaf/internal/factory/api"
)

const (
	FeatureOrgInviteCopy     = "org_invite_copy"
	FeatureOrgPersonSessions = "org_person_sessions"
	// FeatureOrgPersonSessionNetwork: each session may carry network.
	FeatureOrgPersonSessionNetwork = "org_person_session_network"
)

type OrgPersonSessionsParams struct {
	OrgConn
	Person string `json:"person"`
	Cursor string `json:"cursor,omitempty"`
	Limit  *int   `json:"limit,omitempty"`
}

type OrgPersonSessionRevokeParams struct {
	OrgConn
	Person string `json:"person"`
	ID     string `json:"id"`
}

func personSessionsPath(person string) (string, error) {
	handle, err := orgHandle(person)
	if err != nil {
		return "", err
	}
	return "/v1/people/" + url.PathEscape(handle) + "/sessions", nil
}

func init() {
	const copyInvite = "factory.org_invite_copy"
	methods[copyInvite] = orgMethod[OrgInviteParams, api.InviteCopy](copyInvite, func(p OrgInviteParams) (OrgRequest, error) {
		path, err := orgInvitePath(p.ID)
		return OrgRequest{Method: http.MethodGet, Path: path + "/copy"}, err
	})

	const sessions = "factory.org_person_sessions"
	methods[sessions] = orgMethod[OrgPersonSessionsParams, api.PersonSessions](sessions, func(p OrgPersonSessionsParams) (OrgRequest, error) {
		path, err := personSessionsPath(p.Person)
		if err != nil {
			return OrgRequest{}, err
		}
		query := url.Values{}
		if p.Cursor != "" {
			cursor, err := orgSegment("cursor", p.Cursor)
			if err != nil {
				return OrgRequest{}, err
			}
			query.Set("cursor", cursor)
		}
		if p.Limit != nil {
			if *p.Limit < 1 || *p.Limit > 100 {
				return OrgRequest{}, Errorf(CodeBadParams, "limit must be between 1 and 100")
			}
			query.Set("limit", strconv.Itoa(*p.Limit))
		}
		if len(query) != 0 {
			path += "?" + query.Encode()
		}
		return OrgRequest{Method: http.MethodGet, Path: path}, nil
	})

	const revoke = "factory.org_person_session_revoke"
	methods[revoke] = orgMethod[OrgPersonSessionRevokeParams, api.PersonSessionRevoked](revoke, func(p OrgPersonSessionRevokeParams) (OrgRequest, error) {
		path, err := personSessionsPath(p.Person)
		if err != nil {
			return OrgRequest{}, err
		}
		id, err := orgSegment("id", p.ID)
		if err != nil {
			return OrgRequest{}, err
		}
		return OrgRequest{Method: http.MethodDelete, Path: path + "/" + url.PathEscape(id)}, nil
	})
}
