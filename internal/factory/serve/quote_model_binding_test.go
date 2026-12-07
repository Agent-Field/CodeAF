package serve

import (
	"context"
	"testing"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
)

// movablePin is a one-model pin the test can move while a quote is out.
type movablePin struct{ model string }

func (p *movablePin) textModel(string) string { return p.model }

// ONE BINDING PER QUOTE (integrator review of live7). The named-file Retry
// was estimated on the pin and armed on the person's pick, so every arm
// under a pin was refused as another model's quote. The arm binds the model
// its estimate priced, the estimate says which model that is, and the
// fired retry runs on it.
func TestANamedFileRetryArmsAndRunsTheModelItsEstimatePriced(t *testing.T) {
	o, path := taskOrg(t, "edit")
	o.h.config.TextModel = pinTextModel
	runs := make(chan AgentTurn, 2)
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
	task := o.task(t, "santosh", path, api.TaskCreate{Title: "Prepare the report", DoneBy: factory.TaskDoneBy{Kind: factory.TaskByAfi}})
	url := path + "/tasks/" + task.ID
	var failed api.WorkstreamTask
	o.do(t, "santosh", "PATCH", url, task.Rev, map[string]string{"state": "failed"}, 200, &failed)
	body := map[string]any{"model": "person/pick", "cap_usd": .1, "scope": "project", "file_requirements": []string{"Field notes"}}
	var quote api.TaskRetryEstimate
	o.do(t, "santosh", "POST", url+"/retry/estimate", failed.Rev, body, 200, &quote)
	if quote.Model != pinnedModel {
		t.Fatalf("the estimate names %q; want the priced pin", quote.Model)
	}
	body["action"], body["quote_id"] = "arm", quote.QuoteID
	o.do(t, "santosh", "POST", url+"/retry_on_files", failed.Rev, body, 200, nil)
	var armed api.WorkstreamTask
	o.do(t, "santosh", "GET", url, -1, nil, 200, &armed)
	if armed.RetryTrigger == nil || armed.RetryTrigger.Model != pinnedModel {
		t.Fatalf("the trigger binds %+v; want the priced pin", armed.RetryTrigger)
	}
	o.do(t, "santosh", "POST", path+"/pages", -1, api.PageNew{Title: "Field notes"}, 201, nil)
	o.h.sweepTaskRuns()
	o.settle()
	select {
	case got := <-runs:
		if got.Model != pinnedModel || got.Quote == nil || got.Quote.Model != pinnedModel {
			t.Fatalf("the fired retry ran on %q with a quote for %+v; want the pin", got.Model, got.Quote)
		}
	default:
		t.Fatal("the armed retry did not fire when its file arrived")
	}
}

// A task retry's estimate names the model it priced.
func TestATaskRetryEstimateNamesThePricedModel(t *testing.T) {
	o, path := taskOrg(t, "edit")
	o.h.config.TextModel = pinTextModel
	o.serverMode(t, spaceRunner(0, nil))
	o.h.config.TaskCommentEstimate = func(context.Context, string, string, string) (float64, error) { return .01, nil }
	task := o.task(t, "santosh", path, api.TaskCreate{Title: "Use the notes", DoneBy: factory.TaskDoneBy{Kind: factory.TaskByAfi}})
	url := path + "/tasks/" + task.ID
	var failed api.WorkstreamTask
	o.do(t, "santosh", "PATCH", url, task.Rev, map[string]string{"state": "failed"}, 200, &failed)
	var quote api.TaskRetryEstimate
	o.do(t, "santosh", "POST", url+"/retry/estimate", failed.Rev, api.TaskRetry{Model: "person/pick", CapUSD: .1, Scope: "project"}, 200, &quote)
	if quote.Model != pinnedModel {
		t.Fatalf("the estimate names %q; want the priced pin", quote.Model)
	}
}

