package appwire

import (
	"slices"
	"strings"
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

// search.all's searched counts are announced only by an engine that serves
// local search; the count rides through the reply's byte budget untouched.
func TestSearchAllSearchedIsAnnouncedAndSurvivesTheByteBudget(t *testing.T) {
	if h := withOnboardSearchFeatures(Hello{}, &factoryEngine{}); slices.Contains(h.Features, FeatureSearchAllSearched) {
		t.Fatalf("an engine with no local search announced %v", h.Features)
	}
	if h := withOnboardSearchFeatures(Hello{}, searchMatchEngine{}); !slices.Contains(h.Features, FeatureSearchAllSearched) {
		t.Fatalf("a local search engine did not announce %s: %v", FeatureSearchAllSearched, h.Features)
	}
	n := 7
	huge := make([]Hit, 0, 400)
	for i := 0; i < 400; i++ {
		huge = append(huge, Hit{Kind: HitMessage, ID: "m", Title: "t", Excerpt: strings.Repeat("x", 4000), Rank: i + 1})
	}
	out, err := buildSearchReply([]HitGroup{{Kind: HitAgent, Hits: []Hit{}, Searched: &n}, {Kind: HitMessage, Hits: huge}}, "x", false)
	if err != nil {
		t.Fatal(err)
	}
	if !out.Truncated || out.Groups[0].Searched == nil || *out.Groups[0].Searched != 7 || out.Groups[1].Searched != nil {
		t.Fatalf("searched counts after the byte budget: %+v", out.Groups)
	}
}

// The lasting invite provenance rides factory.org_welcome, so only an engine
// that reaches organizations announces it.
func TestOrgWelcomeProvenanceIsAnnouncedOnlyWithOrganizations(t *testing.T) {
	if h := withOnboardSearchFeatures(Hello{}, &fakeEngine{}); slices.Contains(h.Features, FeatureOrgWelcomeProvenance) {
		t.Fatalf("an engine with no organizations announced %v", h.Features)
	}
	if h := withOnboardSearchFeatures(Hello{}, &factoryEngine{}); slices.Contains(h.Features, FeatureOrgWelcomeProvenance) {
		t.Fatalf("a factory engine with no organization calls announced %v", h.Features)
	}
	if h := withOnboardSearchFeatures(Hello{}, &orgTaskActionEngine{}); !slices.Contains(h.Features, FeatureOrgWelcomeProvenance) {
		t.Fatalf("an organization engine did not announce %s: %v", FeatureOrgWelcomeProvenance, h.Features)
	}
}

// A first message's reads are announced only by an engine that keeps a
// message's reads at all.
func TestCreateReadsIsAnnouncedOnlyWithMessageReads(t *testing.T) {
	if h := withOnboardSearchFeatures(Hello{}, &fakeEngine{}); slices.Contains(h.Features, FeatureCreateReads) {
		t.Fatalf("an engine that keeps no reads announced %v", h.Features)
	}
	if h := withOnboardSearchFeatures(Hello{}, &messageEngine{}); !slices.Contains(h.Features, FeatureCreateReads) {
		t.Fatalf("an engine that keeps reads did not announce %s: %v", FeatureCreateReads, h.Features)
	}
}
