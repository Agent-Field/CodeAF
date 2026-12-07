package serve

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
	"github.com/Agent-Field/codeaf/internal/provider"
)

func TestFollowSummaryApprovalExpiryRevisionAndCache(t *testing.T) {
	o, path := taskOrg(t, "edit")
	now := time.Now().UTC()
	o.h.config.Now = func() time.Time { return now }
	o.do(t, "owner", "PUT", "/v1/org/keys/openrouter", -1, api.OrgKeyPut{Key: testOrgKey}, 200, nil)
	calls := 0
	o.h.config.FollowSummaryEstimate = func(context.Context, string, string, string) (float64, error) {
		return .01, nil
	}
	o.h.config.FollowSummary = func(context.Context, string, string, string, float64) (string, string, float64, error) {
		calls++
		return "Review the plan before release.", "fixture/model", .005, nil
	}
	task := o.task(t, "santosh", path, api.TaskCreate{Title: "Review the plan", DoneBy: factory.TaskDoneBy{Kind: factory.TaskByAfi}})
	url := path + "/follows/task/" + task.ID
	o.do(t, "abir", "PUT", url, task.Rev, map[string]bool{"on": true}, 200, nil)
	url += "/summary"
	var q api.FollowSummaryQuote
	o.do(t, "abir", "POST", url+"/quote", task.Rev, map[string]string{"model": "fixture/model"}, 200, &q)
	body := map[string]any{"quote_id": q.QuoteID, "approved": false}
	o.do(t, "abir", "POST", url, task.Rev, body, 409, nil)
	o.do(t, "santosh", "PUT", path+"/follows/task/"+task.ID, task.Rev, map[string]bool{"on": true}, 200, nil)
	o.do(t, "santosh", "POST", url, task.Rev, map[string]any{"quote_id": q.QuoteID, "approved": true}, 409, nil)
	body["approved"] = true
	now = now.Add(3 * time.Minute)
	o.do(t, "abir", "POST", url, task.Rev, body, 409, nil)
	o.do(t, "abir", "POST", url+"/quote", task.Rev, map[string]string{"model": "fixture/model"}, 200, &q)
	body["quote_id"] = q.QuoteID
	var limit api.ScopeLimit
	o.do(t, "santosh", "GET", path+"/limits", -1, nil, 200, &limit)
	cap := .009
	o.do(t, "santosh", "PUT", path+"/limits", limit.Rev, api.ScopeLimitPut{Month: limit.Month, LimitUSD: &cap}, 200, &limit)
	o.do(t, "abir", "POST", url, task.Rev, body, 402, nil)
	o.do(t, "santosh", "PUT", path+"/limits", limit.Rev, api.ScopeLimitPut{Month: limit.Month}, 200, nil)
	var out api.FollowSummaryResult
	o.do(t, "abir", "POST", url, task.Rev, body, 200, &out)
	o.do(t, "abir", "POST", url, task.Rev, body, 200, &out)
	o.do(t, "abir", "POST", url+"/quote", task.Rev, map[string]string{"model": "fixture/model"}, 200, &q)
	body["quote_id"] = q.QuoteID
	o.do(t, "abir", "POST", url, task.Rev, body, 200, &out)
	if calls != 1 || out.USD != .005 || out.Rev != task.Rev {
		t.Fatalf("summary calls = %d, result %+v", calls, out)
	}
	o.do(t, "santosh", "PATCH", path+"/tasks/"+task.ID, task.Rev, map[string]string{"title": "New title"}, 200, nil)
	o.do(t, "abir", "POST", url, task.Rev, body, 412, nil)

	second := o.task(t, "santosh", path, api.TaskCreate{Title: "Review the rollout", DoneBy: factory.TaskDoneBy{Kind: factory.TaskByAfi}})
	url = path + "/follows/task/" + second.ID
	o.do(t, "abir", "PUT", url, second.Rev, map[string]bool{"on": true}, 200, nil)
	o.h.config.FollowSummaryEstimate = func(context.Context, string, string, string) (float64, error) {
		return dailyFollowSummaryUSD, nil
	}
	o.do(t, "abir", "POST", url+"/summary/quote", second.Rev, map[string]string{"model": "fixture/model"}, 200, &q)
	body["quote_id"] = q.QuoteID
	o.do(t, "abir", "POST", url+"/summary", second.Rev, body, 402, nil)
	if calls != 1 {
		t.Fatalf("the daily cap admitted a second call: %d", calls)
	}
}

