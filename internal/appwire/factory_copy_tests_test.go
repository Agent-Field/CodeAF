package appwire

import (
	"slices"
	"testing"
)

func TestHelloAnnouncesCopyTestsForAFactoryEngine(t *testing.T) {
	if slices.Contains(helloFeatures(t, &fakeEngine{}), FeatureFactoryCopyTests) {
		t.Fatal("an engine with no factory announced copy tests")
	}
	if !slices.Contains(helloFeatures(t, &factoryEngine{}), FeatureFactoryCopyTests) {
		t.Fatalf("hello is missing %q", FeatureFactoryCopyTests)
	}
}
