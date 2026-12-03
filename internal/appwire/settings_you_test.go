package appwire

import (
	"slices"
	"testing"
)

type youEngine struct{ Engine }

func (youEngine) YouSettings() {}

func TestSettingsYouIsAnnouncedOnlyByAnEngineThatServesIt(t *testing.T) {
	if !slices.Contains(withYouSettingsFeature(Hello{}, youEngine{}).Features, FeatureSettingsYou) {
		t.Fatal("an engine serving you did not announce it")
	}
	if slices.Contains(withYouSettingsFeature(Hello{}, nil).Features, FeatureSettingsYou) {
		t.Fatal("an engine without you announced it")
	}
}
