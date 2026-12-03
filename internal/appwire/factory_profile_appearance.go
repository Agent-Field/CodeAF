package appwire

import (
	"encoding/json"
	"net/http"

	"github.com/Agent-Field/codeaf/internal/factory"
)

type profileAppearanceParams struct {
	OrgConn
	factory.ProfileAppearance
}

func init() {
	methods["factory.org_profile_appearance"] = orgMethod[OrgConn, json.RawMessage]("factory.org_profile_appearance", func(OrgConn) (OrgRequest, error) {
		return OrgRequest{Method: http.MethodGet, Path: "/v1/profile/appearance"}, nil
	})
	methods["factory.org_profile_appearance_set"] = orgMethod[profileAppearanceParams, json.RawMessage]("factory.org_profile_appearance_set", func(p profileAppearanceParams) (OrgRequest, error) {
		return OrgRequest{Method: http.MethodPut, Path: "/v1/profile/appearance", Body: p.ProfileAppearance}, nil
	})
}
