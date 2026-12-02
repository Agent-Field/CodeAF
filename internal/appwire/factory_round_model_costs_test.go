package appwire

import (
	"slices"
	"testing"
)

// A factory engine announces that its jobs' tries name what each model cost.
func TestHelloAnnouncesRoundModelCosts(t *testing.T) {
	if !slices.Contains(withFactoryRoundModelCostsFeature(Hello{}, &factoryEngine{}).Features, FeatureFactoryRoundModelCosts) {
		t.Fatal("a factory engine does not announce factory.round_model_costs")
	}
	if slices.Contains(withFactoryRoundModelCostsFeature(Hello{}, &fakeEngine{}).Features, FeatureFactoryRoundModelCosts) {
		t.Fatal("an engine without a factory announces factory.round_model_costs")
	}
}
