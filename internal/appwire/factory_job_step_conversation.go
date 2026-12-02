package appwire

import (
	"context"
	"encoding/json"

	"github.com/Agent-Field/codeaf/internal/factory"
)

// ── factory.job_step_conversation: a step's conversation, from any factory ─
//
// factory.job_chats opens a step's chat as a conversation, which only the
// machine that ran the step can do. A factory whose workers send each finished
// round's conversation keeps it by job, step and round, so this reads a kept
// round from the factory itself, wherever the step ran. It is carried to
// GET /v1/jobs/{id}/steps/{step}/conversation.
//
// IT IS THE JOB'S OWN READ: the factory answers only a caller who may see the
// job (as its thread), and one who may not is told the job does not exist. A
// step or round with nothing kept is not_found; nothing is made up for it.

// FeatureFactoryJobStepConversation is announced in hello when the engine
// serves factory.job_step_conversation.
const FeatureFactoryJobStepConversation = "factory.job_step_conversation"

// FactoryJobStepConversationParams names one step of one job; Round picks a
// kept round (the newest when 0) and Cursor the page (a page's Next).
type FactoryJobStepConversationParams struct {
	Factory string `json:"factory"`
	Job     int    `json:"job"`
	Step    string `json:"step"`
	Round   int    `json:"round,omitempty"`
	Cursor  int    `json:"cursor,omitempty"`
}

// FactoryJobStepConversation is one page of one kept round: Rounds is every
// kept round of the step, oldest first; Entries start at Cursor; Next is the
// following page's cursor, absent at the round's end; Cut counts the round's
// oldest lines left out before it was kept.
type FactoryJobStepConversation struct {
	Factory string              `json:"factory"`
	Job     int                 `json:"job"`
	Step    string              `json:"step"`
	Round   int                 `json:"round"`
	Rounds  []int               `json:"rounds"`
	Entries []factory.StepEntry `json:"entries"`
	Cut     int                 `json:"cut,omitempty"`
	Cursor  int                 `json:"cursor"`
	Next    int                 `json:"next,omitempty"`
	// Messages are the messages people sent this step while it ran, with
	// whether its runner heard each, under hello factory.job_step_message;
	// absent when none was sent.
	Messages []factory.StepMessage `json:"messages,omitempty"`
}

// FactoryJobStepConversationReader is the engine's half of
// factory.job_step_conversation.
type FactoryJobStepConversationReader interface {
	FactoryJobStepConversation(ctx context.Context, p FactoryJobStepConversationParams) (FactoryJobStepConversation, error)
}

func withFactoryJobStepConversationFeature(hello Hello, e Engine) Hello {
	if _, ok := e.(Factory); !ok {
		return hello
	}
	if _, ok := e.(FactoryJobStepConversationReader); ok {
		hello = withFeature(hello, FeatureFactoryJobStepConversation)
	}
	return hello
}

func prepStepConversation(p *FactoryJobStepConversationParams) error {
	if err := checkJobTarget(&p.Factory, p.Job); err != nil {
		return err
	}
	var err error
	if p.Step, err = words("step", p.Step, MaxFactoryStepName, true); err != nil {
		return err
	}
	if p.Round < 0 {
		return Errorf(CodeBadParams, "round must be a round's number")
	}
	if p.Cursor < 0 {
		return Errorf(CodeBadParams, "cursor must be a page's next")
	}
	return nil
}

func init() {
	methods["factory.job_step_conversation"] = shaped[FactoryJobStepConversationParams, FactoryJobStepConversation](func(e Engine, raw json.RawMessage) (*FactoryJobStepConversation, error) {
		const name = "factory.job_step_conversation"
		r, ok := e.(FactoryJobStepConversationReader)
		if _, isFactory := e.(Factory); !ok || !isFactory {
			return nil, Errorf(CodeUnknownMethod, "this engine does not serve %s", name)
		}
		var p FactoryJobStepConversationParams
		if err := decodeStrict(name, raw, &p); err != nil {
			return nil, err
		}
		if err := prepStepConversation(&p); err != nil {
			return nil, err
		}
		ctx, cancel := factoryCall()
		defer cancel()
		out, err := r.FactoryJobStepConversation(ctx, p)
		if err != nil {
			return nil, err
		}
		return &out, nil
	})
}
