package appwire

import (
	"context"
	"encoding/json"

	"github.com/Agent-Field/codeaf/internal/factory/api"
)

// ── THE OWNER APPROVES AN ACCEPTANCE THAT IS NOT THEIRS ─────────────────────
//
// factory.job_reapprove is the job page's Approve acceptance on a step marked
// needs_reapproval: the job landed on an acceptance the main agent gave, or
// one kept before the factory recorded who accepted, and only the owner's
// counts. It is carried to the factory's own typed route,
// POST /v1/jobs/{id}/reapprove, with the step and the version read.
//
// THE FACTORY DECIDES, INSIDE ITS WRITE: the caller must be the job's
// recorded person, the job must have landed, and the step must still wait for
// this approval. An agent is refused. This wire only refuses what can never
// be sent (no step, no exact version) and carries the answer back whole.

// FeatureFactoryJobReapprove is announced in hello when the engine serves
// factory.job_reapprove.
const FeatureFactoryJobReapprove = "factory.job_reapprove"

// JobActReapprove is the action a [FactoryJobActed] names for a re-approval.
const JobActReapprove = "reapprove"

// FactoryJobReapproveParams approves the acceptance on one step. Step and
// Expect.Version are required.
type FactoryJobReapproveParams struct {
	Factory string      `json:"factory"`
	Job     int         `json:"job"`
	Step    string      `json:"step"`
	Expect  *api.Expect `json:"expect"`
}

// FactoryReapprover is the engine's half of factory.job_reapprove. It makes at
// most one write to the factory.
type FactoryReapprover interface {
	FactoryJobReapprove(ctx context.Context, p FactoryJobReapproveParams) (FactoryJobActed, error)
}

func withFactoryJobReapproveFeature(hello Hello, e Engine) Hello {
	if _, ok := e.(Factory); !ok {
		return hello
	}
	if _, ok := e.(FactoryReapprover); ok {
		hello = withFeature(hello, FeatureFactoryJobReapprove)
	}
	return hello
}

func prepReapprove(p *FactoryJobReapproveParams) error {
	if err := checkJob(&p.Factory, p.Job, p.Expect); err != nil {
		return err
	}
	var err error
	p.Step, err = words("step", p.Step, MaxFactoryStepName, true)
	return err
}

func init() {
	methods["factory.job_reapprove"] = shaped[FactoryJobReapproveParams, FactoryJobActed](func(e Engine, raw json.RawMessage) (*FactoryJobActed, error) {
		const name = "factory.job_reapprove"
		r, ok := e.(FactoryReapprover)
		if _, isFactory := e.(Factory); !ok || !isFactory {
			return nil, Errorf(CodeUnknownMethod, "this engine does not serve %s", name)
		}
		var p FactoryJobReapproveParams
		if err := decodeStrict(name, raw, &p); err != nil {
			return nil, err
		}
		if err := prepReapprove(&p); err != nil {
			return nil, err
		}
		ctx, cancel := factoryCall()
		defer cancel()
		out, err := r.FactoryJobReapprove(ctx, p)
		if err != nil {
			return nil, err
		}
		return &out, nil
	})
}
