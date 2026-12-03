package serve

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sync/atomic"
	"time"

	"github.com/Agent-Field/codeaf/internal/catalog"
	"github.com/Agent-Field/codeaf/internal/knowledge"
	"github.com/Agent-Field/codeaf/internal/provider"
	"strings"
	"testing"

	"github.com/Agent-Field/codeaf/internal/factory/api"
	"github.com/Agent-Field/codeaf/internal/session"
)

func (o *wsOrg) library(t *testing.T, who string) []api.OrgLibraryPage {
	t.Helper()
	var list api.OrgLibraryList
	o.do(t, who, "GET", "/v1/library", -1, nil, 200, &list)
	return list.Pages
}

// THE ORGANIZATION'S LIBRARY IS EVERYONE'S TO READ, AND NOTHING REACHES IT BUT
// BY A PERSON (org-space DESIGN §2.1, OWNER-DECISIONS §5). A page santosh adds
// from a file is read by abir and mia alike; only santosh and the operator may
// change or remove it.
func TestAPageAddedToTheLibraryIsReadByEveryoneAndChangedByItsPersonOrTheOperator(t *testing.T) {
	o := newWSOrg(t)
	if pages := o.library(t, "mia"); len(pages) != 0 {
		t.Fatalf("a new organization's Library = %+v", pages)
	}
	ws := o.create(t, "santosh", api.WorkstreamNew{Name: "Pantry"})
	var added api.OrgLibraryPage
	o.do(t, "santosh", "POST", "/v1/library", -1, api.OrgLibraryNew{Title: "  Launch   checklist ", Body: "# Launch\n\nEvery release ships on a Tuesday.", FromWorkstream: ws.ID}, 201, &added)
	if !strings.HasPrefix(added.ID, "lb_") || added.Title != "Launch checklist" || !added.Mine || !added.Changeable || added.FromName != "Pantry" {
		t.Fatalf("added = %+v", added)
	}
	for _, who := range []string{"abir", "mia", "owner"} {
		pages := o.library(t, who)
		if len(pages) != 1 || pages[0].Title != "Launch checklist" || pages[0].Body != "" || pages[0].By != "santosh" {
			t.Fatalf("%s's Library = %+v", who, pages)
		}
		var page api.OrgLibraryPage
		o.do(t, who, "GET", "/v1/library/"+added.ID, -1, nil, 200, &page)
		if !strings.Contains(page.Body, "Tuesday") {
			t.Fatalf("%s reads %+v", who, page)
		}
	}
	// mia is not in Pantry: the page is hers to read, the place it came from
	// is not hers to be told.
	if mia := o.library(t, "mia")[0]; mia.FromWorkstream != "" || mia.FromName != "" || mia.Changeable {
		t.Fatalf("to mia the page says %+v", mia)
	}

	o.do(t, "abir", "PATCH", "/v1/library/"+added.ID, -1, api.OrgLibraryPatch{Title: ptr("Abir's now")}, 403, nil)
	o.do(t, "abir", "DELETE", "/v1/library/"+added.ID, -1, nil, 403, nil)
	var changed api.OrgLibraryPage
	o.do(t, "santosh", "PATCH", "/v1/library/"+added.ID, -1, api.OrgLibraryPatch{Body: ptr("Releases ship on Wednesdays now.")}, 200, &changed)
	if changed.Title != "Launch checklist" || changed.Body != "Releases ship on Wednesdays now." {
		t.Fatalf("changed = %+v", changed)
	}
	o.do(t, "owner", "DELETE", "/v1/library/"+added.ID, -1, nil, 204, nil)
	if pages := o.library(t, "santosh"); len(pages) != 0 {
		t.Fatalf("removed, the Library still holds %+v", pages)
	}

	// The refusals say what is wrong.
	o.do(t, "santosh", "POST", "/v1/library", -1, api.OrgLibraryNew{Title: "", Body: "x"}, 422, nil)
	o.do(t, "santosh", "POST", "/v1/library", -1, api.OrgLibraryNew{Title: "Empty", Body: "  "}, 422, nil)
	o.do(t, "santosh", "POST", "/v1/library", -1, api.OrgLibraryNew{Title: "Huge", Body: strings.Repeat("x", api.OrgLibraryBodyMost+1)}, 422, nil)
	// A page cannot claim to come from a workstream its person cannot see.
	private := o.create(t, "abir", api.WorkstreamNew{Name: "Layoff plan", Private: true})
	o.do(t, "santosh", "POST", "/v1/library", -1, api.OrgLibraryNew{Title: "Leak", Body: "x", FromWorkstream: private.ID}, 404, nil)
	o.do(t, "santosh", "POST", "/v1/library", -1, api.OrgLibraryNew{Title: "Nowhere", Body: "x", FromWorkstream: ws.ID, FromFile: "fl_nothing"}, 404, nil)
}

