package serve

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
)

// AFI DRAFTS AN ORGANIZATION'S REMINDER OR WATCH PAUSED, as it drafts work:
// ws_order_create takes kind, says, condition, look and once, and the person
// who looks after the workstream switches it on. A command look is refused
// in plain words.
func TestAfiDraftsAPausedReminderOrWatchOnTheServer(t *testing.T) {
	o := newWSOrg(t)
	_, ws, _, _ := o.orgScene(t)
	results := make(chan []string, 1)
	o.serverMode(t, func(ctx context.Context, turn AgentTurn) (AgentTurnEnd, error) {
		var out []string
		for _, args := range []map[string]any{
			{"rev": ws.Rev, "name": "Head count", "kind": "reminder", "when": "in 2h", "says": "Send the venue the head count."},
			{"rev": ws.Rev, "name": "Venue reply", "kind": "watch", "when": "every 1h", "says": "The venue replied.", "condition": "a reply is in the files", "look": map[string]any{"afi": true}, "budget_per_run_usd": 0.2, "once": true},
			{"rev": ws.Rev, "name": "Bad", "kind": "watch", "when": "every 1h", "says": "x", "condition": "y", "look": map[string]any{"command": "ls"}, "budget_per_run_usd": 0.2},
		} {
			raw, _ := json.Marshal(args)
			got, err := turn.Door.(workDoor).Work(ctx, "ws_order_create", raw)
			if err != nil {
				got = "ERR " + err.Error()
			}
			out = append(out, got)
		}
		results <- out
		return AgentTurnEnd{}, nil
	})
	base := "/v1/workstreams/" + ws.ID
	o.do(t, "santosh", "POST", base+"/agent/messages", -1, api.AgentMessageNew{Text: "Remind me and watch for the venue."}, 202, nil)
	o.settle()
	out := <-results
	var reminder, watch api.WorkstreamOrder
	if err := json.Unmarshal([]byte(out[0]), &reminder); err != nil || reminder.Kind != factory.OrderKindReminder || reminder.On || reminder.Says != "Send the venue the head count." {
		t.Fatalf("the reminder = %s", out[0])
	}
	if err := json.Unmarshal([]byte(out[1]), &watch); err != nil || watch.Kind != factory.OrderKindWatch || watch.On || watch.Look == nil || !watch.Look.Afi || !watch.Once {
		t.Fatalf("the watch = %s", out[1])
	}
	if !strings.Contains(out[2], "organization's server") {
		t.Fatalf("a command look = %s", out[2])
	}
	o.do(t, "santosh", "PATCH", base+"/orders/"+reminder.ID, reminder.Rev, map[string]bool{"on": true}, 200, nil)
}
