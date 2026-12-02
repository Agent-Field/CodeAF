package serve

import (
	"net/url"
	"testing"

	"github.com/Agent-Field/codeaf/internal/factory"
)

// SIMILAR QUESTIONS SHARE WORDS: the closest comes first, an unrelated one is
// left out, and the search takes no query or cursor beside it.
func TestLibraryQuestionsSimilarToRanksBySharedWords(t *testing.T) {
	o := newWSOrg(t)
	const path = "/v1/library/questions"
	for _, q := range []string{"Can we refund a Team plan mid-year?", "Who owns the deployment checklist?", "How do refunds work for a Team plan?"} {
		o.do(t, "mia", "POST", path, -1, factory.OrgLibraryQuestionNew{Question: q}, 201, nil)
	}
	var got factory.OrgLibraryQuestions
	o.do(t, "santosh", "GET", path+"?similar_to="+url.QueryEscape("refund for a Team plan"), -1, nil, 200, &got)
	if len(got.Questions) != 2 || got.Questions[0].Question != "Can we refund a Team plan mid-year?" || got.Questions[0].Shared != 3 || got.Next != "" {
		t.Fatalf("similar = %+v", got)
	}
	o.do(t, "santosh", "GET", path+"?similar_to=refund&query=x", -1, nil, 422, nil)
}
