package appwire

import (
	"context"
	"encoding/json"
	"strings"
)

// FeatureFactoryAcceptStep advertises the person's accept of a stuck step.
const FeatureFactoryAcceptStep = "factory.accept_step"

const featureAcceptStepQuestion = "factory.accept_step.question_id"

type FactoryAcceptStepParams struct {
	FactoryJobActionParams
	QuestionID string `json:"question_id,omitempty"`
}

// FactoryStepAccepter is separate so older engines do not advertise the door.
type FactoryStepAccepter interface {
	FactoryJobAcceptStep(context.Context, FactoryAcceptStepParams) (FactoryJobActed, error)
}

func withFactoryAcceptStepFeature(hello Hello, e Engine) Hello {
	if _, ok := e.(Factory); ok {
		if _, ok := e.(FactoryStepAccepter); ok {
			return withFeature(withFeature(hello, FeatureFactoryAcceptStep), featureAcceptStepQuestion)
		}
	}
	return hello
}

func init() {
	methods["factory.job_accept_step"] = shaped[FactoryAcceptStepParams, FactoryJobActed](func(e Engine, raw json.RawMessage) (*FactoryJobActed, error) {
		a, ok := e.(FactoryStepAccepter)
		if _, factoryOK := e.(Factory); !ok || !factoryOK {
			return nil, Errorf(CodeUnknownMethod, "this engine does not serve factory.job_accept_step")
		}
		var p FactoryAcceptStepParams
		if err := decodeStrict("factory.job_accept_step", raw, &p); err != nil {
			return nil, err
		}
		if err := prepAction(&p.FactoryJobActionParams); err != nil {
			return nil, err
		}
		p.QuestionID = strings.TrimSpace(p.QuestionID)
		if len(p.QuestionID) > 256 {
			return nil, Errorf(CodeBadParams, "question_id is too long")
		}
		ctx, cancel := factoryCall()
		defer cancel()
		out, err := a.FactoryJobAcceptStep(ctx, p)
		return &out, err
	})
}
