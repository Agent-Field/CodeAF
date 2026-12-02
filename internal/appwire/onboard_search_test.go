package appwire

import (
	"slices"
	"testing"
)

// The invite preview's model-access fact is announced only by an engine that
// reaches factories; an engine without them says nothing about it.
func TestFactoryAccessModelAccessIsAnnouncedOnlyWithFactories(t *testing.T) {
	if h := withOnboardSearchFeatures(Hello{}, &fakeEngine{}); slices.Contains(h.Features, FeatureFactoryAccessModelAccess) {
		t.Fatalf("an engine with no factories announced %v", h.Features)
	}
	if h := withOnboardSearchFeatures(Hello{}, &factoryEngine{}); !slices.Contains(h.Features, FeatureFactoryAccessModelAccess) {
		t.Fatalf("a factory engine did not announce %s: %v", FeatureFactoryAccessModelAccess, h.Features)
	}
}
