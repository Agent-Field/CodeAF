package serve

import (
	"strings"
	"testing"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
)

// A person's My space (factory.org_myspace) is a workstream the organization's lists keep out of its projects, but it
// is where a task out of its project lives: the same revision-checked move_to the Everything page makes takes it there
// and back. Moving needs edit on both ends, and a space is the person's own, so nobody else may file a task into it.
func TestATaskMovesBetweenAProjectAndThePersonsMySpace(t *testing.T) {
	o, path := taskOrg(t, "edit")
	project := strings.TrimPrefix(path, "/v1/workstreams/")
	space := contractSpace(t, o, "santosh")
	made := o.task(t, "santosh", path, api.TaskCreate{Title: "Draft the March release notes", DoneBy: factory.TaskDoneBy{Kind: factory.TaskByAfi}})

	// Another person with edit on the project still cannot see or write this person's space: filing into it is theirs.
	theirs := o.task(t, "santosh", path, api.TaskCreate{Title: "Pick a tagline", DoneBy: factory.TaskDoneBy{Kind: factory.TaskByAfi}})
	o.do(t, "abir", "PATCH", path+"/tasks/"+theirs.ID, theirs.Rev, map[string]any{"move_to": space}, 404, nil)
	if got := o.tasks(t, "santosh", path); len(got) != 2 {
		t.Fatalf("a refused move changed the project: %+v", got)
	}

	var moved api.WorkstreamTask
	o.do(t, "santosh", "PATCH", path+"/tasks/"+made.ID, made.Rev, map[string]any{"move_to": space}, 200, &moved)
	if moved.WS != space || moved.ID != made.ID {
		t.Fatalf("moved %+v, want task %s in my space %s", moved, made.ID, space)
	}
	var listed api.WorkstreamTasks
	o.do(t, "santosh", "GET", "/v1/workstreams/"+space+"/tasks", -1, nil, 200, &listed)
	if len(listed.Tasks) != 1 || listed.Tasks[0].ID != made.ID {
		t.Fatalf("my space holds %+v", listed.Tasks)
	}

	// Back out of My space into the project, at the revision the move left it at.
	var back api.WorkstreamTask
	o.do(t, "santosh", "PATCH", "/v1/workstreams/"+space+"/tasks/"+made.ID, moved.Rev, map[string]any{"move_to": project}, 200, &back)
	if back.WS != project || back.ID != made.ID {
		t.Fatalf("back %+v, want task %s in project %s", back, made.ID, project)
	}
	if got := o.tasks(t, "santosh", path); len(got) != 2 {
		t.Fatalf("the task came back: %+v", got)
	}
}
