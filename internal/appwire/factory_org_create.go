package appwire

import "context"

const FeatureOrgCreateLocal = "org_create_local"

type OrgCreateLocalParams struct {
	Name string `json:"name"`
}

type OrgCreateLocalResult struct {
	Connection string `json:"connection"`
}

type LocalOrganizationCreator interface {
	CreateLocalOrganization(context.Context, string) (OrgCreateLocalResult, error)
}

func init() {
	methods["factory.org_create_local"] = typed(func(e Engine, p OrgCreateLocalParams) (*OrgCreateLocalResult, error) {
		creator, ok := e.(LocalOrganizationCreator)
		if !ok {
			return nil, Errorf(CodeUnknownMethod, "this engine cannot create an organization on this computer")
		}
		ctx, cancel := factoryCall()
		defer cancel()
		out, err := creator.CreateLocalOrganization(ctx, p.Name)
		return &out, err
	})
}

const FeatureOrgRecoverOwner = "org_recover_owner"

type LocalOrganizationOwnerRecoverer interface {
	RecoverLocalOrganizationOwner(context.Context, string) error
}

func init() {
	methods["factory.org_recover_owner"] = typed(func(e Engine, p struct {
		Factory string `json:"factory"`
	}) (*Empty, error) {
		recoverer, ok := e.(LocalOrganizationOwnerRecoverer)
		if !ok {
			return nil, Errorf(CodeUnknownMethod, "this engine cannot recover an organization owner")
		}
		ctx, cancel := factoryCall()
		defer cancel()
		return &Empty{}, recoverer.RecoverLocalOrganizationOwner(ctx, p.Factory)
	})
}
