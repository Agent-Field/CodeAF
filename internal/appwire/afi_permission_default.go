package appwire

import (
	"net/http"
	"net/url"

	"github.com/Agent-Field/codeaf/internal/factory/api"
)

// FeatureAfiPermissionDefault is announced in hello when the engine serves
// afi.permissions.default.get and afi.permissions.default.set, a person's Afi
// permission for every project without its own choice, and afi.permissions.get
// answers `inherited` for such a project.
const FeatureAfiPermissionDefault = "afi_permission_default"

type afiPermissionDefaultParams struct {
	OrgConn
	Action string `json:"action"`
	Rev    *int   `json:"rev"`
	api.AfiPermissionSet
}

func (p afiPermissionDefaultParams) request(write bool) (OrgRequest, error) {
	action, err := orgSegment("action", p.Action)
	if err != nil {
		return OrgRequest{}, err
	}
	req := OrgRequest{Method: http.MethodGet, Path: "/v1/afi/permissions/" + url.PathEscape(action)}
	if write {
		if p.Rev == nil {
			return OrgRequest{}, Errorf(CodeBadParams, "rev is required")
		}
		req.Method, req.Body = http.MethodPut, p.AfiPermissionSet
		req.IfMatch, err = orgRev(*p.Rev, true)
	}
	return req, err
}

func init() {
	const get = "afi.permissions.default.get"
	methods[get] = orgMethod[afiPermissionDefaultParams, api.AfiPermissionDefault](get, func(p afiPermissionDefaultParams) (OrgRequest, error) {
		return p.request(false)
	})
	const set = "afi.permissions.default.set"
	methods[set] = orgMethod[afiPermissionDefaultParams, api.AfiPermissionDefault](set, func(p afiPermissionDefaultParams) (OrgRequest, error) {
		return p.request(true)
	})
}
