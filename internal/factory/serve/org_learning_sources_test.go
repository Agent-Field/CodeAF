package serve

import (
	"context"
	"net/http"
	"slices"
	"testing"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
	"github.com/Agent-Field/codeaf/internal/modelsource"
)

// D2-L05: a learned page waiting for review says what it was read from, the
// records of the call that wrote it, to the operator who reviews it only.
func TestALearnedPageSaysWhatItWasReadFromToTheOperator(t *testing.T) {
	o := newWSOrg(t)
	if _, err := o.st.SetOrgKey(modelsource.DefaultID, "fixture", "owner", ""); err != nil {
		t.Fatal(err)
	}
	o.h.config.OrgLearnRun = func(_ context.Context, _, _, _ string, price factory.AfiPrice) (string, float64, error) {
		return `{"pages":[{"title":"Webhook retries","body":"Retry for 96 hours."}]}`, price.RunUSD / 2, nil
	}
	quote := factory.OrgLearningQuote{ID: "q1", Model: "m", CallUSD: 0.01, Prompt: 0.1, Completion: 0.4}
	chunk := "## Integrations / Webhooks\nLeo: retries now last 96 hours.\n## Drive / Runbook\nRetry for 96 hours.\n"
	o.h.runOrgLearning(context.Background(), quote, factory.OrgLearningRun{QuoteID: "q1", CapUSD: 1}, []string{chunk})

	var owner api.OrgLibraryList
	o.do(t, "owner", "GET", "/v1/library", -1, nil, http.StatusOK, &owner)
	if len(owner.Pages) != 1 || !slices.Equal(owner.Pages[0].LearnedFrom, []string{"Integrations / Webhooks", "Drive / Runbook"}) {
		t.Fatalf("pages = %+v", owner.Pages)
	}
	var page api.OrgLibraryPage
	o.do(t, "owner", "GET", "/v1/library/"+owner.Pages[0].ID, -1, nil, http.StatusOK, &page)
	if len(page.LearnedFrom) != 2 {
		t.Fatalf("page = %+v", page)
	}
	o.do(t, "owner", "POST", "/v1/library/"+page.ID+"/review", -1, api.OrgLibraryReview{Decision: "accepted"}, http.StatusOK, nil)
	var read api.OrgLibraryPage
	o.do(t, "abir", "GET", "/v1/library/"+page.ID, -1, nil, http.StatusOK, &read)
	if read.ID != page.ID || read.LearnedFrom != nil {
		t.Fatalf("a member read what learning read: %+v", read)
	}
}
