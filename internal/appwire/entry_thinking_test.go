package appwire

import "testing"

// AN ANSWER'S THINKING TIME IS ANNOUNCED (Design 2 F02/F03): an engine that
// times its agents' thinking says so; one that does not stays silent.
func TestEntryThinkingTimeIsAnnouncedByAnEngineThatTimesIt(t *testing.T) {
	if h := withEntryThinkingFeature(Hello{}, &fakeEngine{}); len(h.Features) != 0 {
		t.Fatalf("an engine that does not time thinking announced %v", h.Features)
	}
	if h := withEntryThinkingFeature(Hello{}, &thinkingTimer{}); len(h.Features) != 1 || h.Features[0] != FeatureEntryThinkingMS {
		t.Fatalf("announced %v", h.Features)
	}
}

type thinkingTimer struct{ fakeEngine }

func (*thinkingTimer) TimesEntryThinking() bool { return true }
