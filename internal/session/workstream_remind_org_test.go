package session

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/Agent-Field/codeaf/internal/factory"
)

// orgRemindDoor is an organization's workstream door in a private Afi
// conversation: it records each workstream tool called.
type orgRemindDoor struct {
	calls []string
	args  []map[string]any
}

func (d *orgRemindDoor) Workstream(context.Context) (factory.OrgWorkstream, error) {
	return factory.OrgWorkstream{ID: "ws_1", Name: "Party"}, nil
}
func (d *orgRemindDoor) WritePage(context.Context, string, string, string) (string, error) {
	return "", nil
}
func (d *orgRemindDoor) Decide(context.Context, string) (string, error) { return "", nil }
func (d *orgRemindDoor) PrivateAfiCreation() bool                        { return true }
func (d *orgRemindDoor) Work(_ context.Context, tool string, args json.RawMessage) (string, error) {
	var parsed map[string]any
	_ = json.Unmarshal(args, &parsed)
	d.calls, d.args = append(d.calls, tool), append(d.args, parsed)
	if tool == "ws_creation_context" {
		return `{"id":"ws_1","rev":7,"orders":[]}`, nil
	}
	return `{"id":"or_1","kind":"reminder","on":false}`, nil
}

// AN ORGANIZATION'S WORKSTREAM GETS ws_remind TOO, routed to its server's
// order create, where Afi only drafts a paused order the person switches on.
func TestWsRemindInAnOrganizationsWorkstreamDraftsAPausedOrderOnItsServer(t *testing.T) {
	door := &orgRemindDoor{}
	agent := automationAgent(t, &scriptedCompleter{}, nil, func(c *Config) {
		c.Automations = nil
		c.Workstream = door
	})
	if !automationBeltHas(automationBelt(agent), wsRemindToolName) {
		t.Fatalf("an organization's workstream conversation has no ws_remind: %v", automationBelt(agent))
	}
	out, failed, err := agent.wsRemindTool(context.Background(), json.RawMessage(`{"title":"head count","when":{"in":"2h"},"say":"Send the venue the head count."}`))
	if err != nil || failed {
		t.Fatalf("%q %v %v", out, failed, err)
	}
	if len(door.calls) != 2 || door.calls[0] != "ws_creation_context" || door.calls[1] != "ws_order_create" {
		t.Fatalf("calls = %v", door.calls)
	}
	made := door.args[1]
	if made["kind"] != "reminder" || made["says"] != "Send the venue the head count." || made["when"] != "in 2h" || made["rev"] != float64(7) || made["name"] != "head count" {
		t.Fatalf("drafted %v", made)
	}
	if !strings.Contains(out, "switch") {
		t.Fatalf("the answer does not say it waits to be switched on: %q", out)
	}

	door.calls, door.args = nil, nil
	if _, failed, _ := agent.wsRemindTool(context.Background(), json.RawMessage(`{"title":"venue","when":{"every":"1h"},"say":"The venue replied.","look":{"afi":true,"condition":"a reply came","once":true},"budget_per_check_usd":0.2}`)); failed {
		t.Fatal("a plain-words watch was refused")
	}
	made = door.args[1]
	look, _ := made["look"].(map[string]any)
	if made["kind"] != "watch" || made["condition"] != "a reply came" || look["afi"] != true || made["once"] != true || made["when"] != "every 1h" || made["budget_per_run_usd"] != 0.2 {
		t.Fatalf("drafted %v", made)
	}
	// A watch on the server names what one check may spend.
	door.calls = nil
	if out, failed, _ := agent.wsRemindTool(context.Background(), json.RawMessage(`{"title":"venue","when":{"every":"1h"},"say":"x","look":{"afi":true,"condition":"y"}}`)); !failed || len(door.calls) != 0 || !strings.Contains(out, "spend") {
		t.Fatalf("a watch with no budget per check: %q %v", out, door.calls)
	}
}
