package appwire

import "testing"

// WHO STARTED A JOB IS ANNOUNCED (Design 2 F06/F01): a factory engine says its
// jobs carry started_by; an engine with no factory does not.
func TestJobStartedByIsAnnouncedByAFactoryEngine(t *testing.T) {
	if h := withFactoryJobStartedByFeature(Hello{}, &fakeEngine{}); len(h.Features) != 0 {
		t.Fatalf("an engine with no factory announced %v", h.Features)
	}
	if h := withFactoryJobStartedByFeature(Hello{}, &factoryEngine{}); len(h.Features) != 1 || h.Features[0] != FeatureFactoryJobStartedBy {
		t.Fatalf("announced %v", h.Features)
	}
}
