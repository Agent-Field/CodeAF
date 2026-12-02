package appwire

import "testing"

// EVERY STEP SAYS WHAT PASSED IT (Design 2 F02): a factory engine announces
// it; an engine with no factory does not.
func TestStepPassedAnyIsAnnouncedByAFactoryEngine(t *testing.T) {
	if h := withFactoryStepPassedAnyFeature(Hello{}, &fakeEngine{}); len(h.Features) != 0 {
		t.Fatalf("an engine with no factory announced %v", h.Features)
	}
	if h := withFactoryStepPassedAnyFeature(Hello{}, &factoryEngine{}); len(h.Features) != 1 || h.Features[0] != FeatureFactoryStepPassedAny {
		t.Fatalf("announced %v", h.Features)
	}
}
