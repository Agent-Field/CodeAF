package serve

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory/api"
)

func TestAfiPlanningModelRequiresAnExactCurrentQuote(t *testing.T) {
	o, path := taskOrg(t, "edit")
	base := path + "/agent"
	now := o.h.clock()
	o.h.config.Now = func() time.Time { return now }
	prefs := api.AfiPreferencesSet{PlanningModel: "fixture/planning"}
	o.do(t, "santosh", "PUT", base+"/preferences", 0, prefs, 200, nil)
	o.do(t, "abir", "PUT", base+"/preferences", 0, prefs, 200, nil)
	runs := make(chan AgentTurn, 2)
	o.serverMode(t, func(_ context.Context, turn AgentTurn) (AgentTurnEnd, error) {
		runs <- turn
		return AgentTurnEnd{USD: .006}, nil
	})
	o.h.config.AfiPlanningEstimate = func(_ context.Context, _, model, text string) (float64, error) {
		if model != prefs.PlanningModel || text != "Make a plan" {
			t.Errorf("estimate got %q, %q", model, text)
		}
		return .010, nil
	}

	plan := api.AgentMessageNew{Text: "Make a plan", PlanningApproved: true}
	o.do(t, "santosh", "POST", base+"/messages", -1, plan, 409, nil)
	o.do(t, "santosh", "POST", base+"/messages", -1, api.AgentMessageNew{Text: "Chat first"}, 202, nil)
	o.settle()
	if got := <-runs; got.Model != "" || got.Planning != nil {
		t.Fatalf("ordinary message used planning: %+v", got)
	}

	var chat api.WorkstreamAgent
	o.do(t, "santosh", "GET", base, -1, nil, 200, &chat)
	req := api.AfiPlanningQuoteRequest{Text: plan.Text, Seq: &chat.Seq}
	var quote api.AfiPlanningQuote
	o.do(t, "santosh", "POST", base+"/planning-quote", 0, req, 412, nil)
	o.do(t, "santosh", "POST", base+"/planning-quote", 1, req, 200, &quote)
	plan.PlanningQuoteID = quote.QuoteID
	o.do(t, "abir", "POST", base+"/messages", -1, plan, 409, nil)
	changed := plan
	changed.Text = "Different plan"
	o.do(t, "santosh", "POST", base+"/messages", -1, changed, 409, nil)
	changed = plan
	changed.PlanningApproved = false
	o.do(t, "santosh", "POST", base+"/messages", -1, changed, 409, nil)
	now = now.Add(3 * time.Minute)
	o.do(t, "santosh", "POST", base+"/messages", -1, plan, 409, nil)
	o.do(t, "santosh", "POST", base+"/planning-quote", 1, req, 200, &quote)
	plan.PlanningQuoteID = quote.QuoteID
	o.do(t, "santosh", "PUT", base+"/preferences", 1, prefs, 200, nil)
	o.do(t, "santosh", "POST", base+"/messages", -1, plan, 409, nil)
	o.do(t, "santosh", "POST", base+"/planning-quote", 2, req, 200, &quote)
	plan.PlanningQuoteID = quote.QuoteID

	o.do(t, "santosh", "PUT", base+"/permissions/spend", 0, api.AfiPermissionSet{Mode: "never"}, 200, nil)
	o.do(t, "santosh", "POST", base+"/messages", -1, plan, 403, nil)
	o.do(t, "santosh", "PUT", base+"/permissions/spend", 1, api.AfiPermissionSet{Mode: "ask"}, 200, nil)
	var limit api.ScopeLimit
	o.do(t, "santosh", "GET", path+"/limits", -1, nil, 200, &limit)
	cap := .009
	o.do(t, "santosh", "PUT", path+"/limits", limit.Rev, api.ScopeLimitPut{Month: limit.Month, LimitUSD: &cap}, 200, &limit)
	o.do(t, "santosh", "POST", base+"/messages", -1, plan, 402, nil)
	o.do(t, "santosh", "PUT", path+"/limits", limit.Rev, api.ScopeLimitPut{Month: limit.Month}, 200, nil)
	o.do(t, "santosh", "POST", base+"/messages", -1, plan, 202, nil)
	o.settle()
	if got := <-runs; got.Model != prefs.PlanningModel || got.Planning == nil || got.Planning.USD != .010 {
		t.Fatalf("approved plan did not reach the selected bounded runner: %+v", got)
	}
	o.do(t, "santosh", "POST", base+"/messages", -1, plan, 409, nil)
	if len(runs) != 0 {
		t.Fatal("an invalid planning quote reached the model")
	}
}

func TestAfiPlanningPanicKeepsAmbiguousSpendReserved(t *testing.T) {
	o, path := taskOrg(t, "edit")
	base := path + "/agent"
	o.do(t, "santosh", "PUT", base+"/preferences", 0, api.AfiPreferencesSet{PlanningModel: "fixture/planning"}, 200, nil)
	o.serverMode(t, func(context.Context, AgentTurn) (AgentTurnEnd, error) {
		panic("fixture: runner stopped without reporting spend")
	})
	o.h.config.AfiPlanningEstimate = func(context.Context, string, string, string) (float64, error) { return .01, nil }
	seq := 0
	var quote api.AfiPlanningQuote
	o.do(t, "santosh", "POST", base+"/planning-quote", 1, api.AfiPlanningQuoteRequest{Text: "Plan the release", Seq: &seq}, 200, &quote)
	o.do(t, "santosh", "POST", base+"/messages", -1, api.AgentMessageNew{
		Text: "Plan the release", PlanningApproved: true, PlanningQuoteID: quote.QuoteID,
	}, 202, nil)
	o.settle()
	spent, err := o.st.WorkstreamSpend()
	if err != nil || spent[strings.TrimPrefix(path, "/v1/workstreams/")] != .01 {
		t.Fatalf("ambiguous spend reservation = %v, error %v", spent, err)
	}
	var chat api.WorkstreamAgent
	o.do(t, "santosh", "GET", base, -1, nil, 200, &chat)
	if chat.AgentState.State != api.AgentIdle {
		t.Fatalf("planning fault left the conversation %s", chat.AgentState.State)
	}
}
