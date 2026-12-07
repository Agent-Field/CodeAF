package appwire

import "testing"

// A FANNED-OUT STEP'S COPIES ARE ANNOUNCED (Design 2 F01): a factory engine
// says its jobs' steps carry copies; an engine with no factory does not.
func TestStepCopiesAreAnnouncedByAFactoryEngine(t *testing.T) {
	if h := withFactoryStepCopiesFeature(Hello{}, &fakeEngine{}); len(h.Features) != 0 {
		t.Fatalf("an engine with no factory announced %v", h.Features)
	}
	if h := withFactoryStepCopiesFeature(Hello{}, &factoryEngine{}); len(h.Features) != 1 || h.Features[0] != FeatureFactoryStepCopies {
		t.Fatalf("announced %v", h.Features)
	}
}
