package appwire

import (
	"slices"
	"testing"
)

type recallValidationEngine struct {
	fakeEngine
	scopedKnowledgeRecall
}

func TestKnowledgeRecallRequiresAnExplicitScopeAndApproval(t *testing.T) {
	for _, tc := range []struct{ method, params string }{
		{"knowledge.recall", `{"question":"Where?","scope":{"space":"personal","pages":["relay"]}}`},
		{"knowledge.recall", `{"question":"Where?","quote":"q1","approve":true}`},
		{"knowledge.recall_estimate", `{"question":"Where?","scope":{"space":"personal","pages":[]}}`},
	} {
		m, ok := methods[tc.method]
		if !ok {
			t.Fatalf("%s missing", tc.method)
		}
		if _, err := m.call(&recallValidationEngine{}, []byte(tc.params)); wireCode(t, err) != CodeBadParams {
			t.Fatalf("%s with %s: %v", tc.method, tc.params, err)
		}
	}
}

// D2-L01: an organization's Library is asked whole when no pages are chosen;
// a Personal recall still names its pages.
func TestOrganizationRecallTakesNoChosenPagesAsTheWholeLibrary(t *testing.T) {
	for _, method := range []string{"org.library.recall_estimate", "org.library.recall"} {
		params := `{"connection":"fc_acme","question":"Which port?","scope":{"space":"organization","pages":[]},"quote":"q1","approve":true}`
		if _, err := methods[method].call(&recallValidationEngine{}, []byte(params)); err != nil && wireCode(t, err) == CodeBadParams {
			t.Fatalf("%s refused no pages: %v", method, err)
		}
	}
	if !slices.Contains(withFactoryOrgFeature(Hello{}, &orgAccessEngine{}).Features, FeatureOrgKnowledgeRecallWhole) {
		t.Fatal("hello does not say org.library.recall_whole")
	}
}
