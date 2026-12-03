package appwire

import "testing"

// A STEP'S ENDED CHECKS ARE ANNOUNCED (Design 2 F03) by a factory engine.
func TestStepCheckResultsAreAnnouncedByAFactoryEngine(t *testing.T) {
	if h := withFactoryStepCheckResultsFeature(Hello{}, &fakeEngine{}); len(h.Features) != 0 {
		t.Fatalf("an engine with no factory announced %v", h.Features)
	}
	if h := withFactoryStepCheckResultsFeature(Hello{}, &factoryEngine{}); len(h.Features) != 1 || h.Features[0] != FeatureFactoryStepCheckResults {
		t.Fatalf("announced %v", h.Features)
	}
}
