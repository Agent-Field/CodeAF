package session

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/Agent-Field/agentfield/sdk/go/ai"
	"github.com/Agent-Field/codeaf/internal/automation"
)

func wsRemindCall(id string, body map[string]any) step {
	raw, _ := json.Marshal(body)
	return func(context.Context, []ai.Message) (*ai.Response, error) {
		return toolResponse(id, wsRemindToolName, string(raw)), nil
	}
}

// A PERSONAL WORKSTREAM'S CONVERSATION CAN SET UP A REMINDER OR A WATCH for its
// workstream, and nothing else on a clock: the app-wide `automation` verb stays
// off its belt. An organization's workstream gets neither, because its orders
// never run on this computer.
func TestAWorkstreamsConversationCarriesTheRemindVerbOnly(t *testing.T) {
	store := automationStoreFor(t)
	for _, c := range []struct {
		mark           string
		remind, anyAll bool
	}{
		{"", false, true},
		{"ws-pantry", true, false},
		{"org:conn-1/ws-pantry", false, false},
	} {
		belt := automationBelt(&Agent{config: Config{Workspace: t.TempDir(), Automations: &Automations{Store: store}, Place: Place{Dir: markedDir(t, c.mark)}}})
		if automationBeltHas(belt, wsRemindToolName) != c.remind || automationBeltHas(belt, "automation") != c.anyAll {
			t.Fatalf("mark %q: belt %v", c.mark, belt)
		}
	}
}

// A reminder asked for in a workstream's conversation is the workstream's
// order: saved proposed before its card, answering nowhere but its own row
// (so a fired line waits in Needs you), and switched on only by the yes.
func TestAReminderAskedForInAWorkstreamIsItsOrderAfterTheYes(t *testing.T) {
	store := automationStoreFor(t)
	completer := &scriptedCompleter{steps: []step{
		wsRemindCall("r1", map[string]any{"title": "head count", "when": map[string]any{"in": "2h"}, "say": "Send the venue the final head count."}),
		finalText("done"),
	}}
	agent := automationAgent(t, completer, store, func(c *Config) { c.Place = Place{Dir: markedDir(t, "ws-party"), Workspace: c.Workspace} })
	events, err := agent.Submit(context.Background(), "remind me in two hours to send the venue the head count")
	if err != nil {
		t.Fatal(err)
	}
	drainAnsweringAutomation(t, events, func(event Event) {
		held, err := store.Get(event.Automation.Automation.ID)
		if err != nil || held.Status != automation.StatusProposed || held.Workstream != "ws-party" || held.AnswersIn != automation.ScopeNotHere || held.Kind() != automation.KindReminder {
			t.Errorf("while the card is up: %+v, %v", held, err)
		}
		agent.ResolveAutomation(event.Automation.ID, AutomationAnswer{Save: true})
	})
	all, _ := store.List()
	if len(all) != 1 || all[0].Status != automation.StatusActive {
		t.Fatalf("after the yes: %+v", all)
	}
}

// Work on a clock is set up under People and rules, never by this verb.
func TestTheRemindVerbRefusesWork(t *testing.T) {
	store := automationStoreFor(t)
	agent := automationAgent(t, &scriptedCompleter{}, store, func(c *Config) { c.Place = Place{Dir: markedDir(t, "ws-party"), Workspace: c.Workspace} })
	out, failed, err := agent.wsRemindTool(context.Background(), json.RawMessage(`{"when":{"every":"1d"},"do":"draft the update"}`))
	if err != nil || !failed || !strings.Contains(out, "People and rules") {
		t.Fatalf("%q %v %v", out, failed, err)
	}
	if all, _ := store.List(); len(all) != 0 {
		t.Fatalf("work was kept: %+v", all)
	}
}

// The page tells a Personal workstream's conversation the verb is there.
func TestAPersonalWorkstreamsPageNamesTheRemindVerb(t *testing.T) {
	store := automationStoreFor(t)
	for mark, want := range map[string]bool{"ws-party": true, "org:conn-1/ws-party": false} {
		c := Config{Workspace: t.TempDir(), Automations: &Automations{Store: store}, Place: Place{Dir: markedDir(t, mark)}, inWorkstream: true}
		if got := strings.Contains(c.workstreamFact(""), "use ws_remind"); got != want {
			t.Fatalf("mark %q: names ws_remind %v", mark, got)
		}
	}
}

// The page never tells a conversation holding ws_remind that nothing can be
// scheduled from it.
func TestAPersonalWorkstreamsPageDoesNotDenyItsClock(t *testing.T) {
	store := automationStoreFor(t)
	c := Config{Workspace: t.TempDir(), Automations: &Automations{Store: store}, Place: Place{Dir: markedDir(t, "ws-party")}}
	page := renderSystem(c)
	if strings.Contains(page, "NOTHING CAN BE SCHEDULED FROM HERE") || !strings.Contains(page, "`ws_remind`'s") {
		t.Fatal("the page denies the workstream's clock verb or does not name it")
	}
}

// A PLAIN-WORDS WATCH ("tell me when the venue replies", no command, files or
// tool) is kept with look.afi: Afi decides how to look at check time, and
// that look is work, so the order asks first until the person trusts it.
func TestAPlainWordsWatchIsKeptAsWorkThatAsksFirst(t *testing.T) {
	store := automationStoreFor(t)
	completer := &scriptedCompleter{steps: []step{
		wsRemindCall("w1", map[string]any{"title": "venue reply", "when": map[string]any{"every": "1h"},
			"look": map[string]any{"afi": true, "condition": "the venue replied about the date"}, "say": "The venue replied."}),
		finalText("done"),
	}}
	agent := automationAgent(t, completer, store, func(c *Config) { c.Place = Place{Dir: markedDir(t, "ws-party"), Workspace: c.Workspace} })
	events, err := agent.Submit(context.Background(), "tell me when the venue replies")
	if err != nil {
		t.Fatal(err)
	}
	carded := false
	drainAnsweringAutomation(t, events, func(event Event) {
		carded = true
		held, err := store.Get(event.Automation.Automation.ID)
		if err != nil || !held.AfiLooks() || held.Kind() != automation.KindWatch || held.Trust != automation.TrustAsksFirst {
			t.Errorf("while the card is up: %+v, %v", held, err)
		}
		agent.ResolveAutomation(event.Automation.ID, AutomationAnswer{Save: true})
	})
	if !carded {
		t.Fatal("no card came up for a plain-words watch")
	}
}
