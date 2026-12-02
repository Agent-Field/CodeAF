package appwire

import (
	"context"
	"encoding/json"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
)

// ── A BACKLOG JOB'S START, SET IN ADVANCE ───────────────────────────────────
//
// factory.job_schedule_start {factory, job, at?, label?, expect} carries to the
// factory's POST /v1/jobs/{id}/schedule_start. With `at` (RFC 3339, ahead of
// now and within a year) it sets the job's scheduled start; without, it takes
// it off. The factory decides inside its write: only who may start the job
// (its person, or anyone while it has none) sets one, and only on a Backlog
// job that never ran. When it is due the factory starts the job as the setter,
// once. Jobs carry `scheduled_start {at, label?, by}` while one waits.

// FeatureFactoryJobScheduledStart is announced when the engine serves
// factory.job_schedule_start and jobs carry scheduled_start.
const FeatureFactoryJobScheduledStart = "factory.job_scheduled_start"

// JobActScheduleStart is the action a [FactoryJobActed] names for it.
const JobActScheduleStart = "schedule_start"

// FactoryJobScheduleStartParams sets or clears one job's scheduled start.
type FactoryJobScheduleStartParams struct {
	Factory string      `json:"factory"`
	Job     int         `json:"job"`
	At      *time.Time  `json:"at,omitempty"`
	Label   string      `json:"label,omitempty"`
	Expect  *api.Expect `json:"expect"`
}

// FactoryStartScheduler is the engine's half of factory.job_schedule_start.
type FactoryStartScheduler interface {
	FactoryJobScheduleStart(ctx context.Context, p FactoryJobScheduleStartParams) (FactoryJobActed, error)
}

func withFactoryJobScheduledStartFeature(hello Hello, e Engine) Hello {
	if _, ok := e.(Factory); !ok {
		return hello
	}
	if _, ok := e.(FactoryStartScheduler); ok {
		hello = withFeature(hello, FeatureFactoryJobScheduledStart)
	}
	return hello
}

func init() {
	const name = "factory.job_schedule_start"
	methods[name] = shaped[FactoryJobScheduleStartParams, FactoryJobActed](func(e Engine, raw json.RawMessage) (*FactoryJobActed, error) {
		s, ok := e.(FactoryStartScheduler)
		if _, isFactory := e.(Factory); !ok || !isFactory {
			return nil, Errorf(CodeUnknownMethod, "this engine does not serve %s", name)
		}
		var p FactoryJobScheduleStartParams
		if err := decodeStrict(name, raw, &p); err != nil {
			return nil, err
		}
		if err := checkJob(&p.Factory, p.Job, p.Expect); err != nil {
			return nil, err
		}
		if p.At == nil && p.Label != "" {
			return nil, Errorf(CodeBadParams, "label belongs with at")
		}
		if p.At != nil {
			label, err := factory.CheckScheduledStart(*p.At, p.Label, time.Now())
			if err != nil {
				return nil, Errorf(CodeBadParams, "%s", err.Error())
			}
			p.Label = label
		}
		ctx, cancel := factoryCall()
		defer cancel()
		out, err := s.FactoryJobScheduleStart(ctx, p)
		if err != nil {
			return nil, err
		}
		return &out, nil
	})
}
