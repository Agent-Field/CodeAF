package appwire

import (
	"net/http"

	"github.com/Agent-Field/codeaf/internal/factory/api"
)

// ── factory.org_readiness: what an organization has in place ──────────────
//
//	factory.org_readiness  OrgConn -> OrgReadiness  GET /v1/org/readiness (operator)
//
// The operator's one read of an organization's setup before a factory is
// attached: who its server reaches GitHub as, the providers it keeps a model
// key for, where its agents run, and its enrolled runners
// ([api.OrgReadiness]). Only the operator reads it; anyone else is refused
// by the server.

// FeatureOrgReadiness is the hello word for factory.org_readiness.
const FeatureOrgReadiness = "org_readiness"

// OrgReadiness is the server's answer, passed through whole.
type OrgReadiness = api.OrgReadiness

func withOrgReadinessFeature(hello Hello, e Engine) Hello {
	if _, ok := e.(FactoryOrg); ok {
		hello = withFeature(hello, FeatureOrgReadiness)
	}
	return hello
}

func init() {
	methods["factory.org_readiness"] = filled(orgMethod[OrgConn, OrgReadiness]("factory.org_readiness", func(OrgConn) (OrgRequest, error) {
		return OrgRequest{Method: http.MethodGet, Path: "/v1/org/readiness"}, nil
	}), func(r *OrgReadiness) {
		if r.KeyProviders == nil {
			r.KeyProviders = []string{}
		}
	})
}
