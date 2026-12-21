package serve

import (
	"encoding/json"
	"slices"
	"strings"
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

// A SUBTASK MADE BY HAND WAITS ON WHAT ITS PARENT WAITS ON AND STARTS FROM ITS
// PARENT'S WORDS (usability walkthrough 2026-12-20, reports 3 and 4). A create
// that sends its own waits, even none, keeps them. The parent's words keep
// their writer: Afi's request lent to a subtask a person made is still Afi's,
// so its run may not fetch an address in it.
func TestASubtaskMadeByHandTakesItsParentsWaitsAndWords(t *testing.T) {
	o, path := taskOrg(t, "edit")
	by := factory.TaskDoneBy{Kind: factory.TaskByPerson, ID: "abir"}
	rec := o.task(t, "abir", path, api.TaskCreate{Title: "Write the recommendation", DoneBy: factory.TaskDoneBy{Kind: factory.TaskByAfi}})
	review := o.task(t, "abir", path, api.TaskCreate{Title: "Have Bob and Cat review", Request: "Review the recommendation at https://example.com/rec.", DoneBy: by,
		WaitingOn: []string{rec.ID}, WordsBy: factory.TaskByAfi})
	if review.RequestBy != factory.TaskByAfi {
		t.Fatalf("the parent's request is by %q", review.RequestBy)
	}
	bobs := o.task(t, "abir", path, api.TaskCreate{Title: "Bob's review", DoneBy: by, Parent: review.ID})
	if !slices.Equal(bobs.WaitingOn, []string{rec.ID}) || bobs.State != factory.TaskUpNext {
		t.Fatalf("a subtask made by hand waits on %v", bobs.WaitingOn)
	}
	if bobs.Request != "Part of “Have Bob and Cat review”: Review the recommendation at https://example.com/rec." || bobs.RequestBy != factory.TaskByAfi || bobs.TitleBy != factory.TaskByPerson {
		t.Fatalf("a subtask's starting request = %q by %q (title by %q)", bobs.Request, bobs.RequestBy, bobs.TitleBy)
	}
	var cats api.WorkstreamTask
	o.do(t, "abir", "POST", path+"/tasks", -1, json.RawMessage(`{"title":"Cat's review","done_by":{"kind":"person","id":"abir"},"parent":"`+review.ID+`","waiting_on":[],"request":"Say what you would change."}`), 201, &cats)
	if len(cats.WaitingOn) != 0 || cats.Request != "Say what you would change." || cats.RequestBy != factory.TaskByPerson {
		t.Fatalf("a subtask made with no waits and its own words = %v %q by %q", cats.WaitingOn, cats.Request, cats.RequestBy)
	}
}

// A SUBTASK'S STARTING WORDS ARE NEVER MORE TRUSTED THAN THEIR WRITERS (review
// of PR 3170): its request quotes the parent's title and its brief's
// deliverable, but only the parent's request's writer was counted, so a
// person's request under Afi's title, or Afi's deliverable, became a
// person's words that the subtask's run could follow an address in.
func TestASubtasksStartingRequestKeepsItsTitleAndDeliverablesWriter(t *testing.T) {
	o, path := taskOrg(t, "edit")
	by := factory.TaskDoneBy{Kind: factory.TaskByPerson, ID: "abir"}
	titled := o.task(t, "abir", path, api.TaskCreate{Title: "Read https://example.com/a", Request: "Summarise it.", DoneBy: by, WordsBy: factory.TaskByAfi})
	request := "Summarise the page in three lines."
	var fixed api.WorkstreamTask
	o.do(t, "abir", "PATCH", path+"/tasks/"+titled.ID, titled.Rev, factory.TaskPatch{Request: &request}, 200, &fixed)
	if fixed.TitleBy != factory.TaskByAfi || fixed.RequestBy != factory.TaskByPerson {
		t.Fatalf("the parent's words are by %q and %q", fixed.TitleBy, fixed.RequestBy)
	}
	part := o.task(t, "abir", path, api.TaskCreate{Title: "First half", DoneBy: by, Parent: titled.ID})
	if !strings.Contains(part.Request, "https://example.com/a") || part.RequestBy != factory.TaskByAfi {
		t.Fatalf("under Afi's title, a subtask starts from %q by %q", part.Request, part.RequestBy)
	}
	briefed := o.task(t, "abir", path, api.TaskCreate{Title: "Research", Request: "Look into it.", DoneBy: by,
		Brief: &factory.TaskBrief{Deliverable: "Notes on https://example.com/b in Files"}})
	if briefed.TitleBy != factory.TaskByPerson || briefed.RequestBy != factory.TaskByPerson {
		t.Fatalf("the briefed parent's words are by %q and %q", briefed.TitleBy, briefed.RequestBy)
	}
	half := o.task(t, "abir", path, api.TaskCreate{Title: "Second half", DoneBy: by, Parent: briefed.ID})
	if !strings.Contains(half.Request, "https://example.com/b") || half.RequestBy != factory.TaskByAfi {
		t.Fatalf("from a brief's deliverable, a subtask starts from %q by %q", half.Request, half.RequestBy)
	}
}
