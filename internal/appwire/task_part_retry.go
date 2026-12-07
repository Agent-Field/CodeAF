package appwire

import "time"

const FeatureTaskPartRetry = "task_part_retry"

type TaskPartRetryParams struct {
	ID       string  `json:"id"`
	PartID   string  `json:"part_id"`
	Revision string  `json:"rev,omitempty"`
	CapUSD   float64 `json:"cap_usd"`
	QuoteID  string  `json:"quote_id,omitempty"`
}

type TaskPartRetryResult struct {
	Revision  string            `json:"rev"`
	Model     string            `json:"model"`
	QuoteID   string            `json:"quote_id,omitempty"`
	USD       float64           `json:"usd"`
	ExpiresAt *time.Time        `json:"expires_at,omitempty"`
	Attempt   string            `json:"attempt,omitempty"`
	Siblings  []TaskPartOutcome `json:"siblings"`
}

type TaskPartOutcome struct {
	ID     string `json:"id"`
	State  string `json:"state"`
	Result string `json:"result,omitempty"`
	Error  string `json:"error,omitempty"`
}

type TaskPartRetrier interface {
	RerunTaskPart(TaskPartRetryParams, bool) (TaskPartRetryResult, error)
}

func withTaskPartRetry(hello Hello, e Engine) Hello {
	if _, ok := e.(TaskPartRetrier); ok {
		return withFeature(hello, FeatureTaskPartRetry)
	}
	return hello
}

func init() {
	for _, entry := range []struct {
		method   string
		estimate bool
	}{{"tasks.rerun_part_estimate", true}, {"tasks.rerun_part", false}} {
		methods[entry.method] = typed(func(e Engine, p TaskPartRetryParams) (*TaskPartRetryResult, error) {
			engine, ok := e.(TaskPartRetrier)
			if !ok {
				return nil, Errorf(CodeUnknownMethod, "%s is unavailable", entry.method)
			}
			if p.ID == "" || p.PartID == "" || p.CapUSD <= 0 || (!entry.estimate && (p.Revision == "" || p.QuoteID == "")) {
				return nil, Errorf(CodeBadParams, "name the run, part, cap and approved revision and quote for a retry")
			}
			out, err := engine.RerunTaskPart(p, entry.estimate)
			return &out, err
		})
	}
}
