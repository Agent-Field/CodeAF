package serve

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
)

func TestAfiTaskPolicyIsPrivateRevisionedAndEnforced(t *testing.T) {
	o := newWSOrg(t)
	ws, _, _, _ := o.orgScene(t)
	path := "/v1/workstreams/" + ws.ID + "/agent/permissions/task_edits"
	o.do(t, "mia", "PUT", path, 0, map[string]string{"mode": "never"}, 200, nil)
	o.do(t, "mia", "PUT", path, 0, map[string]string{"mode": "do_it"}, 412, nil)
	var other struct{ Mode string }
	o.do(t, "abir", "GET", path, -1, nil, 200, &other)
	if other.Mode != "do_it" {
		t.Fatalf("another viewer inherited Mia's policy: %+v", other)
	}
	result := make(chan error, 1)
	o.serverMode(t, func(ctx context.Context, turn AgentTurn) (AgentTurnEnd, error) {
		_, err := turn.Door.(workDoor).Work(ctx, "ws_task_create", json.RawMessage(`{"title":"Blocked","request":"Draft a checklist","goal":"Document a release","deliverable":"A checklist","acceptance":["Lists the checks","Uses plain words"]}`))
		result <- err
		return AgentTurnEnd{}, nil
	})
	o.do(t, "mia", "POST", "/v1/workstreams/"+ws.ID+"/agent/messages", -1, api.AgentMessageNew{Text: "Make a task."}, 202, nil)
	o.settle()
	if err := <-result; err == nil || err.Error() != "Afi's task editing permission is Never" {
		t.Fatalf("tool result = %v", err)
	}
}

func TestAfiPreferencesAreRevisionedAndReachThePrivateTurn(t *testing.T) {
	o := newWSOrg(t)
	ws, _, _, _ := o.orgScene(t)
	base := "/v1/workstreams/" + ws.ID + "/agent"
	body := api.AfiPreferencesSet{Tone: "warm", BriefLength: "short"}
	var saved api.AfiPreferences
	o.do(t, "mia", "PUT", base+"/preferences", -1, body, 428, nil)
	o.do(t, "mia", "PUT", base+"/preferences", 0, body, 200, &saved)
	o.do(t, "mia", "PUT", base+"/preferences", 0, body, 412, nil)
	if saved.Rev != 1 || saved.AfiPreferencesSet != body {
		t.Fatalf("saved = %+v", saved)
	}
	var other api.AfiPreferences
	o.do(t, "abir", "GET", base+"/preferences", -1, nil, 200, &other)
	if other != (api.AfiPreferences{}) {
		t.Fatalf("another viewer's preferences = %+v", other)
	}
	got := make(chan api.AfiPreferencesSet, 1)
	o.serverMode(t, func(ctx context.Context, turn AgentTurn) (AgentTurnEnd, error) {
		got <- turn.Preferences
		return AgentTurnEnd{}, nil
	})
	o.do(t, "mia", "POST", base+"/messages", -1, api.AgentMessageNew{Text: "How is work going?"}, 202, nil)
	o.settle()
	if want := <-got; want != body {
		t.Fatalf("turn preferences = %+v", want)
	}
}

func TestAfiSpendPolicyBlocksUnapprovedPrivateTurns(t *testing.T) {
	o := newWSOrg(t)
	ws, _, _, _ := o.orgScene(t)
	calls := make(chan struct{}, 1)
	o.serverMode(t, func(context.Context, AgentTurn) (AgentTurnEnd, error) {
		calls <- struct{}{}
		return AgentTurnEnd{}, nil
	})
	base := "/v1/workstreams/" + ws.ID + "/agent"
	message := api.AgentMessageNew{Text: "Check the plan"}
	path := base + "/permissions/spend"
	var p api.AfiPermission
	o.do(t, "mia", "PUT", path, 0, map[string]string{"mode": "never"}, 200, &p)
	if p.Effective || p.EffectiveSpendCapUSD == nil || *p.EffectiveSpendCapUSD != 0 {
		t.Fatalf("policy = %+v", p)
	}
	o.do(t, "mia", "POST", base+"/messages", -1, message, 403, nil)
	o.do(t, "mia", "PUT", path, p.Rev, map[string]string{"mode": "ask"}, 200, &p)
	o.do(t, "mia", "POST", base+"/messages", -1, message, 409, nil)
	o.settle()
	if len(calls) != 0 {
		t.Fatal("a blocked private turn called the model")
	}
	o.do(t, "mia", "PUT", path, p.Rev, map[string]string{"mode": "do_it"}, 200, &p)
	o.do(t, "mia", "POST", base+"/messages", -1, message, 202, nil)
	o.settle()
	if len(calls) != 1 {
		t.Fatal("existing unquoted route was unavailable under its default policy")
	}
}

