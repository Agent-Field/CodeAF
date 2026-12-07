package serve

import (
	"testing"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
)

// A TEAM'S WEEKLY STATUS, REVIEWED BY A PERSON, REACHES THE TEAM AS AN INBOX
// ITEM: the run's task of a standing order on a team-owned workstream is done,
// abir (who looks after it) sends the reviewed draft, and every other member
// of the owning team (santosh) finds it in their Inbox's mentions. A draft
// still running cannot be sent, nor one from a task no order made, nor from a
// workstream a person owns; sending twice delivers once.
func TestAReviewedWeeklyStatusReachesTheTeamsInbox(t *testing.T) {
	o := newWSOrg(t)
	ws := o.create(t, "abir", api.WorkstreamNew{Name: "Webhook reliability", Owner: &api.WorkstreamOwner{Kind: "team", ID: "tm_platform"}})
	path := "/v1/workstreams/" + ws.ID
	came := factory.TaskCameFrom{Kind: factory.TaskByOrder, OrderID: "or_weekly", Name: "Every Friday at 16:00", Run: 3}
	run := o.task(t, "abir", path, api.TaskCreate{Title: "Weekly status", Request: "Draft this week's team status.", CameFrom: &came, DoneBy: factory.TaskDoneBy{Kind: factory.TaskByPerson, ID: "abir"}})
	plain := o.task(t, "abir", path, api.TaskCreate{Title: "Not an order", DoneBy: factory.TaskDoneBy{Kind: factory.TaskByPerson, ID: "abir"}})
	draft := map[string]any{"text": "This week: retries shipped, two incidents closed."}

	// Not done yet: nobody has approved the draft.
	o.do(t, "abir", "POST", path+"/tasks/"+run.ID+"/send_to_team", -1, draft, 409, nil)
	var done api.WorkstreamTask
	o.do(t, "abir", "PATCH", path+"/tasks/"+run.ID, run.Rev, map[string]any{"state": "done"}, 200, &done)

	o.do(t, "abir", "POST", path+"/tasks/"+plain.ID+"/send_to_team", -1, draft, 422, nil)
	o.do(t, "abir", "POST", path+"/tasks/"+run.ID+"/send_to_team", -1, map[string]any{"text": " "}, 422, nil)
	o.do(t, "mia", "POST", path+"/tasks/"+run.ID+"/send_to_team", -1, draft, 404, nil)

	var sent api.TeamStatusSent
	o.do(t, "abir", "POST", path+"/tasks/"+run.ID+"/send_to_team", -1, draft, 200, &sent)
	if sent.Team != "tm_platform" || len(sent.SentTo) != 1 || sent.SentTo[0] != "santosh" {
		t.Fatalf("sent = %+v", sent)
	}
	var again api.TeamStatusSent
	o.do(t, "abir", "POST", path+"/tasks/"+run.ID+"/send_to_team", -1, draft, 200, &again)
	if len(again.SentTo) != 0 || len(again.AlreadySent) != 1 {
		t.Fatalf("sending twice = %+v", again)
	}

	var inbox struct {
		Notifications []struct {
			MessageID string `json:"message_id"`
			Sender    string
		}
	}
	o.do(t, "santosh", "GET", "/v1/messages/mentions", -1, nil, 200, &inbox)
	if len(inbox.Notifications) != 1 || inbox.Notifications[0].Sender != "abir" {
		t.Fatalf("santosh's inbox = %+v", inbox)
	}
	var thread struct {
		Messages []struct{ Text string }
	}
	o.do(t, "santosh", "GET", "/v1/messages/direct/abir", -1, nil, 200, &thread)
	if len(thread.Messages) != 1 || thread.Messages[0].Text != "This week: retries shipped, two incidents closed." {
		t.Fatalf("santosh reads %+v", thread)
	}

	// A person-owned workstream has no team to send to.
	mine := o.create(t, "santosh", api.WorkstreamNew{Name: "Launch plan"})
	minePath := "/v1/workstreams/" + mine.ID
	own := o.task(t, "santosh", minePath, api.TaskCreate{Title: "Weekly status", CameFrom: &came, DoneBy: factory.TaskDoneBy{Kind: factory.TaskByPerson, ID: "santosh"}})
	o.do(t, "santosh", "PATCH", minePath+"/tasks/"+own.ID, own.Rev, map[string]any{"state": "done"}, 200, nil)
	o.do(t, "santosh", "POST", minePath+"/tasks/"+own.ID+"/send_to_team", -1, draft, 422, nil)
}
