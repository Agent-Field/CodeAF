package appwire

import (
	"encoding/json"
	"net/http"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
)

// ── A PERSON'S OWN APPEARANCE IN AN ORGANIZATION ───────────────────────────
//
// A person's screen name and badge colour are kept on the organization's
// server, so they follow the person to every computer and everyone else reads
// them on the people the server lists (screen_name, badge_hue).
//
//	factory.org_profile_appearance      {}                        -> the profile  GET /v1/profile/appearance
//	factory.org_profile_appearance_set  {screen_name, badge_hue}  -> the profile  PUT /v1/profile/appearance
//
// An engine that serves them says "org_profile_appearance" in hello, and a
// server that answers the route lists the same word in GET /v1/features.

// FeatureOrgProfileAppearance is the hello word, exactly as the desk reads it.
const FeatureOrgProfileAppearance = api.FeatureOrgProfileAppearance

func withFactoryOrgProfileAppearanceFeature(hello Hello, e Engine) Hello {
	if _, ok := e.(Factory); !ok {
		return hello
	}
	if _, ok := e.(FactoryOrg); ok {
		hello = withFeature(hello, FeatureOrgProfileAppearance)
	}
	return hello
}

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
