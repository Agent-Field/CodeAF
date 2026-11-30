package clientrun

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/Agent-Field/codeaf/internal/appwire"
	"github.com/Agent-Field/codeaf/internal/clientproto"
)

type phoneWorkEngine struct {
	appwire.Engine
	appwire.Worker
	task appwire.TaskPage
}

func (e phoneWorkEngine) GetTask(string) (appwire.TaskPage, error) { return e.task, nil }

func TestPhoneWorkRequiresSignedScopeAndMatchingTaskOwner(t *testing.T) {
	g := newRig(t)
	g.r.cfg.LocalChats = func() ([]string, bool) { return []string{chat}, true }
	engine := phoneWorkEngine{Engine: g.e, task: appwire.TaskPage{Task: appwire.Task{ID: "task", Agent: otherChat}}}
	g.r.cfg.Engine = engine
	list, err := g.dir.List(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	client := Client{ID: "phone", Reads: []string{"tasks.list"}}
	req := clientproto.LiveRequest{Method: "phone.tasks", Params: mustJSON(phoneWorkParams{Chat: chat, ID: "task"})}
	if got := g.r.liveRead(client, list, req); got.Error != "method_denied" {
		t.Fatalf("unsigned work capability: %+v", got)
	}
	client.Methods = []string{clientproto.MethodWork}
	if got := g.r.liveRead(client, list, req); got.Error != "not_holder" {
		t.Fatalf("task owned by another chat: %+v", got)
	}
	engine.task.Task.Agent = chat
	g.r.cfg.Engine = engine
	got := g.r.liveRead(client, list, req)
	var out struct{ Task appwire.Task }
	if got.Error != "" || json.Unmarshal(got.Result, &out) != nil || out.Task.ID != "task" {
		t.Fatalf("scoped task: %+v", got)
	}
}
