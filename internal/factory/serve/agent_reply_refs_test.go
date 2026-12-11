package serve

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
)

func TestAfiReplyReferencesOnlyRowsReadInTheTurn(t *testing.T) {
	o := newWSOrg(t)
	ws := o.create(t, "santosh", api.WorkstreamNew{Name: "Roadmap"})
	path := "/v1/workstreams/" + ws.ID
	made := o.task(t, "santosh", path, api.TaskCreate{Title: "Release checklist", DoneBy: factory.TaskDoneBy{Kind: factory.TaskByPerson, ID: "santosh"}})
	other := o.task(t, "santosh", path, api.TaskCreate{Title: "Other task", DoneBy: factory.TaskDoneBy{Kind: factory.TaskByPerson, ID: "santosh"}})
	o.do(t, "santosh", "PATCH", path+"/tasks/"+other.ID, int(other.Rev),
		api.TaskPatchBody{"owner": factory.TaskOwner{Kind: factory.TaskOwnerEveryone}}, 200, nil)
	o.serverMode(t, func(ctx context.Context, turn AgentTurn) (AgentTurnEnd, error) {
		if turn.Text == "Read the task" {
			if _, err := turn.Door.(workDoor).Work(ctx, "ws_tasks", json.RawMessage(`{"task":"`+made.ID+`"}`)); err != nil {
				return AgentTurnEnd{}, err
			}
		}
		if turn.Text == "Read my assignments" {
			if _, err := turn.Door.(workDoor).Work(ctx, "ws_tasks", json.RawMessage(`{"assigned_to_me":true}`)); err != nil {
				return AgentTurnEnd{}, err
			}
		}
		turn.Step(api.AgentEntryAgent, "The Release checklist is ready. Other task and Invented task are unrelated.", "", false)
		return AgentTurnEnd{}, nil
	})
	for _, tc := range []struct {
		text string
		want bool
	}{{"Read the task", true}, {"Read my assignments", true}, {"Answer without reading", false}} {
		o.do(t, "santosh", "POST", path+"/agent/messages", -1, api.AgentMessageNew{Text: tc.text}, 202, nil)
		o.settle()
		var out struct {
			Entries []struct {
				Kind       string
				References []struct{ Kind, ID, Title string }
			}
		}
		o.do(t, "santosh", "GET", path+"/agent", -1, nil, 200, &out)
		last := out.Entries[len(out.Entries)-1]
		if tc.want && (len(last.References) != 1 || last.References[0].Kind != "task" || last.References[0].ID != made.ID || last.References[0].Title != made.Title) || !tc.want && len(last.References) != 0 {
			t.Fatalf("%s reply: %+v", tc.text, last)
		}
	}
}
