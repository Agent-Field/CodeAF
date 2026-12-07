package appwire

import (
	"net/http"
	"net/url"
	"strings"

	"github.com/Agent-Field/codeaf/internal/factory/api"
)

// ── A STEP'S PER-MODEL ESTIMATE, FOR THE RERUN MENU ────────────────────────
//
// factory.step_model_estimates {factory, repo, step} reads, once, the
// factory's GET /v1/repos/{owner}/{repo}/step-estimates?step=S: per answering
// model, the median of what one finished try of step S cost in the
// repository, from the jobs the caller can see. Each estimate is labelled
// estimate: true with its basis {rounds, since}; it is history, never a
// quote. A model with no finished try there is absent, so the rerun menu
// shows a price only where there is history.

// FeatureFactoryRerunModelEstimate is announced in hello when the engine
// serves factory.step_model_estimates.
const FeatureFactoryRerunModelEstimate = "factory.rerun_model_estimate"

// MaxFactoryStepEstimateName is the longest step name the read sends.
const MaxFactoryStepEstimateName = 200

// FactoryStepModelEstimatesParams names one repository (owner/name) and one
// step by name.
type FactoryStepModelEstimatesParams struct {
	OrgConn
	Repo string `json:"repo"`
	Step string `json:"step"`
}

func withFactoryRerunModelEstimateFeature(hello Hello, e Engine) Hello {
	if _, ok := e.(Factory); !ok {
		return hello
	}
	if _, ok := e.(FactoryOrg); ok {
		hello = withFeature(hello, FeatureFactoryRerunModelEstimate)
	}
	return hello
}

func init() {
	const name = "factory.step_model_estimates"
	methods[name] = filled(orgMethod[FactoryStepModelEstimatesParams, api.StepModelEstimates](name, func(p FactoryStepModelEstimatesParams) (OrgRequest, error) {
		owner, repo, ok := strings.Cut(strings.TrimSpace(p.Repo), "/")
		if !ok || !repoOwnerPattern.MatchString(owner) || !repoNamePattern.MatchString(repo) ||
			owner == "." || owner == ".." || repo == "." || repo == ".." {
			return OrgRequest{}, Errorf(CodeBadParams, "repo must be owner/name")
		}
		step := strings.TrimSpace(p.Step)
		if step == "" || len(step) > MaxFactoryStepEstimateName {
			return OrgRequest{}, Errorf(CodeBadParams, "step is a step's name, at most %d bytes", MaxFactoryStepEstimateName)
		}
		return OrgRequest{Method: http.MethodGet, Path: "/v1/repos/" + owner + "/" + repo + "/step-estimates?" + url.Values{"step": {step}}.Encode()}, nil
	}), func(out *api.StepModelEstimates) { out.Models = nonNil(out.Models) })
}
