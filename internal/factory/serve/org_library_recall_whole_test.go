package serve

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/catalog"
	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
	"github.com/Agent-Field/codeaf/internal/knowledge"
	"github.com/Agent-Field/codeaf/internal/provider"
)

// D2-L01: asking the organization's Library with no pages chosen asks the
// whole Library. The server reads the published pages whose words meet the
// question (at most eight, within the payload bound), never a page no one
// may read yet, and binds the quote to what it chose.
func TestOrganizationRecallWithNoChosenPagesReadsTheMatchingPublishedPages(t *testing.T) {
	o := newWSOrg(t)
	var sent []string
	var relay api.OrgLibraryPage
	model := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/models/fixture/org-recall/endpoints" {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"data":{"endpoints":[{"pricing":{"prompt":"0.00001","completion":"0.00002"}}]}}`))
			return
		}
		if r.URL.Path != "/chat/completions" {
			http.NotFound(w, r)
			return
		}
		var request struct{ Messages []struct{ Content string } }
		_ = json.NewDecoder(r.Body).Decode(&request)
		sent = append(sent, request.Messages[len(request.Messages)-1].Content)
		content, _ := json.Marshal(knowledge.RecallResult{Answer: "Port 8443.", Citations: []knowledge.RecallCitation{{Page: relay.ID, SectionID: "s1", Quote: "The relay uses port 8443."}}})
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"id": "fixture", "model": "fixture/org-recall",
			"choices": []any{map[string]any{"message": map[string]string{"role": "assistant", "content": string(content)}, "finish_reason": "stop"}},
			"usage":   map[string]any{"prompt_tokens": 70, "completion_tokens": 25, "cost": 0.00012},
		})
	}))
	defer model.Close()
	if _, err := o.st.SetOrgKey("openrouter", testOrgKey, "owner", o.h.clock().Format(time.RFC3339Nano)); err != nil {
		t.Fatal(err)
	}
	fixtureURL, _ := url.Parse(model.URL)
	transport := &http.Client{Transport: roundTrip(func(r *http.Request) (*http.Response, error) {
		clone := r.Clone(r.Context())
		clone.URL.Scheme, clone.URL.Host = fixtureURL.Scheme, fixtureURL.Host
		clone.URL.Path = strings.TrimPrefix(clone.URL.Path, "/api/v1")
		return http.DefaultTransport.RoundTrip(clone)
	})}
	o.h.config.OrgRecallModel = func(context.Context, string) (provider.Config, catalog.TextRates, error) {
		return provider.Config{Model: "fixture/org-recall", BaseURL: "https://openrouter.ai/api/v1", APIKey: "fixture", HTTPClient: transport}, catalog.TextRates{Input: 0.00001, Output: 0.00002}, nil
	}
	o.do(t, "santosh", "POST", "/v1/library", -1, api.OrgLibraryNew{Title: "Relay", Body: "## Port\nThe relay uses port 8443."}, 201, &relay)
	o.do(t, "santosh", "POST", "/v1/library", -1, api.OrgLibraryNew{Title: "Refund policy", Body: "The finance lead approves refunds over $500."}, 201, nil)
	// A learned page still waiting for review is read by no one.
	if _, err := o.st.EditOrgLibrary(func(all factory.OrgLibrary) error {
		now := o.h.clock()
		all["lb_held"] = factory.OrgLibraryPage{ID: "lb_held", Title: "Relay ports learned", Body: "The relay port moved to 9443.", By: factory.OrgLearnedBy, Learned: true, Held: true, CreatedAt: now, UpdatedAt: now}
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	whole := knowledge.RecallRequest{Question: "Which port does the relay use?", Scope: knowledge.RecallScope{Space: "organization", Pages: []string{}}}
	var q knowledge.RecallEstimate
	const base = "/v1/library/recall"
	o.do(t, "santosh", "POST", base+"/estimate", -1, whole, 200, &q)
	var answer knowledge.RecallResult
	o.do(t, "santosh", "POST", base, -1, knowledge.RecallApproval{RecallRequest: whole, Quote: q.Quote, Approve: true}, 200, &answer)
	if len(sent) != 1 || !strings.Contains(sent[0], "8443") || strings.Contains(sent[0], "finance lead") || strings.Contains(sent[0], "9443") {
		t.Fatalf("the model read %q", sent)
	}
	if len(answer.Citations) != 1 || answer.Citations[0].Page != relay.ID || len(answer.Read) != 1 || answer.Read[0].Page != relay.ID {
		t.Fatalf("answer = %+v", answer)
	}

	// A question no page's words meet is refused before any estimate.
	none := knowledge.RecallRequest{Question: "Who designed the logo?", Scope: knowledge.RecallScope{Space: "organization"}}
	o.do(t, "santosh", "POST", base+"/estimate", -1, none, 422, nil)
	if len(sent) != 1 {
		t.Fatal("a refused ask reached the model")
	}
}
