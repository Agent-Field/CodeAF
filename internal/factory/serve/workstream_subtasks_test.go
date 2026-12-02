package serve

import (
	"testing"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
)

// A task made with a parent is that task's subtask: the parent's own read
// lists it with its state, and a parent from nowhere is refused.
func TestASubtaskIsListedOnItsParentsRead(t *testing.T) {
	o, path := taskOrg(t, "edit")
	by := factory.TaskDoneBy{Kind: factory.TaskByPerson, ID: "abir"}
	parent := o.task(t, "abir", path, api.TaskCreate{Title: "Launch", DoneBy: by})
	child := o.task(t, "abir", path, api.TaskCreate{Title: "Write notes", DoneBy: by, Parent: parent.ID})
	if child.Parent != parent.ID {
		t.Fatalf("child parent = %q", child.Parent)
	}
	var got factory.WorkstreamTask
	o.do(t, "abir", "GET", path+"/tasks/"+parent.ID, -1, nil, 200, &got)
	if len(got.Subtasks) != 1 || got.Subtasks[0] != (factory.TaskChild{ID: child.ID, Title: "Write notes", State: factory.TaskUpNext}) {
		t.Fatalf("subtasks = %+v", got.Subtasks)
	}
	o.do(t, "abir", "POST", path+"/tasks", -1, api.TaskCreate{Title: "Orphan", DoneBy: by, Parent: "tk_nowhere"}, 422, nil)
}

// A project keeps the date it is next reviewed, and a bad date is refused.
func TestAWorkstreamKeepsItsReviewDate(t *testing.T) {
	o, path := taskOrg(t, "edit")
	var ws api.Workstream
	o.do(t, "abir", "GET", path, -1, nil, 200, &ws)
	day := "2026-12-05"
	o.do(t, "abir", "PATCH", path, ws.Rev, api.WorkstreamPatch{ReviewOn: &day}, 200, &ws)
	if ws.ReviewOn != day {
		t.Fatalf("review_on = %q", ws.ReviewOn)
	}
	bad := "Friday"
	o.do(t, "abir", "PATCH", path, ws.Rev, api.WorkstreamPatch{ReviewOn: &bad}, 422, nil)
}
