package serve

import (
	"context"
	"testing"

	"github.com/Agent-Field/codeaf/internal/factory/api"
)

// A PROJECT AGENT MESSAGE CAN BE PRICED BEFORE SEND: the estimate quotes the
// turn on the picked model without running it, labels the figure an estimate,
// and a send that carries its approval runs held to that quote. Under Afi's
// spend permission "ask" an unquoted message is still refused; an approved
// quote is the asking, so it runs. One approval runs one message.
func TestAProjectAgentMessageIsPricedBeforeSendAndHeldToItsQuote(t *testing.T) {
	o := newWSOrg(t)
	ws, _, _, _ := o.orgScene(t)
	runs := make(chan AgentTurn, 2)
	o.serverMode(t, func(_ context.Context, turn AgentTurn) (AgentTurnEnd, error) {
		runs <- turn
		return AgentTurnEnd{USD: .004}, nil
	})
	base := "/v1/workstreams/" + ws.ID + "/agent"
	var p api.AfiPermission
	o.do(t, "mia", "PUT", base+"/permissions/spend", 0, map[string]string{"mode": "ask"}, 200, &p)
	message := api.AgentMessageNew{Text: "Check the plan", Model: "vendor/picked"}

	o.do(t, "mia", "POST", base+"/messages/estimate", -1, message, 409, nil)
	o.h.config.TaskCommentEstimate = func(_ context.Context, _, model, _ string) (float64, error) {
		return .01, nil
	}
	var quote api.AgentMessageEstimate
	o.do(t, "mia", "POST", base+"/messages/estimate", -1, message, 200, &quote)
	if quote.USD != .01 || quote.Model != "vendor/picked" || quote.Approval == "" || !quote.Estimate || quote.Basis == "" || quote.ExpiresAt.IsZero() {
		t.Fatalf("quote = %+v", quote)
	}
	o.settle()
	if len(runs) != 0 {
		t.Fatal("an estimate ran a model turn")
	}

	o.do(t, "mia", "POST", base+"/messages", -1, api.AgentMessageNew{Text: "Check the plan"}, 409, nil)
	other := message
	other.Text, other.Approval = "Something else", quote.Approval
	o.do(t, "mia", "POST", base+"/messages", -1, other, 409, nil)

	message.Approval = quote.Approval
	o.do(t, "mia", "POST", base+"/messages", -1, message, 202, nil)
	o.settle()
	got := <-runs
	if got.Model != "vendor/picked" || got.Quote == nil || got.Quote.ID != quote.Approval || got.Quote.USD != quote.USD || !got.Quote.StrictLimit {
		t.Fatalf("turn = %+v quote = %+v", got, got.Quote)
	}
	o.do(t, "mia", "POST", base+"/messages", -1, message, 409, nil)
}
