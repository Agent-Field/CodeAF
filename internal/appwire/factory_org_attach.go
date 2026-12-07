package appwire

import (
	"net/http"

	"github.com/Agent-Field/codeaf/internal/factory/api"
)

// FeatureOrgFactoryAttach is the transport for attaching a shared Factory to
// the organization. Use factory.attach to verify and open the connection
// first. Send the attachment revision from factory.org_profile (zero if absent).
const FeatureOrgFactoryAttach = "factory.org_factory_attach"

type OrgFactoryAttachParams struct {
	OrgConn
	api.OrgFactoryPut
}

func init() {
	methods[FeatureOrgFactoryAttach] = orgMethod[OrgFactoryAttachParams, OrgProfile](FeatureOrgFactoryAttach, func(p OrgFactoryAttachParams) (OrgRequest, error) {
		if err := p.OrgFactoryPut.Check(); err != nil {
			return OrgRequest{}, Errorf(CodeBadParams, "%s", err)
		}
		return OrgRequest{Method: http.MethodPut, Path: "/v1/org/factory", Body: p.OrgFactoryPut}, nil
	})
}
