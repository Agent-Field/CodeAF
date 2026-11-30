package serve

import (
	"context"
	"testing"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
)

func TestTaskFollowIsPrivateAndReceivesNewComments(t *testing.T) {
	o, path := taskOrg(t, "view")
	task := o.task(t, "santosh", path, api.TaskCreate{Title: "Review the plan", DoneBy: factory.TaskDoneBy{Kind: factory.TaskByAfi}})
	url := path + "/tasks/" + task.ID
	o.do(t, "santosh", "POST", url+"/comment", -1, map[string]string{"text": "Before follow"}, 201, nil)
	var state struct{ Following bool }
	o.do(t, "mia", "PUT", url+"/follow", -1, map[string]bool{"on": true}, 404, nil)
	o.do(t, "abir", "PUT", url+"/follow", -1, map[string]bool{"on": true}, 200, &state)
	if !state.Following {
		t.Fatal("follow was not saved")
	}
	var read struct {
		Following bool
		ForYou    *factory.TaskForYou        `json:"for_you"`
		Updates   *factory.TaskFollowUpdates `json:"follow_updates"`
	}
	o.do(t, "abir", "GET", url, -1, nil, 200, &read)
	if !read.Following || read.ForYou != nil {
		t.Fatalf("after follow: %+v", read)
	}
	o.do(t, "santosh", "POST", url+"/comment", -1, map[string]string{"text": "After follow"}, 201, nil)
	o.do(t, "abir", "GET", url, -1, nil, 200, &read)
	if read.ForYou == nil || read.ForYou.Comments != 1 {
		t.Fatalf("expected one new comment: %+v", read.ForYou)
	}
	o.do(t, "santosh", "POST", url+"/transition", task.Rev, map[string]string{"state": "wont_do"}, 200, nil)
	o.do(t, "abir", "GET", url, -1, nil, 200, &read)
	if read.Updates == nil || read.Updates.Count != 1 || read.Updates.Last.Kind != factory.TaskEventState {
		t.Fatalf("follower update: %+v", read.Updates)
	}
	o.do(t, "abir", "GET", url+"/events?seen=1", -1, nil, 200, nil)
	read.Updates = nil
	o.do(t, "abir", "GET", url, -1, nil, 200, &read)
	if read.Updates != nil {
		t.Fatalf("reading the thread should clear updates: %+v", read.Updates)
	}
	state.Following = false
	o.do(t, "santosh", "GET", url, -1, nil, 200, &state)
	if state.Following {
		t.Fatal("another viewer saw the follower's preference")
	}
	o.do(t, "abir", "PUT", url+"/follow", -1, map[string]bool{"on": false}, 200, &state)
	if state.Following {
		t.Fatal("unfollow was not saved")
	}
}

func TestTaskWontDoKeepsOwnerReasonAndClosesAsks(t *testing.T) {
	o, path := taskOrg(t, "edit")
	task := o.task(t, "santosh", path, api.TaskCreate{Title: "Keep the decision", DoneBy: factory.TaskDoneBy{Kind: factory.TaskByAfi}})
	url := path + "/tasks/" + task.ID
	var asked api.WorkstreamTask
	o.do(t, "santosh", "PATCH", url, task.Rev, map[string]any{"ask": factory.TaskAsk{Title: "Proceed?"}}, 200, &asked)
	body := map[string]string{"state": "wont_do", "reason": "No longer needed"}
	o.do(t, "abir", "POST", url+"/transition", asked.Rev, body, 403, nil)
	o.do(t, "santosh", "POST", url+"/transition", task.Rev, body, 412, nil)
	var closed api.WorkstreamTask
	o.do(t, "santosh", "POST", url+"/transition", asked.Rev, body, 200, &closed)
	if closed.State != "wont_do" || closed.Owner != task.Owner || closed.StateReason != body["reason"] || closed.Ask != nil {
		t.Fatalf("closed task: %+v", closed)
	}
	got := o.tasks(t, "santosh", path)
	if len(got) != 1 || got[0].State != "wont_do" {
		t.Fatalf("closed task missing from list: %+v", got)
	}
}

func TestTaskReadsShowOnlyRecordedTaskSpend(t *testing.T) {
	o, path := taskOrg(t, "view")
	o.serverMode(t, func(_ context.Context, _ AgentTurn) (AgentTurnEnd, error) {
		return AgentTurnEnd{USD: 0.125}, nil
	})
	task := o.task(t, "santosh", path, api.TaskCreate{Title: "Calculate a total", DoneBy: factory.TaskDoneBy{Kind: factory.TaskByAfi}})
	other := o.task(t, "santosh", path, api.TaskCreate{Title: "Unstarted", DoneBy: factory.TaskDoneBy{Kind: factory.TaskByAfi}})
	url := path + "/tasks/" + task.ID
	o.do(t, "santosh", "PATCH", url, task.Rev, map[string]string{"state": "running"}, 200, nil)
	waitFor(t, func() bool {
		var work api.TaskWork
		o.do(t, "abir", "GET", url+"/work", -1, nil, 200, &work)
		return work.USD == 0.125
	})
	var single struct {
		Spend *float64 `json:"spend_usd"`
	}
	o.do(t, "abir", "GET", url, -1, nil, 200, &single)
	if single.Spend == nil || *single.Spend != 0.125 {
		t.Fatalf("single task spend = %v", single.Spend)
	}
	var list struct {
		Tasks []struct {
			ID    string
			Spend *float64 `json:"spend_usd"`
		}
	}
	o.do(t, "abir", "GET", path+"/tasks", -1, nil, 200, &list)
	for _, row := range list.Tasks {
		switch {
		case row.ID == task.ID && (row.Spend == nil || *row.Spend != 0.125):
			t.Fatalf("missing task spend: %+v", row)
		case row.ID == other.ID && row.Spend != nil:
			t.Fatalf("spend leaked to another task: %+v", row)
		}
	}
	o.do(t, "mia", "GET", url, -1, nil, 404, nil)
}
