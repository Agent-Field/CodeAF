package serve

import (
	"context"
	"testing"

	"github.com/Agent-Field/codeaf/internal/factory/api"
)

// A PLANNING QUOTE IN A CHAT MADE ON A MODEL PRICES THAT MODEL: when Afi asks
// before spending, the quote is priced on the chat's stored model rather than
// the person's planning model, and the approved turn runs on it.
func TestAfiPlanningQuoteInAChatMadeOnAModelPricesThatModel(t *testing.T) {
	o := newWSOrg(t)
	var turns []AgentTurn
	o.driverMode(t, spaceRunner(0.1, &turns))
	var space api.MySpace
	o.do(t, "santosh", "GET", "/v1/myspace", -1, nil, 200, &space)
	sp := "/v1/workstreams/" + space.Workstream.ID
	const chatModel = "deepseek/deepseek-v4.1-flash"
	o.do(t, "santosh", "PUT", sp+"/agent/preferences", 0, api.AfiPreferencesSet{PlanningModel: "fixture/planning"}, 200, nil)
	var priced []string
	o.h.config.AfiPlanningEstimate = func(_ context.Context, _, model, _ string) (float64, error) {
		priced = append(priced, model)
		return .01, nil
	}

	var chat api.AgentChat
	o.do(t, "santosh", "POST", sp+"/chats", -1, api.AgentChatNew{Title: "Plan", Model: chatModel}, 201, &chat)
	seq := 0
	var quote api.AfiPlanningQuote
	o.do(t, "santosh", "POST", sp+"/agent/planning-quote", 1, api.AfiPlanningQuoteRequest{Text: "Plan the release", Seq: &seq, Chat: chat.ID}, 200, &quote)
	if quote.Model != chatModel || len(priced) != 1 || priced[0] != chatModel {
		t.Fatalf("quote = %+v, priced %v", quote, priced)
	}
	o.do(t, "santosh", "POST", sp+"/agent/messages", -1, api.AgentMessageNew{
		Text: "Plan the release", Chat: chat.ID, PlanningApproved: true, PlanningQuoteID: quote.QuoteID,
	}, 202, nil)
	o.settle()
	if len(turns) != 1 || turns[0].Model != chatModel || turns[0].Planning == nil {
		t.Fatalf("turns = %+v", turns)
	}
}
