package appwire

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
)

// ── factory.pipeline_performance: each pipeline's record, by the factory ────
//
// factory.pipeline_performance {factory, from, to} reads the factory's
// GET /v1/pipelines/performance: for each pipeline (a repository and a
// pipeline name) the jobs that ended over the factory's own calendar days,
// from and to inclusive (YYYY-MM-DD, at most [factory.SpendDaysMax] days),
// how many merged, the median spend and the median time to a finished proof
// step, and the steps where the others stopped. Only repositories the caller
// can read are counted.
//
// IT IS THE FACTORY'S RECORD, read from the job documents it keeps for every
// runner. A job counts on the day it ended; [api.PipelineRecords] states
// which jobs count, and that the record is of a pipeline's name, not of one
// version of its file.

// FeatureFactoryPipelinePerformance is announced in hello when the engine
// serves factory.pipeline_performance.
const FeatureFactoryPipelinePerformance = "factory.pipeline_performance"

// FactoryPipelinePerformanceParams names one factory and a range of its days.
type FactoryPipelinePerformanceParams struct {
	Factory string `json:"factory"`
	From    string `json:"from"`
	To      string `json:"to"`
}

// FactoryPipelinePerformance is the factory's answer with the connection it
// came from.
type FactoryPipelinePerformance struct {
	Factory string `json:"factory"`
	api.PipelineRecords
}

// FactoryPipelineRecorder is the engine's half of factory.pipeline_performance.
type FactoryPipelineRecorder interface {
	FactoryPipelinePerformance(ctx context.Context, p FactoryPipelinePerformanceParams) (FactoryPipelinePerformance, error)
}

func withFactoryPipelinePerformanceFeature(hello Hello, e Engine) Hello {
	if _, ok := e.(Factory); !ok {
		return hello
	}
	if _, ok := e.(FactoryPipelineRecorder); ok {
		hello = withFeature(hello, FeatureFactoryPipelinePerformance)
	}
	return hello
}

func init() {
	const name = "factory.pipeline_performance"
	methods[name] = shaped[FactoryPipelinePerformanceParams, FactoryPipelinePerformance](func(e Engine, raw json.RawMessage) (*FactoryPipelinePerformance, error) {
		s, ok := e.(FactoryPipelineRecorder)
		if _, isFactory := e.(Factory); !ok || !isFactory {
			return nil, Errorf(CodeUnknownMethod, "this engine does not serve %s", name)
		}
		var p FactoryPipelinePerformanceParams
		if err := decodeStrict(name, raw, &p); err != nil {
			return nil, err
		}
		id, err := factoryID(p.Factory)
		if err != nil {
			return nil, err
		}
		p.Factory, p.From, p.To = id, strings.TrimSpace(p.From), strings.TrimSpace(p.To)
		// The factory reads the days in its own zone; the bounds do not depend on it.
		if _, _, err := factory.SpendRange(p.From, p.To, time.UTC); err != nil {
			return nil, Errorf(CodeBadParams, "%s", err.Error())
		}
		ctx, cancel := factoryCall()
		defer cancel()
		out, err := s.FactoryPipelinePerformance(ctx, p)
		if err != nil {
			return nil, err
		}
		if out.Pipelines == nil {
			out.Pipelines = []api.PipelineRecord{}
		}
		return &out, nil
	})
}
