package appwire

import (
	"context"
	"encoding/json"

	"github.com/Agent-Field/codeaf/internal/factory"
)

// ── factory.job_step_message: a person's words to a running step ─────────
//
// The job page's composer on a step, for a job on any attached factory. A
// step's chat lives on the runner running it, so the words are carried to the
// factory's POST /v1/jobs/{id}/step_message, which keeps them on the job until
// that runner hears them on its next beat; the step's conversation then
// carries them, and factory.job_step_conversation's messages say whether the
// step heard each one.
//
// THE FACTORY DECIDES WHO MAY: the same people who may reply to the job's
// manager (its person, an editor of its workstream, the operator), under the
// job's chat rule. A step that is not running now is refused (conflict).

// FeatureFactoryJobStepMessage is announced in hello when the engine serves
// factory.job_step_message (and factory.job_step_conversation's messages).
const FeatureFactoryJobStepMessage = "factory.job_step_message"

// MaxStepMessageBytes is the longest message a step takes
// ([factory.MessageTextMost]).
const MaxStepMessageBytes = factory.MessageTextMost

// FactoryJobStepMessageParams is words for one step of one job.
type FactoryJobStepMessageParams struct {
	Round   int    `json:"round,omitempty"` // Zero for senders targeting the current round.
	Factory string `json:"factory"`
	Job     int    `json:"job"`
	Step    string `json:"step"`
	Text    string `json:"text"`
}

// FactoryJobStepMessageSent answers a message the factory took: ID is the
// message, pending until the step's runner says whether it heard it.
type FactoryJobStepMessageSent struct {
	Factory string `json:"factory"`
	Job     int    `json:"job"`
	Step    string `json:"step"`
	ID      string `json:"id"`
}

// FactoryJobStepMessenger is the engine's half of factory.job_step_message.
// It makes at most one write to the factory.
type FactoryJobStepMessenger interface {
	FactoryJobStepMessage(ctx context.Context, p FactoryJobStepMessageParams) (FactoryJobStepMessageSent, error)
}

func withFactoryJobStepMessageFeature(hello Hello, e Engine) Hello {
	if _, ok := e.(Factory); !ok {
		return hello
	}
	if _, ok := e.(FactoryJobStepMessenger); ok {
		hello = withFeature(hello, FeatureFactoryJobStepMessage)
	}
	return hello
}

func prepStepMessage(p *FactoryJobStepMessageParams) error {
	if err := checkJobTarget(&p.Factory, p.Job); err != nil {
		return err
	}
	var err error
	if p.Step, err = words("step", p.Step, MaxFactoryStepName, true); err != nil {
		return err
	}
	if p.Text, err = words("text", p.Text, MaxStepMessageBytes, true); err != nil {
		return err
	}
	if len(p.Text) > MaxStepMessageBytes {
		return Errorf(CodeBadParams, "text is at most %d bytes", MaxStepMessageBytes)
	}
	return nil
}

func init() {
	methods["factory.job_step_message"] = shaped[FactoryJobStepMessageParams, FactoryJobStepMessageSent](func(e Engine, raw json.RawMessage) (*FactoryJobStepMessageSent, error) {
		const name = "factory.job_step_message"
		m, ok := e.(FactoryJobStepMessenger)
		if _, isFactory := e.(Factory); !ok || !isFactory {
			return nil, Errorf(CodeUnknownMethod, "this engine does not serve %s", name)
		}
		var p FactoryJobStepMessageParams
		if err := decodeStrict(name, raw, &p); err != nil {
			return nil, err
		}
		if err := prepStepMessage(&p); err != nil {
			return nil, err
		}
		ctx, cancel := factoryCall()
		defer cancel()
		out, err := m.FactoryJobStepMessage(ctx, p)
		if err != nil {
			return nil, err
		}
		return &out, nil
	})
}
