package appwire

import (
	"encoding/json"
	"fmt"
	"net/http"

	"github.com/Agent-Field/codeaf/internal/factory/api"
)

const FeatureWorkstreamTaskRetry = "workstream_task_retry"

type orgTaskRetryParams struct {
	orgTaskActionParams
	api.TaskRetry
}

func init() {
	const estimate = "workstream.tasks.retry_estimate"
	methods[estimate] = orgMethod[orgTaskRetryParams, api.TaskRetryEstimate](estimate, func(p orgTaskRetryParams) (OrgRequest, error) {
		return p.request("retry/estimate", p.TaskRetry)
	})
	const retry = "workstream.tasks.retry"
	methods[retry] = orgMethod[orgTaskRetryParams, api.TaskRetryResult](retry, func(p orgTaskRetryParams) (OrgRequest, error) {
		return p.request("retry", p.TaskRetry)
	})
}

const FeatureFactoryJobRetry = "factory_job_retry"

type orgJobRetryParams struct {
	OrgConn
	Job int `json:"job"`
	api.JobRetry
}

func (p orgJobRetryParams) request(path string) (OrgRequest, error) {
	if p.Job < 1 || p.Rev == nil || *p.Rev < 1 {
		return OrgRequest{}, Errorf(CodeBadParams, "job and rev are required")
	}
	return OrgRequest{Method: http.MethodPost, Path: fmt.Sprintf("/v1/jobs/%d/%s", p.Job, path), Body: p.JobRetry}, nil
}

func init() {
	const estimate = "factory.job_retry_estimate"
	methods[estimate] = orgMethod[orgJobRetryParams, api.TaskRetryEstimate](estimate, func(p orgJobRetryParams) (OrgRequest, error) {
		return p.request("retry/estimate")
	})
	const retry = "factory.job_retry"
	methods[retry] = orgMethod[orgJobRetryParams, json.RawMessage](retry, func(p orgJobRetryParams) (OrgRequest, error) {
		return p.request("retry")
	})
}

const FeatureWorkstreamTaskRetryOnFiles = "workstream_task_retry_on_files"

type orgTaskRetryOnFilesParams struct {
	orgTaskActionParams
	api.TaskRetryOnFiles
}

func init() {
	const method = "workstream.tasks.retry_on_files"
	methods[method] = orgMethod[orgTaskRetryOnFilesParams, api.TaskRetryTriggerState](method, func(p orgTaskRetryOnFilesParams) (OrgRequest, error) {
		return p.request("retry_on_files", p.TaskRetryOnFiles)
	})
}

// FeatureFactoryProofSendBack is the quoted native proof revision flow.
const FeatureFactoryProofSendBack = "factory.proof_send_back"

type FactoryProofSendBackParams struct {
	OrgConn
	Job int `json:"job"`
	api.ProofSendBack
}

func (p FactoryProofSendBackParams) request(path string) (OrgRequest, error) {
	if p.Job < 1 || p.Rev == nil || *p.Rev < 1 {
		return OrgRequest{}, Errorf(CodeBadParams, "job and rev are required")
	}
	return OrgRequest{Method: http.MethodPost, Path: fmt.Sprintf("/v1/jobs/%d/proof/send-back%s", p.Job, path), Body: p.ProofSendBack}, nil
}

func init() {
	const estimate = "factory.proof_send_back_estimate"
	methods[estimate] = orgMethod[FactoryProofSendBackParams, api.TaskRetryEstimate](estimate, func(p FactoryProofSendBackParams) (OrgRequest, error) {
		return p.request("/estimate")
	})
	methods[FeatureFactoryProofSendBack] = orgMethod[FactoryProofSendBackParams, api.ActionResult](FeatureFactoryProofSendBack, func(p FactoryProofSendBackParams) (OrgRequest, error) {
		return p.request("")
	})
}
