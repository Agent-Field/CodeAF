package appwire

import (
	"net/http"

	"github.com/Agent-Field/codeaf/internal/factory/api"
)

// FeatureProjectFactoryPolicy advertises project merge restrictions.
const FeatureProjectFactoryPolicy = "project_factory_policy"

// FeatureProjectProofRouting advertises policy recipients and the proof delivery read.
const FeatureProjectProofRouting = "project_proof_routing"

type projectFactoryPolicyParams struct {
	OrgWorkstreamParams
	Rev *int `json:"rev"`
	api.ProjectFactoryPolicyPut
}

func init() {
	const name = "project.factory_policy"
	methods[name] = orgMethod[projectFactoryPolicyParams, api.ProjectFactoryPolicy](name, func(p projectFactoryPolicyParams) (OrgRequest, error) {
		path, err := orgWorkstreamPath(p.ID)
		if err != nil {
			return OrgRequest{}, err
		}
		path += "/factory-policy"
		if p.Rev == nil && p.MergePolicy == "" && p.ProofRecipients == nil {
			return OrgRequest{Method: http.MethodGet, Path: path}, nil
		}
		if p.Rev == nil {
			return OrgRequest{}, Errorf(CodeBadParams, "rev is required")
		}
		if err := p.ProjectFactoryPolicyPut.Validate(); err != nil {
			return OrgRequest{}, Errorf(CodeBadParams, "%s", err.Error())
		}
		rev, err := orgRev(*p.Rev, false)
		return OrgRequest{Method: http.MethodPut, Path: path, IfMatch: rev, Body: p.ProjectFactoryPolicyPut}, err
	})
	const proofs = "project.factory_proofs"
	methods[proofs] = orgMethod[OrgWorkstreamParams, api.ProjectFactoryProofs](proofs, func(p OrgWorkstreamParams) (OrgRequest, error) {
		path, err := orgWorkstreamPath(p.ID)
		return OrgRequest{Method: http.MethodGet, Path: path + "/factory-proofs"}, err
	})
}
