package api

import (
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
)

// FeatureStepModelEstimates is in the factory's features when
// GET /v1/repos/{owner}/{repo}/step-estimates?step=S answers.
const FeatureStepModelEstimates = "step_model_estimates"

// StepModelEstimates is GET /v1/repos/{owner}/{repo}/step-estimates?step=S:
// per answering model, what one finished try of step S will likely cost in
// the repository, from the finished tries of the jobs the caller can see.
// Models is a list, never null; a model with no history is absent.
type StepModelEstimates struct {
	Factory Factory             `json:"factory"`
	Repo    string              `json:"repo"`
	Step    string              `json:"step"`
	Models  []StepModelEstimate `json:"models"`
}

// StepModelEstimate is one model's estimate for one try of the step.
type StepModelEstimate struct {
	Model    string             `json:"model"`
	Estimate ModelRoundEstimate `json:"estimate"`
}

// ModelRoundEstimate is the median of the step's finished tries on the model.
// Estimate is always true: it is history, never a quote. Basis is how many
// tries it read and the first one's end.
type ModelRoundEstimate struct {
	USD      float64            `json:"usd"`
	Estimate bool               `json:"estimate"`
	Basis    ModelEstimateBasis `json:"basis"`
}

// ModelEstimateBasis is what a [ModelRoundEstimate] was reckoned from.
type ModelEstimateBasis struct {
	Rounds int       `json:"rounds"`
	Since  time.Time `json:"since,omitzero"`
}

// FromStepModelEstimates is the wire's words for [factory.StepModelEstimates].
func FromStepModelEstimates(in []factory.StepModelEstimate) []StepModelEstimate {
	out := make([]StepModelEstimate, 0, len(in))
	for _, e := range in {
		out = append(out, StepModelEstimate{Model: e.Model, Estimate: ModelRoundEstimate{USD: e.USD, Estimate: true,
			Basis: ModelEstimateBasis{Rounds: e.Rounds, Since: e.Since}}})
	}
	return out
}
