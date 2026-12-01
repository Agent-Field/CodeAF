package serve

import (
	"context"
	"errors"
	"testing"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
)

func TestNamedAgentTaskCommentRequiresEstimateAndUsesSelectedModel(t *testing.T) {
	o, path := taskOrg(t, "edit")
	var turns []AgentTurn
	o.driverMode(t, spaceRunner(0, &turns))
	agent := o.agent(t, "santosh", "Critic", "Check the result.")
	o.do(t, "santosh", "PUT", path+"/agents/"+agent.ID, -1, nil, 200, nil)
	var chat api.AgentChat
	o.do(t, "santosh", "POST", path+"/chats", -1, api.AgentChatNew{Agent: agent.ID}, 201, &chat)
	task := o.task(t, "santosh", path, api.TaskCreate{Title: "Review draft", DoneBy: factory.TaskDoneBy{Kind: factory.TaskByPerson, ID: "santosh"}})
	comment := path + "/tasks/" + task.ID + "/comment"
	body := map[string]string{"text": "Review the draft", "agent_chat": chat.ID, "model": "vendor/picked"}
	o.do(t, "santosh", "POST", comment, -1, body, 409, nil)
	if len(turns) != 0 {
		t.Fatal("unapproved comment started a model turn")
	}

	o.h.config.TaskCommentEstimate = func(_ context.Context, _, model, text string) (float64, error) {
		if model != "vendor/picked" {
			return 0, errors.New("disallowed")
		}
		return 0.01, nil
	}
	var quote api.TaskCommentEstimate
	o.do(t, "santosh", "POST", comment+"/estimate", -1, body, 200, &quote)
	body["approval"] = quote.Approval
	var limit api.ScopeLimit
	o.do(t, "santosh", "GET", path+"/limits", -1, nil, 200, &limit)
	small := 0.01
	o.do(t, "santosh", "PUT", path+"/limits", limit.Rev, api.ScopeLimitPut{Month: limit.Month, LimitUSD: &small}, 200, &limit)
	o.do(t, "santosh", "POST", comment, -1, body, 402, nil)
	o.do(t, "santosh", "POST", comment+"/estimate", -1, body, 402, nil)
	if len(turns) != 0 {
		t.Fatal("over-budget comment started a model turn")
	}
	o.do(t, "santosh", "PUT", path+"/limits", limit.Rev, api.ScopeLimitPut{Month: limit.Month}, 200, nil)
	var event api.WorkstreamTaskEvent
	o.do(t, "santosh", "POST", comment, -1, body, 201, &event)
	o.settle()
	if len(turns) != 1 || turns[0].Model != "vendor/picked" || turns[0].Quote == nil || turns[0].Quote.ID != quote.Approval || turns[0].Quote.USD != quote.USD || turns[0].Agent.ID != agent.ID || event.Agent != agent.ID || event.Model != "vendor/picked" {
		t.Fatalf("turns = %+v, comment = %+v", turns, event)
	}
	o.do(t, "santosh", "POST", comment, -1, body, 409, nil)
	body["model"] = "vendor/disallowed"
	o.do(t, "santosh", "POST", comment+"/estimate", -1, body, 422, nil)
}
