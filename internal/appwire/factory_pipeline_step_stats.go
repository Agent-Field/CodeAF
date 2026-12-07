package appwire

// FeatureFactoryPipelineStepStats is announced in hello when factory.pipeline
// may carry pipeline.step_stats and pipeline.step_stats_days: how each step
// did on the repository's jobs the caller may see over the last 30 days. A
// factory that predates it leaves both absent.
const FeatureFactoryPipelineStepStats = "factory.pipeline_step_stats"

func withFactoryPipelineStepStatsFeature(hello Hello, e Engine) Hello {
	if _, ok := e.(Factory); ok {
		hello = withFeature(hello, FeatureFactoryPipelineStepStats)
	}
	return hello
}