// A CHAT ON THE SERVER READS THE LIBRARY WITH ONE TOOL, AND ONLY READS. The
// door a turn is handed carries org_library on an organization's server; the
// search finds a page by its words and a long page reads on in parts.
func TestAChatOnTheServerSearchesAndReadsTheLibrary(t *testing.T) {
	o := newWSOrg(t)
	ws := o.create(t, "abir", api.WorkstreamNew{Name: "Pantry"})
	long := "Refunds are approved by the finance lead. " + strings.Repeat("More policy words. ", 1200)
	var refunds api.OrgLibraryPage
	o.do(t, "santosh", "POST", "/v1/library", -1, api.OrgLibraryNew{Title: "Refund policy", Body: long}, 201, &refunds)
	o.do(t, "santosh", "POST", "/v1/library", -1, api.OrgLibraryNew{Title: "Brand voice", Body: "Plain, warm, short."}, 201, nil)

	door, ok := o.h.withLibrary(&agentDoor{h: o.h, id: ws.ID, asker: "abir"}).(session.OrgLibraryDoor)
	if !ok {
		t.Fatal("an organization's server hands its agents no Library")
	}
	found, err := door.Library(context.Background(), "who approves refunds", "", 0)
	if err != nil {
		t.Fatal(err)
	}
	var hits struct {
		Pages []struct{ ID, Title, Snippet string }
	}
	if err := json.Unmarshal([]byte(found), &hits); err != nil || len(hits.Pages) == 0 || hits.Pages[0].ID != refunds.ID || !strings.Contains(hits.Pages[0].Snippet, "finance lead") {
		t.Fatalf("search = %s", found)
	}
	first, err := door.Library(context.Background(), "", refunds.ID, 0)
	if err != nil {
		t.Fatal(err)
	}
	var part struct {
		Words    string `json:"words"`
		MoreFrom int    `json:"more_from"`
	}
	if err := json.Unmarshal([]byte(first), &part); err != nil || part.MoreFrom == 0 || !strings.HasPrefix(part.Words, "Refunds are approved") {
		t.Fatalf("first part = %.200s", first)
	}
	rest, _ := door.Library(context.Background(), "", refunds.ID, part.MoreFrom)
	if strings.Contains(rest, "more_from") || strings.Contains(rest, "Refunds are approved") {
		t.Fatalf("the second part = %.200s", rest)
	}
	if _, err := door.Library(context.Background(), "", "lb_gone", 0); err == nil {
		t.Fatal("a page that is not there read as one")
	}
}

func TestOrganizationRecallRefusesMissingPagesAndUnapprovedRequests(t *testing.T) {
	o := newWSOrg(t)
	const base = "/v1/library/recall"
	ask := map[string]any{"question": "What is the relay port?", "scope": map[string]any{"space": "organization", "pages": []string{"not-found"}}}
	o.do(t, "santosh", "POST", base+"/estimate", -1, ask, 404, nil)
	o.do(t, "santosh", "POST", base, -1, ask, 422, nil)
}

func TestOrganizationRecallApprovalBindsViewerAndSpend(t *testing.T) {
	o := newWSOrg(t)
	var paid atomic.Int32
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
		paid.Add(1)
		w.Header().Set("Content-Type", "application/json")
		var request struct{ Messages []struct{ Content string } }
		_ = json.NewDecoder(r.Body).Decode(&request)
		if len(request.Messages) != 2 || strings.Contains(request.Messages[1].Content, "9443") {
			t.Error("provider saw text outside the selected page")
		}
		content, _ := json.Marshal(knowledge.RecallResult{Answer: "Port 8443.", Citations: []knowledge.RecallCitation{{Page: relay.ID, SectionID: "s1", Quote: "The relay uses 8443."}}})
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
	fixtureURL, err := url.Parse(model.URL)
	if err != nil {
		t.Fatal(err)
	}
	transport := &http.Client{Transport: roundTrip(func(r *http.Request) (*http.Response, error) {
		clone := r.Clone(r.Context())
		clone.URL.Scheme, clone.URL.Host = fixtureURL.Scheme, fixtureURL.Host
		clone.URL.Path = strings.TrimPrefix(clone.URL.Path, "/api/v1")
		return http.DefaultTransport.RoundTrip(clone)
	})}
	o.h.config.OrgRecallModel = func(context.Context, string) (provider.Config, catalog.TextRates, error) {
		return provider.Config{Model: "fixture/org-recall", BaseURL: "https://openrouter.ai/api/v1", APIKey: "fixture", HTTPClient: transport}, catalog.TextRates{Input: 0.00001, Output: 0.00002}, nil
	}
	o.do(t, "santosh", "POST", "/v1/library", -1, api.OrgLibraryNew{Title: "Relay", Body: "## Port\nThe relay uses 8443."}, 201, &relay)
	o.do(t, "santosh", "POST", "/v1/library", -1, api.OrgLibraryNew{Title: "Second relay", Body: "It uses 9443."}, 201, nil)
	p := knowledge.RecallRequest{Question: "Which port?", Scope: knowledge.RecallScope{Space: "organization", Pages: []string{relay.ID}}}
	var q knowledge.RecallEstimate
	const base = "/v1/library/recall"
	o.do(t, "santosh", "POST", base+"/estimate", -1, p, 200, &q)
	approval := knowledge.RecallApproval{RecallRequest: p, Quote: q.Quote, Approve: true}
	o.do(t, "abir", "POST", base, -1, approval, 409, nil)
	if paid.Load() != 0 {
		t.Fatal("estimating or using another person's quote called the model")
	}
	var answer knowledge.RecallResult
	o.do(t, "santosh", "POST", base, -1, approval, 200, &answer)
	if len(answer.Citations) != 1 || answer.Citations[0].Page != relay.ID || answer.Citations[0].By != "santosh" {
		t.Fatalf("unexpected citations: %+v", answer)
	}
	o.do(t, "santosh", "POST", base, -1, approval, 409, nil)
	cap := 0.01
	o.do(t, "owner", "PUT", "/v1/org/monthly-cap", -1, api.OrgMonthlyCapPut{LimitUSD: &cap}, 200, nil)
	o.do(t, "santosh", "POST", base+"/estimate", -1, p, 200, &q)
	approval.Quote = q.Quote
	o.do(t, "santosh", "POST", base, -1, approval, 402, nil)
	if paid.Load() != 1 {
		t.Fatalf("expected one billed provider call, got %d", paid.Load())
	}
}