func TestProjectSummaryIsBoundToFollowAndProjectRevision(t *testing.T) {
	o, path := taskOrg(t, "edit")
	o.do(t, "owner", "PUT", "/v1/org/keys/openrouter", -1, api.OrgKeyPut{Key: testOrgKey}, 200, nil)
	o.h.config.FollowSummaryEstimate = func(context.Context, string, string, string) (float64, error) { return .02, nil }
	o.h.config.FollowSummary = func(_ context.Context, _, model, text string, _ float64) (string, string, float64, error) {
		return text, model, .01, nil
	}
	var ws api.Workstream
	o.do(t, "santosh", "GET", path, -1, nil, 200, &ws)
	url := path + "/follows/project/" + ws.ID
	model := map[string]string{"model": "fixture/model"}
	o.do(t, "abir", "POST", url+"/summary/quote", ws.Rev, model, 404, nil)
	o.do(t, "abir", "PUT", url, ws.Rev, map[string]bool{"on": true}, 200, nil)
	var quote api.FollowSummaryQuote
	o.do(t, "abir", "POST", url+"/summary/quote", ws.Rev, model, 200, &quote)
	body := api.FollowSummaryGet{QuoteID: quote.QuoteID, Approved: true}
	var result api.FollowSummaryResult
	o.do(t, "abir", "POST", url+"/summary", ws.Rev, body, 200, &result)
	if result.USD != .01 || result.Rev != ws.Rev || !strings.Contains(result.Prose, ws.Name) {
		t.Fatalf("summary = %+v", result)
	}
	o.do(t, "santosh", "PATCH", path, ws.Rev, map[string]string{"name": "New name"}, 200, nil)
	o.do(t, "abir", "POST", url+"/summary", ws.Rev, body, 412, nil)
}

func TestPageAndDocumentSummaryRefuseSupersededSavedVersion(t *testing.T) {
	o, path := taskOrg(t, "edit")
	o.do(t, "owner", "PUT", "/v1/org/keys/openrouter", -1, api.OrgKeyPut{Key: testOrgKey}, 200, nil)
	o.h.config.FollowSummaryEstimate = func(context.Context, string, string, string) (float64, error) { return .02, nil }
	calls := 0
	o.h.config.FollowSummary = func(_ context.Context, _, model, text string, _ float64) (string, string, float64, error) {
		calls++
		return text, model, .01, nil
	}
	var file factory.WorkstreamFile
	o.do(t, "santosh", "POST", path+"/files", -1, api.FileNew{Kind: "document", Name: "Release", BodyMD: "Review the old checklist."}, 201, &file)
	var ws api.Workstream
	o.do(t, "santosh", "GET", path, -1, nil, 200, &ws)
	var pageRev int
	for _, p := range ws.Pages {
		if p.ID == file.PageID {
			pageRev = p.Rev
		}
	}
	byPage := path + "/follows/page/" + file.PageID
	byFile := path + "/follows/document/" + file.ID
	on := map[string]bool{"on": true}
	o.do(t, "abir", "PUT", byPage, pageRev, on, 200, nil)
	o.do(t, "abir", "PUT", byFile, file.Rev, on, 200, nil)
	quoteBody := api.FollowSummaryQuoteRequest{Model: "fixture/model"}
	var q api.FollowSummaryQuote
	o.do(t, "abir", "POST", byPage+"/summary/quote?version=1", pageRev, quoteBody, 200, &q)
	var saved api.PageVersion
	o.do(t, "santosh", "POST", path+"/pages/"+file.PageID+"/versions", -1,
		api.PageVersionNew{BodyMD: "Review the new migration checklist.", Reason: "manual"}, 201, &saved)
	if saved.Version != 2 {
		t.Fatalf("new saved version = %d", saved.Version)
	}
	o.do(t, "abir", "POST", byPage+"/summary?version=1", pageRev, api.FollowSummaryGet{QuoteID: q.QuoteID, Approved: true}, 412, nil)
	o.do(t, "abir", "POST", byFile+"/summary/quote?version=2", file.Rev, quoteBody, 200, &q)
	var out api.FollowSummaryResult
	o.do(t, "abir", "POST", byFile+"/summary?version=2", file.Rev, api.FollowSummaryGet{QuoteID: q.QuoteID, Approved: true}, 200, &out)
	if calls != 1 || out.Version != 2 || !strings.Contains(out.Prose, "new migration checklist") {
		t.Fatalf("summary calls = %d, result %+v", calls, out)
	}
}

