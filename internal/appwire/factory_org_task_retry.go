package appwire

import "github.com/Agent-Field/codeaf/internal/factory/api"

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
