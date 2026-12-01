package serve

import (
	"context"
	"testing"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
	"github.com/Agent-Field/codeaf/internal/provider"
)

const pinnedModel = "deepseek/deepseek-v4.1-flash"

func pinTextModel(string) string { return pinnedModel }

// ONE MODEL NAMES EVERY QUOTE (integrator review of live round 6). Under a
// one-model pin a Follow Summary was quoted on the person's pick, then sent on
// the pin, and the engine refused the send as another model's quote. The
// quote is bound to the model that answers it, so the quote, the send's
// budget and the result name one model.
func TestAPinnedFollowSummaryIsQuotedSentAndNamedOnThePin(t *testing.T) {
	o, path := taskOrg(t, "edit")
	o.h.config.TextModel = pinTextModel
	o.do(t, "owner", "PUT", "/v1/org/keys/openrouter", -1, api.OrgKeyPut{Key: testOrgKey}, 200, nil)
	o.h.config.FollowSummaryEstimate = func(_ context.Context, _, model, _ string) (float64, error) {
		if model != pinnedModel {
			t.Errorf("estimated on %q; want the pin", model)
		}
		return .01, nil
	}
	o.h.config.FollowSummary = func(ctx context.Context, _, model, _ string, _ float64) (string, string, float64, error) {
		if budget := provider.QuoteBudgetFrom(ctx); model != pinnedModel || budget == nil || budget.Model != model {
			t.Errorf("sent on %q with a budget for %+v; want both the pin", model, budget)
		}
		return "Review the plan.", model, .005, nil
	}
	task := o.task(t, "santosh", path, api.TaskCreate{Title: "Review the plan", DoneBy: factory.TaskDoneBy{Kind: factory.TaskByAfi}})
	url := path + "/follows/task/" + task.ID
	o.do(t, "abir", "PUT", url, task.Rev, map[string]bool{"on": true}, 200, nil)
	var q api.FollowSummaryQuote
	o.do(t, "abir", "POST", url+"/summary/quote", task.Rev, map[string]string{"model": "person/pick"}, 200, &q)
	if q.Model != pinnedModel {
		t.Fatalf("the quote names %q; want the pin", q.Model)
	}
	var out api.FollowSummaryResult
	o.do(t, "abir", "POST", url+"/summary", task.Rev, map[string]any{"quote_id": q.QuoteID, "approved": true}, 200, &out)
	if out.Model != pinnedModel {
		t.Fatalf("the result names %q; want the pin", out.Model)
	}
}

// Afi's planning quote is the pin's too, and the turn it pays for runs and
// is recorded on that model, not on the saved planning model.
func TestAPinnedAfiPlanningIsQuotedAndRunOnThePin(t *testing.T) {
	o, path := taskOrg(t, "edit")
	o.h.config.TextModel = pinTextModel
	base := path + "/agent"
	o.do(t, "santosh", "PUT", base+"/preferences", 0, api.AfiPreferencesSet{PlanningModel: "person/planning"}, 200, nil)
	runs := make(chan AgentTurn, 1)
	o.serverMode(t, func(_ context.Context, turn AgentTurn) (AgentTurnEnd, error) {
		runs <- turn
		return AgentTurnEnd{USD: .006}, nil
	})
	o.h.config.AfiPlanningEstimate = func(_ context.Context, _, model, _ string) (float64, error) {
		if model != pinnedModel {
			t.Errorf("estimated on %q; want the pin", model)
		}
		return .010, nil
	}
	seq := 0
	var quote api.AfiPlanningQuote
	o.do(t, "santosh", "POST", base+"/planning-quote", 1, api.AfiPlanningQuoteRequest{Text: "Make a plan", Seq: &seq}, 200, &quote)
	if quote.Model != pinnedModel {
		t.Fatalf("the planning quote names %q; want the pin", quote.Model)
	}
	o.do(t, "santosh", "POST", base+"/messages", -1, api.AgentMessageNew{Text: "Make a plan", PlanningApproved: true, PlanningQuoteID: quote.QuoteID}, 202, nil)
	o.settle()
	if got := <-runs; got.Model != pinnedModel || got.Planning == nil || got.Planning.Model != pinnedModel {
		t.Fatalf("the planning turn ran on %q (quote %+v); want the pin", got.Model, got.Planning)
	}
}

// A task retry under the pin is quoted and run on the pin, not the model the
// person picked, so its quote and its turn name one model.
func TestAPinnedTaskRetryIsQuotedAndRunOnThePin(t *testing.T) {
	o, path := taskOrg(t, "edit")
	o.h.config.TextModel = pinTextModel
	runs := make(chan AgentTurn, 1)
	o.serverMode(t, func(_ context.Context, turn AgentTurn) (AgentTurnEnd, error) {
		runs <- turn
		return AgentTurnEnd{USD: .001}, nil
	})
	o.h.config.TaskCommentEstimate = func(_ context.Context, _, model, _ string) (float64, error) {
		if model != pinnedModel {
			t.Errorf("estimated on %q; want the pin", model)
		}
		return .01, nil
	}
	task := o.task(t, "santosh", path, api.TaskCreate{Title: "Use the notes", DoneBy: factory.TaskDoneBy{Kind: factory.TaskByAfi}})
	url := path + "/tasks/" + task.ID
	var failed api.WorkstreamTask
	o.do(t, "santosh", "PATCH", url, task.Rev, map[string]string{"state": "failed"}, 200, &failed)
	input := api.TaskRetry{Model: "person/pick", CapUSD: .1, Scope: "project"}
	var quote api.TaskRetryEstimate
	o.do(t, "santosh", "POST", url+"/retry/estimate", failed.Rev, input, 200, &quote)
	input.QuoteID = quote.QuoteID
	o.do(t, "santosh", "POST", url+"/retry", failed.Rev, input, 200, nil)
	o.settle()
	if got := <-runs; got.Model != pinnedModel || got.Quote == nil || got.Quote.Model != pinnedModel {
		t.Fatalf("the retry ran on %q with a quote for %+v; want the pin", got.Model, got.Quote)
	}
}
