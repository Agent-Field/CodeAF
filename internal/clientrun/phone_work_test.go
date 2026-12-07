package clientrun

import (
	"context"
	"encoding/json"
	"slices"
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/appwire"
	"github.com/Agent-Field/codeaf/internal/clientproto"
	"github.com/Agent-Field/codeaf/internal/phoneops"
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

type phoneStopEngine struct {
	phoneWorkEngine
	PhoneFactory
	applied int
}

func (e *phoneStopEngine) ListTasks(string) ([]appwire.Task, error) {
	return []appwire.Task{e.task.Task, {ID: "failed-task", Agent: chat, State: appwire.TaskFailed}}, nil
}

func (e *phoneStopEngine) ActOnTask(id, action, _, _ string) error {
	if id != e.task.Task.ID || action != "stop" {
		return appwire.Errorf(appwire.CodeBadParams, "unexpected task control")
	}
	e.applied++
	e.task.Task.State, e.task.Task.Ending = appwire.TaskFailed, "stopped"
	return nil
}

func (e *phoneStopEngine) PhoneFactoryControl(_ context.Context, id, version int, action string, _ bool) error {
	if id != 42 || action != "stop" || version != 7 || e.applied > 0 {
		return appwire.Errorf(appwire.CodeConflict, "job has changed")
	}
	e.applied++
	return nil
}

func TestPhoneWorkStopSettlesAndReplays(t *testing.T) {
	for _, kind := range []string{"task", "factory_job"} {
		t.Run(kind, func(t *testing.T) {
			g := newRig(t)
			g.r.cfg.LocalChats = func() ([]string, bool) { return []string{chat}, true }
			e := &phoneStopEngine{phoneWorkEngine: phoneWorkEngine{
				Engine: g.e, task: appwire.TaskPage{Task: appwire.Task{ID: "task", Agent: chat}},
			}}
			g.r.cfg.Engine = e
			grant := g.enroll(t, []string{"tasks.list"}, clientproto.MethodWork)
			c := Client{ID: grant.Device, Ver: grant.Ver, Reads: grant.Reads, Methods: grant.Methods}
			listing, err := g.dir.List(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			p := map[string]any{"kind": kind, "action": "stop", "key": "stop-once"}
			id := "task"
			if kind == "task" {
				p["chat"] = chat
			} else {
				id, p["version"] = "42", 7
			}
			p["id"] = id
			send := func(number int64, state, reason, receiptID string, applied int) {
				t.Helper()
				g.queueCall(t, number, clientproto.MethodWork, g.s.dev.ID(), p, false, time.Minute)
				if err := g.r.Step(t.Context()); err != nil {
					t.Fatal(err)
				}
				reply := g.r.liveRead(c, listing, clientproto.LiveRequest{
					Method: "phone.receipt", Params: mustJSON(map[string]any{"key": p["key"]}),
				})
				var got phoneops.Result
				if reply.Error != "" || json.Unmarshal(reply.Result, &got) != nil ||
					got.State != state || got.Reason != reason || got.Kind != kind || got.ID != receiptID || e.applied != applied {
					t.Fatalf("stop receipt = %s (error %q), applied %d", reply.Result, reply.Error, e.applied)
				}
			}
			send(1, "accepted", "", id, 1)
			send(2, "accepted", "", id, 1)
			p["key"] = "stop-from-stale-view"
			if kind == "factory_job" {
				send(3, "refused", "action_refused", "", 1)
			} else {
				reply := g.r.liveRead(c, listing, clientproto.LiveRequest{
					Method: "phone.tasks", Params: mustJSON(map[string]string{"id": id, "chat": chat}),
				})
				var got struct{ Task appwire.Task }
				if reply.Error != "" || json.Unmarshal(reply.Result, &got) != nil || got.Task.Ending != "stopped" || got.Task.State != "stopped" {
					t.Fatalf("task after stop = %s (error %q)", reply.Result, reply.Error)
				}
				list := g.r.liveRead(c, listing, clientproto.LiveRequest{
					Method: "phone.tasks", Params: mustJSON(map[string]string{"chat": chat}),
				})
				var page workPage[appwire.Task]
				if list.Error != "" || json.Unmarshal(list.Result, &page) != nil ||
					len(page.Rows) != 2 || page.Rows[0].State != "failed" || page.Rows[1].State != "stopped" ||
					page.Counts["stopped"] != 1 || page.Counts["failed"] != 1 {
					t.Fatalf("task list after stop = %s (error %q)", list.Result, list.Error)
				}
			}
		})
	}
}

type phoneTaskDetailEngine struct {
	phoneWorkEngine
	appwire.Talker
}

func (e phoneTaskDetailEngine) TaskEntries(string, string, int) ([]appwire.Entry, bool, error) {
	return nil, false, nil
}

func TestPhoneTaskDetailAdvertisesActionsForItsState(t *testing.T) {
	g := newRig(t)
	g.r.cfg.LocalChats = func() ([]string, bool) { return []string{chat}, true }
	grant := g.enroll(t, []string{"tasks.list"}, clientproto.MethodWork)
	client := Client{ID: grant.Device, Ver: grant.Ver, Reads: grant.Reads, Methods: grant.Methods}
	listing, err := g.dir.List(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	req := clientproto.LiveRequest{Method: "phone.tasks", Params: mustJSON(phoneWorkParams{Chat: chat, ID: "task"})}
	for _, tc := range []struct {
		name   string
		state  string
		paused bool
		want   []string
	}{
		{"running", "running", false, []string{"note", "pause", "stop"}},
		{"held_running_row", "running", true, []string{"note", "resume", "stop"}},
		{"paused", "paused", true, []string{"note", "resume", "stop"}},
		{"interrupted", "paused", false, nil},
		{"waiting", "waiting", false, []string{"note", "pause", "stop"}},
		{"done", "done", false, nil},
		{"failed", "failed", true, nil},
		{"stopped", "stopped", false, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			g.r.cfg.Engine = phoneTaskDetailEngine{phoneWorkEngine: phoneWorkEngine{Engine: g.e, task: appwire.TaskPage{Task: appwire.Task{
				ID: "task", Agent: chat, State: tc.state, Paused: tc.paused,
			}}}}
			reply := g.r.liveRead(client, listing, req)
			var got struct{ Actions []string }
			if reply.Error != "" || json.Unmarshal(reply.Result, &got) != nil || !slices.Equal(got.Actions, tc.want) {
				t.Fatalf("task detail = %s (error %q), want actions %v", reply.Result, reply.Error, tc.want)
			}
		})
	}
}