// A NEW PIN NEEDS A NEW QUOTE. An approved quote names the model it priced.
// When the server's pin moves before the quote is used, the quote is
// refused, never rewritten onto the new model, and a fresh quote names the
// new pin.
func TestAPinMovedAfterAFollowSummaryQuoteNeedsANewQuote(t *testing.T) {
	o, path := taskOrg(t, "edit")
	pin := &movablePin{model: "pin/first"}
	o.h.config.TextModel = pin.textModel
	o.do(t, "owner", "PUT", "/v1/org/keys/openrouter", -1, api.OrgKeyPut{Key: testOrgKey}, 200, nil)
	o.h.config.FollowSummaryEstimate = func(context.Context, string, string, string) (float64, error) { return .01, nil }
	sent := 0
	o.h.config.FollowSummary = func(_ context.Context, _, model, _ string, _ float64) (string, string, float64, error) {
		sent++
		if model != pin.model {
			t.Errorf("sent on %q; want the current pin %q", model, pin.model)
		}
		return "Review the plan.", model, .005, nil
	}
	task := o.task(t, "santosh", path, api.TaskCreate{Title: "Review the plan", DoneBy: factory.TaskDoneBy{Kind: factory.TaskByAfi}})
	url := path + "/follows/task/" + task.ID
	o.do(t, "abir", "PUT", url, task.Rev, map[string]bool{"on": true}, 200, nil)
	var q api.FollowSummaryQuote
	o.do(t, "abir", "POST", url+"/summary/quote", task.Rev, map[string]string{"model": "person/pick"}, 200, &q)
	pin.model = "pin/second"
	o.do(t, "abir", "POST", url+"/summary", task.Rev, map[string]any{"quote_id": q.QuoteID, "approved": true}, 409, nil)
	if sent != 0 {
		t.Fatalf("sent %d summaries on a quote for the old pin", sent)
	}
	o.do(t, "abir", "POST", url+"/summary/quote", task.Rev, map[string]string{"model": "person/pick"}, 200, &q)
	if q.Model != "pin/second" {
		t.Fatalf("the new quote names %q; want the new pin", q.Model)
	}
	o.do(t, "abir", "POST", url+"/summary", task.Rev, map[string]any{"quote_id": q.QuoteID, "approved": true}, 200, nil)
}

func TestAPinMovedAfterAPlanningQuoteNeedsANewQuote(t *testing.T) {
	o, path := taskOrg(t, "edit")
	pin := &movablePin{model: "pin/first"}
	o.h.config.TextModel = pin.textModel
	base := path + "/agent"
	o.do(t, "santosh", "PUT", base+"/preferences", 0, api.AfiPreferencesSet{PlanningModel: "person/planning"}, 200, nil)
	runs := make(chan AgentTurn, 1)
	o.serverMode(t, func(_ context.Context, turn AgentTurn) (AgentTurnEnd, error) {
		runs <- turn
		return AgentTurnEnd{USD: .006}, nil
	})
	o.h.config.AfiPlanningEstimate = func(context.Context, string, string, string) (float64, error) { return .010, nil }
	seq := 0
	var quote api.AfiPlanningQuote
	o.do(t, "santosh", "POST", base+"/planning-quote", 1, api.AfiPlanningQuoteRequest{Text: "Make a plan", Seq: &seq}, 200, &quote)
	pin.model = "pin/second"
	o.do(t, "santosh", "POST", base+"/messages", -1, api.AgentMessageNew{Text: "Make a plan", PlanningApproved: true, PlanningQuoteID: quote.QuoteID}, 409, nil)
	o.settle()
	select {
	case got := <-runs:
		t.Fatalf("a quote for the old pin ran a turn on %q", got.Model)
	default:
	}
	o.do(t, "santosh", "POST", base+"/planning-quote", 1, api.AfiPlanningQuoteRequest{Text: "Make a plan", Seq: &seq}, 200, &quote)
	if quote.Model != "pin/second" {
		t.Fatalf("the new quote names %q; want the new pin", quote.Model)
	}
}

