package appwire

import "testing"

// WHO KEEPS A REPOSITORY IS ANNOUNCED (Design 2 F05) by a factory engine.
func TestRepoKeeperIsAnnouncedByAFactoryEngine(t *testing.T) {
	if h := withFactoryRepoKeeperFeature(Hello{}, &fakeEngine{}); len(h.Features) != 0 {
		t.Fatalf("an engine with no factory announced %v", h.Features)
	}
	if h := withFactoryRepoKeeperFeature(Hello{}, &factoryEngine{}); len(h.Features) != 1 || h.Features[0] != FeatureFactoryRepoKeeper {
		t.Fatalf("announced %v", h.Features)
	}
}
