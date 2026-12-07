package serve

import (
	"context"
	"encoding/json"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
)

// AN ORGANIZATION'S REMINDER FIRES ON ITS SERVER AND IS NEVER A TASK. Even a
// server that cannot run Afi keeps and fires one: it calls no model. Its line
// waits for the person who made it (GET /v1/orders/said), nobody else, until
// they dismiss it; a moment fires once.
func TestAnOrganizationsReminderSaysItsLineToItsMakerAndMakesNoTask(t *testing.T) {
	o, path := taskOrg(t, "edit")
	var made api.WorkstreamOrder
	o.do(t, "santosh", "POST", path+"/orders", -1, api.WorkstreamOrderNew{Kind: factory.OrderKindReminder, When: "in 2h", Says: "Send the venue the head count."}, 201, &made)
	if !made.On || made.Kind != factory.OrderKindReminder || made.Next == "" || made.Does != "" {
		t.Fatalf("the reminder = %+v", made)
	}
	var said api.OrdersSaid
	o.do(t, "santosh", "GET", "/v1/orders/said", -1, nil, 200, &said)
	if len(said.Lines) != 0 {
		t.Fatalf("a reminder not yet due says %+v", said)
	}
	o.h.runDueOrders(time.Now().Add(3 * time.Hour))
	if tasks := o.tasks(t, "santosh", path); len(tasks) != 0 {
		t.Fatalf("a reminder made tasks: %+v", tasks)
	}
	o.do(t, "santosh", "GET", "/v1/orders/said", -1, nil, 200, &said)
	if len(said.Lines) != 1 || said.Lines[0].Order != made.ID || said.Lines[0].Text != "Send the venue the head count." || said.Lines[0].Run != 1 || said.Lines[0].WS == "" {
		t.Fatalf("the maker's lines = %+v", said)
	}
	var others api.OrdersSaid
	o.do(t, "abir", "GET", "/v1/orders/said", -1, nil, 200, &others)
	if len(others.Lines) != 0 {
		t.Fatalf("someone else reads the maker's line: %+v", others)
	}
	// It fired once: the next look says nothing new.
	o.h.runDueOrders(time.Now().Add(6 * time.Hour))
	var list api.WorkstreamOrders
	o.do(t, "santosh", "GET", path+"/orders", -1, nil, 200, &list)
	if len(list.Orders) != 1 || list.Orders[0].On || list.Orders[0].Runs != 1 {
		t.Fatalf("a fired moment = %+v", list.Orders)
	}
	// Only its maker dismisses it; then it is gone.
	o.do(t, "abir", "POST", path+"/orders/"+made.ID+"/said/dismiss", -1, api.OrderSaidDismiss{Run: 1}, 403, nil)
	o.do(t, "santosh", "POST", path+"/orders/"+made.ID+"/said/dismiss", -1, api.OrderSaidDismiss{Run: 1}, 200, nil)
	o.do(t, "santosh", "GET", "/v1/orders/said", -1, nil, 200, &said)
	if len(said.Lines) != 0 {
		t.Fatalf("a dismissed line still waits: %+v", said)
	}
	// A watch's command or files are refused in plain words.
	var refused struct {
		Error string `json:"error"`
	}
	off := false
	o.do(t, "santosh", "POST", path+"/orders", -1, api.WorkstreamOrderNew{Kind: factory.OrderKindWatch, When: "every 1h", Says: "x", Condition: "y",
		Look: &factory.OrderLook{Command: "ls"}, BudgetPerRunUSD: 0.1, On: &off}, 422, &refused)
	if !strings.Contains(refused.Error, "organization's server") {
		t.Fatalf("a command look was refused with %q", refused.Error)
	}
}

// AN ORGANIZATION'S WATCH CHECKS AS A TURN OF THE WORKSTREAM'S AGENT, capped
// at its budget per check, and only once Start without asking covers that
// budget: switching it on otherwise is refused, so no check runs unapproved.
// The check is not a task and may change nothing; it speaks on the change.
func TestAnOrganizationsWatchChecksAsACappedAgentTurnAndSpeaksOnTheChange(t *testing.T) {
	o, path := taskOrg(t, "edit")
	var mu sync.Mutex
	var turns []AgentTurn
	answers := []string{"NO\nnothing from the venue yet", "YES\nthe venue wrote at 09:12"}
	o.serverMode(t, func(ctx context.Context, turn AgentTurn) (AgentTurnEnd, error) {
		mu.Lock()
		n := len(turns)
		turns = append(turns, turn)
		mu.Unlock()
		turn.Step(api.AgentEntryAgent, answers[min(n, len(answers)-1)], "", false)
		return AgentTurnEnd{USD: 0.01}, nil
	})
	o.h.config.WorkstreamAgentModel = func(string) string { return "deepseek/deepseek-v4.1-flash" }
	body := api.WorkstreamOrderNew{Kind: factory.OrderKindWatch, When: "every 1h", Says: "The venue replied.", Condition: "a reply from the venue is in the files",
		Look: &factory.OrderLook{Afi: true}, BudgetPerRunUSD: 0.2}
	o.do(t, "santosh", "POST", path+"/orders", -1, body, 409, nil)

	var ws api.Workstream
	o.do(t, "santosh", "GET", path, -1, nil, 200, &ws)
	rules := ws.Rules
	rules.StartWithoutAskingUSD = 1
	o.do(t, "santosh", "PATCH", path, ws.Rev, api.WorkstreamPatch{Rules: &rules}, 200, nil)
	var made api.WorkstreamOrder
	o.do(t, "santosh", "POST", path+"/orders", -1, body, 201, &made)

	o.h.runDueOrders(time.Now().Add(2 * time.Hour))
	waitFor(t, func() bool { mu.Lock(); defer mu.Unlock(); return len(turns) == 1 })
	var said api.OrdersSaid
	waitFor(t, func() bool {
		var list api.WorkstreamOrders
		o.do(t, "santosh", "GET", path+"/orders", -1, nil, 200, &list)
		return len(list.Orders) == 1 && list.Orders[0].Seen == "no"
	})
	o.do(t, "santosh", "GET", "/v1/orders/said", -1, nil, 200, &said)
	if len(said.Lines) != 0 {
		t.Fatalf("a no spoke: %+v", said)
	}
	o.h.runDueOrders(time.Now().Add(4 * time.Hour))
	waitFor(t, func() bool {
		o.do(t, "santosh", "GET", "/v1/orders/said", -1, nil, 200, &said)
		return len(said.Lines) == 1
	})
	if said.Lines[0].Text != "The venue replied." || !strings.Contains(said.Lines[0].Detail, "09:12") {
		t.Fatalf("the line = %+v", said.Lines[0])
	}
	mu.Lock()
	turn := turns[0]
	mu.Unlock()
	if turn.Task != nil || turn.Asker != "santosh" || turn.SpendCapUSD != 0.2 || turn.Model != "deepseek/deepseek-v4.1-flash" || !strings.Contains(turn.Text, "a reply from the venue is in the files") {
		t.Fatalf("the check = %+v", turn)
	}
	door, ok := turn.Door.(interface {
		Work(context.Context, string, json.RawMessage) (string, error)
	})
	if !ok {
		t.Fatal("the check's door has no workstream tools")
	}
	if _, err := door.Work(context.Background(), "ws_task_create", json.RawMessage(`{"title":"x"}`)); err == nil {
		t.Fatal("a watch's check created a task")
	}
	if tasks := o.tasks(t, "santosh", path); len(tasks) != 0 {
		t.Fatalf("a watch's check made tasks: %+v", tasks)
	}
}
