package serve

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
)

// ONLY THE OWNER MARKS REVIEWED AFI WORK DONE (review round 3 of PR 3170):
// abir edits santosh's shared project, which reviews Afi's work (two people).
// abir's PATCH state done on santosh's up-next Afi task made it done with no
// review and released what waited on it; on one where Afi had asked santosh a
// question it cleared the question unanswered. Both are refused 403 and
// nothing changes; santosh's own done still stands.
func TestAnEditorDoesNotMarkTheOwnersReviewedAfiTaskDone(t *testing.T) {
	o, path := taskOrg(t, "edit")
	afi := factory.TaskDoneBy{Kind: factory.TaskByAfi}
	compare := o.task(t, "santosh", path, api.TaskCreate{Title: "Compare the tools", DoneBy: afi})
	write := o.task(t, "santosh", path, api.TaskCreate{Title: "Write it up", DoneBy: afi, WaitingOn: []string{compare.ID}})
	var refusal struct {
		Error string `json:"error"`
	}
	got := taskIn(t, o, path, compare.ID)
	o.do(t, "abir", "PATCH", path+"/tasks/"+compare.ID, got.Rev, map[string]any{"state": "done"}, 403, &refusal)
	if refusal.Error != factory.ErrReviewedDone {
		t.Fatalf("abir's done refused in other words: %q", refusal.Error)
	}
	if after := taskIn(t, o, path, compare.ID); after.State != factory.TaskUpNext || after.Rev != got.Rev {
		t.Fatalf("after abir's refused done the task is %s (rev %d)", after.State, after.Rev)
	}
	if w := taskIn(t, o, path, write.ID); w.State != factory.TaskUpNext {
		t.Fatalf("what waits on it is %s", w.State)
	}

	q := o.task(t, "santosh", path, api.TaskCreate{Title: "Pick one", DoneBy: afi})
	run := &agentDoor{h: o.h, id: path[len("/v1/workstreams/"):], asker: "santosh", runTask: q.ID}
	if _, err := run.Work(context.Background(), "ws_task_update", json.RawMessage(`{"task":"`+q.ID+`","ask":{"title":"Which tool?","options":[{"label":"A","recommended":true},{"label":"B"}]}}`)); err != nil {
		t.Fatal(err)
	}
	asked := taskIn(t, o, path, q.ID)
	o.do(t, "abir", "PATCH", path+"/tasks/"+q.ID, asked.Rev, map[string]any{"state": "done"}, 403, nil)
	if after := taskIn(t, o, path, q.ID); after.State != factory.TaskNeeds || after.Ask == nil {
		t.Fatalf("abir's done cleared santosh's question: %s, ask %v", after.State, after.Ask)
	}

	var own api.WorkstreamTask
	o.do(t, "santosh", "PATCH", path+"/tasks/"+compare.ID, got.Rev, map[string]any{"state": "done"}, 200, &own)
	if own.State != factory.TaskDone {
		t.Fatalf("santosh's own done: %s", own.State)
	}
}
