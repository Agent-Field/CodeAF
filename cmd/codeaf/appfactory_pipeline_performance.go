package main

import (
	"context"
	"net/url"

	"github.com/Agent-Field/codeaf/internal/appwire"
)

var _ appwire.FactoryPipelineRecorder = (*appBackend)(nil)

// FactoryPipelinePerformance is one GET of the factory's
// /v1/pipelines/performance as the connection's caller, so the factory counts
// only the repositories they can read.
func (b *appBackend) FactoryPipelinePerformance(ctx context.Context, p appwire.FactoryPipelinePerformanceParams) (appwire.FactoryPipelinePerformance, error) {
	out := appwire.FactoryPipelinePerformance{Factory: p.Factory}
	query := url.Values{"from": {p.From}, "to": {p.To}}
	if err := b.factoryHub().read(ctx, p.Factory, "/v1/pipelines/performance?"+query.Encode(), appFactorySmall, &out.PipelineRecords); err != nil {
		return appwire.FactoryPipelinePerformance{}, err
	}
	return out, nil
}
