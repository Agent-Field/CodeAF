package appwire

import (
	"net/http"

	"github.com/Agent-Field/codeaf/internal/factory/api"
)

// FeatureOrgModels is the hello word for factory.org_models.
const FeatureOrgModels = api.FeatureOrgModels

// OrgModels is GET /v1/org/models, passed through whole.
type OrgModels = api.OrgModels

// OrgModel is one offered text model from GET /v1/org/models.
type OrgModel = api.OrgModel

func init() {
	methods["factory.org_models"] = filled(orgMethod[OrgConn, OrgModels]("factory.org_models", func(OrgConn) (OrgRequest, error) {
		return OrgRequest{Method: http.MethodGet, Path: "/v1/org/models"}, nil
	}), func(m *OrgModels) {
		if m.Models == nil {
			m.Models = []OrgModel{}
		}
	})
}