func TestAPinMovedAfterATaskRetryQuoteNeedsANewQuote(t *testing.T) {
	o, path := taskOrg(t, "edit")
	pin := &movablePin{model: "pin/first"}
	o.h.config.TextModel = pin.textModel
	o.serverMode(t, spaceRunner(0, nil))
	o.h.config.TaskCommentEstimate = func(context.Context, string, string, string) (float64, error) { return .01, nil }
	task := o.task(t, "santosh", path, api.TaskCreate{Title: "Use the notes", DoneBy: factory.TaskDoneBy{Kind: factory.TaskByAfi}})
	url := path + "/tasks/" + task.ID
	var failed api.WorkstreamTask
	o.do(t, "santosh", "PATCH", url, task.Rev, map[string]string{"state": "failed"}, 200, &failed)
	input := api.TaskRetry{Model: "person/pick", CapUSD: .1, Scope: "project"}
	var quote api.TaskRetryEstimate
	o.do(t, "santosh", "POST", url+"/retry/estimate", failed.Rev, input, 200, &quote)
	pin.model = "pin/second"
	input.QuoteID = quote.QuoteID
	o.do(t, "santosh", "POST", url+"/retry", failed.Rev, input, 409, nil)
}

// An armed named-file retry is an approved quote too. If the pin moves
// before its files arrive it does not fire on the old model; it stops in a
// state that asks its person for a new estimate, and they can arm again.
func TestAPinMovedAfterArmingANamedFileRetryAsksForANewEstimate(t *testing.T) {
	o, path := taskOrg(t, "edit")
	pin := &movablePin{model: "pin/first"}
	o.h.config.TextModel = pin.textModel
	runs := make(chan AgentTurn, 2)
	o.serverMode(t, func(_ context.Context, turn AgentTurn) (AgentTurnEnd, error) {
		runs <- turn
		return AgentTurnEnd{USD: .001}, nil
	})
	o.h.config.TaskCommentEstimate = func(context.Context, string, string, string) (float64, error) { return .01, nil }
	task := o.task(t, "santosh", path, api.TaskCreate{Title: "Prepare the report", DoneBy: factory.TaskDoneBy{Kind: factory.TaskByAfi}})
	url := path + "/tasks/" + task.ID
	var failed api.WorkstreamTask
	o.do(t, "santosh", "PATCH", url, task.Rev, map[string]string{"state": "failed"}, 200, &failed)
	body := map[string]any{"model": "person/pick", "cap_usd": .1, "scope": "project", "file_requirements": []string{"Field notes"}}
	var quote api.TaskRetryEstimate
	o.do(t, "santosh", "POST", url+"/retry/estimate", failed.Rev, body, 200, &quote)
	body["action"], body["quote_id"] = "arm", quote.QuoteID
	o.do(t, "santosh", "POST", url+"/retry_on_files", failed.Rev, body, 200, nil)
	pin.model = "pin/second"
	o.do(t, "santosh", "POST", path+"/pages", -1, api.PageNew{Title: "Field notes"}, 201, nil)
	o.h.sweepTaskRuns()
	o.settle()
	select {
	case got := <-runs:
		t.Fatalf("a trigger armed on the old pin fired on %q", got.Model)
	default:
	}
	var stopped api.WorkstreamTask
	o.do(t, "santosh", "GET", url, -1, nil, 200, &stopped)
	if stopped.RetryTrigger == nil || stopped.RetryTrigger.State != factory.RetryTriggerNeedsQuote || stopped.RetryTrigger.Model != "pin/first" {
		t.Fatalf("trigger after the pin moved = %+v; want it stopped for a new estimate with its quoted model kept", stopped.RetryTrigger)
	}
	delete(body, "action")
	delete(body, "quote_id")
	o.do(t, "santosh", "POST", url+"/retry/estimate", stopped.Rev, body, 200, &quote)
	body["action"], body["quote_id"] = "arm", quote.QuoteID
	o.do(t, "santosh", "POST", url+"/retry_on_files", stopped.Rev, body, 200, nil)
}