func TestDraftSummaryRequiresCurrentJournalAndExactWords(t *testing.T) {
	o, path := taskOrg(t, "edit")
	o.do(t, "owner", "PUT", "/v1/org/keys/openrouter", -1, api.OrgKeyPut{Key: testOrgKey}, 200, nil)
	o.h.config.FollowSummaryEstimate = func(context.Context, string, string, string) (float64, error) { return .02, nil }
	var sent []string
	o.h.config.FollowSummary = func(_ context.Context, _, model, text string, _ float64) (string, string, float64, error) {
		sent = append(sent, text)
		return "Summary of the draft.", model, .01, nil
	}
	var file factory.WorkstreamFile
	o.do(t, "santosh", "POST", path+"/files", -1, api.FileNew{Kind: "document", Name: "Release", BodyMD: "Saved."}, 201, &file)
	byFile := path + "/follows/document/" + file.ID
	o.do(t, "abir", "PUT", byFile, file.Rev, map[string]bool{"on": true}, 200, nil)
	doc := "/v1/docs/ws/" + strings.TrimPrefix(path, "/v1/workstreams/") + "/page/" + file.PageID + "/updates"
	o.do(t, "abir", "POST", doc, -1, api.DocUpdatePost{Update: b64("seed"), Seed: true}, 200, nil)
	seq := int64(1)
	text := strings.Repeat("Unsaved draft line.\n", 80) + "Include the final milestone."
	makeDraft := func() api.FollowSummaryDraft { return api.FollowSummaryDraft{DraftRevision: &seq, DraftText: &text} }
	var q api.FollowSummaryQuote
	o.do(t, "abir", "POST", byFile+"/summary/quote", file.Rev, api.FollowSummaryQuoteRequest{Model: "fixture/model", FollowSummaryDraft: makeDraft()}, 200, &q)
	changed := "Edited locally after the quote"
	local := api.FollowSummaryDraft{DraftRevision: &seq, DraftText: &changed}
	o.do(t, "abir", "POST", byFile+"/summary", file.Rev, api.FollowSummaryGet{QuoteID: q.QuoteID, Approved: true, FollowSummaryDraft: local}, 409, nil)
	o.do(t, "santosh", "POST", doc, -1, api.DocUpdatePost{Update: b64("later draft"), BaseSeq: 1}, 200, nil)
	o.do(t, "abir", "POST", byFile+"/summary", file.Rev, api.FollowSummaryGet{QuoteID: q.QuoteID, Approved: true, FollowSummaryDraft: makeDraft()}, 412, nil)
	if len(sent) != 0 {
		t.Fatalf("stale draft sent %d requests", len(sent))
	}
	seq = 2
	o.do(t, "abir", "POST", byFile+"/summary/quote", file.Rev, api.FollowSummaryQuoteRequest{Model: "fixture/model", FollowSummaryDraft: makeDraft()}, 200, &q)
	var out api.FollowSummaryResult
	o.do(t, "abir", "POST", byFile+"/summary", file.Rev, api.FollowSummaryGet{QuoteID: q.QuoteID, Approved: true, FollowSummaryDraft: makeDraft()}, 200, &out)
	if len(sent) != 1 || sent[0] != text || out.DraftRevision == nil || *out.DraftRevision != 2 {
		t.Fatalf("sent %d requests, got %+v", len(sent), out)
	}

	text += "\nA new local edit."
	o.do(t, "abir", "POST", byFile+"/summary/quote", file.Rev, api.FollowSummaryQuoteRequest{Model: "fixture/model", FollowSummaryDraft: makeDraft()}, 200, &q)
	o.h.config.FollowSummary = func(ctx context.Context, _, _, _ string, _ float64) (string, string, float64, error) {
		o.do(t, "santosh", "POST", doc, -1, api.DocUpdatePost{Update: b64("edit during provider preparation"), BaseSeq: 2}, 200, nil)
		return "", "", 0, CheckFollowSummaryDispatch(ctx)
	}
	o.do(t, "abir", "POST", byFile+"/summary", file.Rev, api.FollowSummaryGet{QuoteID: q.QuoteID, Approved: true, FollowSummaryDraft: makeDraft()}, 412, nil)
}

