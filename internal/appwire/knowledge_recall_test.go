package appwire

import "testing"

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