func TestAfiPausePreferenceCancelsPrivateRunner(t *testing.T) {
	o := newWSOrg(t)
	_, ws, _, _ := o.orgScene(t)
	canceled := make(chan error, 1)
	o.serverMode(t, func(ctx context.Context, _ AgentTurn) (AgentTurnEnd, error) {
		select {
		case <-ctx.Done():
			canceled <- ctx.Err()
		case <-time.After(4 * time.Second):
			canceled <- nil
		}
		return AgentTurnEnd{}, nil
	})
	base := "/v1/workstreams/" + ws.ID + "/agent"
	o.do(t, "santosh", "PUT", base+"/preferences", 0, api.AfiPreferencesSet{PauseSeconds: 1}, 200, nil)
	o.do(t, "santosh", "POST", base+"/messages", -1, api.AgentMessageNew{Text: "Work an example."}, 202, nil)
	o.settle()
	if !errors.Is(<-canceled, context.DeadlineExceeded) {
		t.Fatal("the private runner was not paused by the preference")
	}
}

func TestAfiRetentionExpiresVisibleHistoryAndModelContext(t *testing.T) {
	o := newWSOrg(t)
	_, ws, _, _ := o.orgScene(t)
	seen := make(chan AgentTurn, 2)
	o.serverMode(t, func(ctx context.Context, turn AgentTurn) (AgentTurnEnd, error) {
		seen <- turn
		return AgentTurnEnd{}, nil
	})
	base := "/v1/workstreams/" + ws.ID + "/agent"
	o.do(t, "santosh", "PUT", base+"/preferences", 0, api.AfiPreferencesSet{RetentionDays: 1}, 200, nil)
	o.do(t, "santosh", "POST", base+"/messages", -1, api.AgentMessageNew{Text: "Old request"}, 202, nil)
	o.settle()
	first := <-seen
	o.now = o.now.Add(48 * time.Hour)
	o.do(t, "santosh", "POST", base+"/messages", -1, api.AgentMessageNew{Text: "Current request"}, 202, nil)
	o.settle()
	second := <-seen
	if first.Dir == second.Dir || slices.Contains(second.LeashWords, "Old request") {
		t.Fatalf("expired history reached the model: %+v", second.LeashWords)
	}
	var view api.WorkstreamAgent
	o.do(t, "santosh", "GET", base, -1, nil, 200, &view)
	for _, entry := range view.Entries {
		if entry.Text == "Old request" {
			t.Fatal("expired history was returned")
		}
	}
}

func TestAfiOrderDefaultAndPromotionRespectAuthorPreferences(t *testing.T) {
	o := newWSOrg(t)
	_, ws, _, _ := o.orgScene(t)
	created := make(chan string, 1)
	o.serverMode(t, func(ctx context.Context, turn AgentTurn) (AgentTurnEnd, error) {
		args, _ := json.Marshal(map[string]any{"rev": ws.Rev, "name": "Review launch", "when": "every 1h", "does": "Review launch notes"})
		raw, err := turn.Door.(workDoor).Work(ctx, "ws_order_create", args)
		created <- raw
		return AgentTurnEnd{}, err
	})
	base := "/v1/workstreams/" + ws.ID
	o.do(t, "santosh", "PUT", base+"/agent/preferences", 0, api.AfiPreferencesSet{TrustDefault: "earning", PromotionRuns: 2}, 200, nil)
	o.do(t, "santosh", "POST", base+"/agent/messages", -1, api.AgentMessageNew{Text: "Draft the order."}, 202, nil)
	o.settle()
	var order api.WorkstreamOrder
	if err := json.Unmarshal([]byte(<-created), &order); err != nil || order.TrustOverride != "earning" || order.On {
		t.Fatalf("draft order = %+v, %v", order, err)
	}
	path := base + "/orders/" + order.ID
	o.do(t, "santosh", "PATCH", path, order.Rev, map[string]string{"trust": "trusted"}, 409, nil)
	o.do(t, "santosh", "PUT", base+"/agent/preferences", 1, api.AfiPreferencesSet{}, 200, nil)
	o.do(t, "santosh", "PATCH", path, order.Rev, map[string]string{"trust": "trusted"}, 200, nil)
}