func TestFollowSummaryRechecksRevisionAndRetainsUnconfirmedSpend(t *testing.T) {
	o, path := taskOrg(t, "edit")
	o.do(t, "owner", "PUT", "/v1/org/keys/openrouter", -1, api.OrgKeyPut{Key: testOrgKey}, 200, nil)
	o.h.config.FollowSummaryEstimate = func(context.Context, string, string, string) (float64, error) { return .02, nil }
	task := o.task(t, "santosh", path, api.TaskCreate{Title: "Review the plan", DoneBy: factory.TaskDoneBy{Kind: factory.TaskByAfi}})
	follow := path + "/follows/task/" + task.ID
	o.do(t, "abir", "PUT", follow, task.Rev, map[string]bool{"on": true}, 200, nil)
	url := follow + "/summary"
	var quote api.FollowSummaryQuote
	o.h.config.FollowSummary = func(context.Context, string, string, string, float64) (string, string, float64, error) {
		return "", "", .004, provider.ErrQuoteUnconfirmed
	}
	o.do(t, "abir", "POST", url+"/quote", task.Rev, map[string]string{"model": "fixture/model"}, 200, &quote)
	o.do(t, "abir", "POST", url, task.Rev, api.FollowSummaryGet{QuoteID: quote.QuoteID, Approved: true}, 409, nil)
	spend, err := o.st.WorkstreamSpend()
	if err != nil || spend[task.WS] != quote.USD {
		t.Errorf("unconfirmed summary spend = %v (%v), want approved ceiling %v", spend[task.WS], err, quote.USD)
	}
	o.do(t, "santosh", "PATCH", path+"/tasks/"+task.ID, task.Rev, map[string]string{"title": "Review the draft"}, 200, &task)
	o.do(t, "abir", "POST", url+"/quote", task.Rev, map[string]string{"model": "fixture/model"}, 200, &quote)
	o.h.config.FollowSummary = func(ctx context.Context, _, _, _ string, _ float64) (string, string, float64, error) {
		o.do(t, "santosh", "PATCH", path+"/tasks/"+task.ID, task.Rev, map[string]string{"title": "Changed plan"}, 200, nil)
		return "", "", 0, CheckFollowSummaryDispatch(ctx)
	}
	o.do(t, "abir", "POST", url, task.Rev, api.FollowSummaryGet{QuoteID: quote.QuoteID, Approved: true}, 412, nil)
}
