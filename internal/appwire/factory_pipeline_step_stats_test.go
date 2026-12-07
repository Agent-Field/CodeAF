package appwire

import (
	"slices"
	"testing"
)

// Only an engine that reads factories says pipeline reads carry step stats.
func TestPipelineStepStatsAnnouncedWithAFactory(t *testing.T) {
	if h := withFactoryPipelineStepStatsFeature(Hello{}, &fakeEngine{}); slices.Contains(h.Features, FeatureFactoryPipelineStepStats) {
		t.Fatal("an engine without factories announced step stats")
	}
	if h := withFactoryPipelineStepStatsFeature(Hello{}, &factoryEngine{}); !slices.Contains(h.Features, FeatureFactoryPipelineStepStats) {
		t.Fatal("a factory engine did not announce step stats")
	}
}