func TestAfiAskAnswerRequiresExactCurrentViewerApproval(t *testing.T) {
	o, path := taskOrg(t, "edit")
	made := o.task(t, "santosh", path, api.TaskCreate{Title: "Check the proof", DoneBy: factory.TaskDoneBy{Kind: factory.TaskByPerson, ID: "santosh"}})
	taskPath := path + "/tasks/" + made.ID
	var asked api.WorkstreamTask
	o.do(t, "santosh", "PATCH", taskPath, made.Rev, map[string]any{"ask": factory.TaskAsk{
		Title: "Publish it?", Options: []factory.TaskAskOption{{ID: "yes", Label: "Publish"}},
	}}, 200, &asked)
	req := api.AfiAskAnswerQuoteRequest{TaskAnswer: api.TaskAnswer{Ask: asked.Ask.ID, Option: "yes"}}
	quotePath := taskPath + "/afi-answer-quote"
	o.do(t, "santosh", "POST", quotePath, asked.Rev, req, 409, nil)
	req.Approved = true
	o.do(t, "abir", "POST", quotePath, asked.Rev, req, 403, nil)
	var quote api.AfiAskAnswerQuote
	o.do(t, "santosh", "POST", quotePath, asked.Rev, req, 200, &quote)
	result := make(chan []error, 1)
	o.serverMode(t, func(ctx context.Context, turn AgentTurn) (AgentTurnEnd, error) {
		door := turn.Door.(workDoor)
		args, _ := json.Marshal(map[string]string{"quote_id": quote.QuoteID})
		_, first := door.Work(ctx, "ws_ask_answer", args)
		_, replay := door.Work(ctx, "ws_ask_answer", args)
		_, mail := door.Work(ctx, "ws_mail", json.RawMessage(`{}`))
		result <- []error{first, replay, mail}
		return AgentTurnEnd{}, nil
	})
	o.do(t, "santosh", "POST", path+"/agent/messages", -1, api.AgentMessageNew{Text: "Apply the approved answer."}, 202, nil)
	o.settle()
	got := <-result
	if got[0] != nil || !errors.Is(got[1], errAfiAskApproval) || got[2] == nil || got[2].Error() != "Mail is not connected for this viewer" {
		t.Fatalf("tools returned %v", got)
	}
	var answered api.WorkstreamTask
	o.do(t, "santosh", "GET", taskPath, -1, nil, 200, &answered)
	if answered.Ask != nil || answered.AnsweredBy == nil || answered.AnsweredBy.ID != "santosh" {
		t.Fatalf("approved answer did not land: %+v", answered)
	}
}

func TestAfiAskAnswerKeepsAfiTaskAnswerWithoutLaunchingUnquotedWork(t *testing.T) {
	o, path := taskOrg(t, "edit")
	made := o.task(t, "santosh", path, api.TaskCreate{Title: "Review the rollout", DoneBy: factory.TaskDoneBy{Kind: factory.TaskByAfi}})
	taskPath := path + "/tasks/" + made.ID
	var asked api.WorkstreamTask
	o.do(t, "santosh", "PATCH", taskPath, made.Rev, map[string]any{"ask": factory.TaskAsk{
		Title: "Start with the test project?", Options: []factory.TaskAskOption{{ID: "yes", Label: "Start there"}},
	}}, 200, &asked)
	req := api.AfiAskAnswerQuoteRequest{
		TaskAnswer: api.TaskAnswer{Ask: asked.Ask.ID, Option: "yes"},
		Approved:   true,
	}
	var quote api.AfiAskAnswerQuote
	o.do(t, "santosh", "POST", taskPath+"/afi-answer-quote", asked.Rev, req, 200, &quote)
	result := make(chan error, 1)
	o.serverMode(t, func(ctx context.Context, turn AgentTurn) (AgentTurnEnd, error) {
		if turn.Task != nil {
			t.Error("the delegated answer launched an unquoted task run")
			return AgentTurnEnd{}, nil
		}
		args, _ := json.Marshal(map[string]string{"quote_id": quote.QuoteID})
		_, err := turn.Door.(workDoor).Work(ctx, "ws_ask_answer", args)
		result <- err
		return AgentTurnEnd{}, err
	})
	o.do(t, "santosh", "POST", path+"/agent/messages", -1, api.AgentMessageNew{Text: "Apply the approved answer."}, 202, nil)
	o.settle()
	if err := <-result; err != nil {
		t.Fatal(err)
	}
	var answered api.WorkstreamTask
	o.do(t, "santosh", "GET", taskPath, -1, nil, 200, &answered)
	if answered.Ask != nil || answered.AnsweredBy == nil || answered.State != factory.TaskUpNext {
		t.Fatalf("approved answer left the task %+v", answered)
	}
}
