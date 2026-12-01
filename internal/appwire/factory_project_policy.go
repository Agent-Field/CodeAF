package appwire

import (
	"net/http"

	"github.com/Agent-Field/codeaf/internal/factory/api"
)

// FeatureProjectFactoryPolicy advertises project merge restrictions.
const FeatureProjectFactoryPolicy = "project_factory_policy"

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
		if p.Rev == nil && p.MergePolicy == "" {
			return OrgRequest{Method: http.MethodGet, Path: path}, nil
		}
		if p.Rev == nil {
			return OrgRequest{}, Errorf(CodeBadParams, "rev is required")
		}
		if p.MergePolicy != api.ProjectMergeInherit && p.MergePolicy != api.ProjectMergeManualOnly {
			return OrgRequest{}, Errorf(CodeBadParams, "merge_policy must be inherit or manual_only")
		}
		rev, err := orgRev(*p.Rev, false)
		return OrgRequest{Method: http.MethodPut, Path: path, IfMatch: rev, Body: p.ProjectFactoryPolicyPut}, err
	})
}
