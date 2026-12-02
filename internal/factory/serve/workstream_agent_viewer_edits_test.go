package serve

// AFI ACTS AS THE VIEWER ON A PERSONAL WORKSTREAM (Afi actions, Tasks).
//
// On a Personal (solo) factory the person owns the workstream, so Afi may
// change a task the person does as them — the reversible content a person
// edits on the task page: its title, its request, its dependencies, its due
// date and its checklist ticks. It may not start, stop or finish work
// (state), and it may not change who does it: those are the person's own
// presses, and a start spends. The Afi task-edits permission still decides
// whether Afi may touch tasks at all (never / ask / do it), and on an
// organization nothing changes: an agent still changes only the tasks an
// agent does.

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
)

// personalTask is a solo factory with one Personal workstream and one task a
// person does, and the door Afi's own conversation answers with.
func personalTask(t *testing.T) (*peopleV2Fixture, *agentDoor, factory.WorkstreamTask) {
	t.Helper()
	f := peopleV2Setup(t, api.FactorySolo)
	var ws api.Workstream
	f.request(t, "POST", "/v1/workstreams", "operator-secret", api.WorkstreamNew{Name: "Personal", Owner: &api.WorkstreamOwner{Kind: api.OwnerPerson, ID: "owner"}}, 201, &ws)
	var made factory.WorkstreamTask
	f.request(t, "POST", "/v1/workstreams/"+ws.ID+"/tasks", "operator-secret", factory.TaskCreate{
		Title:     "Write the draft",
		Request:   "Draft the launch note.",
		Owner:     &factory.TaskOwner{Kind: factory.TaskOwnerPerson, ID: "owner"},
		DoneBy:    factory.TaskDoneBy{Kind: factory.TaskByPerson, ID: "owner"},
		Due:       "2026-12-10",
		Checklist: []string{"Outline", "Draft"},
	}, 201, &made)
	if made.DoneBy.Kind != factory.TaskByPerson {
		t.Fatalf("the scene's task is done by %+v", made.DoneBy)
	}
	door := &agentDoor{h: f.h, id: ws.ID, asker: "owner", turn: "turn-1", operator: true}
	return f, door, made
}

func personalDoorWork(t *testing.T, d *agentDoor, tool, args string) (map[string]any, error) {
	t.Helper()
	line, err := d.Work(context.Background(), tool, json.RawMessage(args))
	if err != nil {
		return nil, err
	}
	var out map[string]any
	if err := json.Unmarshal([]byte(line), &out); err != nil {
		t.Fatalf("%s answered %q", tool, line)
	}
	return out, nil
}

func TestPersonalAfiEditsAPersonTaskAsTheViewer(t *testing.T) {
	f, d, task := personalTask(t)
	first := task.Checklist[0].ID

	out, err := personalDoorWork(t, d, "ws_task_update", `{"task":"`+task.ID+`","title":"Write the launch draft","request":"Draft the launch note in plain words.","due":"2026-12-12","checklist_done":["`+first+`"]}`)
	if err != nil {
		t.Fatalf("Afi, as the person, changing the person's task: %v", err)
	}
	changed := out["task"].(map[string]any)
	if changed["title"] != "Write the launch draft" || changed["due"] != "2026-12-12" {
		t.Fatalf("the task Afi changed is %v", changed)
	}

	var read factory.WorkstreamTask
	f.request(t, "GET", "/v1/workstreams/"+d.id+"/tasks/"+task.ID, "operator-secret", nil, 200, &read)
	if read.Title != "Write the launch draft" || read.Request != "Draft the launch note in plain words." || read.Due != "2026-12-12" {
		t.Fatalf("the stored task is %+v", read)
	}
	if read.DoneBy.Kind != factory.TaskByPerson || read.DoneBy.ID != "owner" {
		t.Fatalf("Afi changed who does it: %+v", read.DoneBy)
	}
	if len(read.Checklist) != 2 || !read.Checklist[0].Done || read.Checklist[1].Done {
		t.Fatalf("the checklist is %+v", read.Checklist)
	}

	// The brief and the checklist are part of what a task asks: Afi edits them
	// as the person, and a line named by its id keeps its tick.
	second := read.Checklist[1].ID
	if _, err := personalDoorWork(t, d, "ws_task_update", `{"task":"`+task.ID+`","goal":"Get the launch note out this week","deliverable":"A note in Files","acceptance":["Covers the change","Plain words"],"checklist":[{"id":"`+first+`","text":"Outline"},{"id":"`+second+`","text":"Draft"},{"id":"","text":"Check the numbers"}]}`); err != nil {
		t.Fatalf("Afi, as the person, editing the brief and checklist: %v", err)
	}
	var updated factory.WorkstreamTask
	f.request(t, "GET", "/v1/workstreams/"+d.id+"/tasks/"+task.ID, "operator-secret", nil, 200, &updated)
	if updated.Brief == nil || updated.Brief.Goal != "Get the launch note out this week" || updated.Brief.Deliverable != "A note in Files" || len(updated.Brief.Acceptance) != 2 {
		t.Fatalf("the brief is %+v", updated.Brief)
	}
	if len(updated.Checklist) != 3 || !updated.Checklist[0].Done || updated.Checklist[1].Done || updated.Checklist[2].Done {
		t.Fatalf("the checklist after the edit is %+v", updated.Checklist)
	}
}

func TestPersonalAfiCannotStartOrFinishPaidWork(t *testing.T) {
	f, d, task := personalTask(t)
	for _, args := range []string{
		`{"task":"` + task.ID + `","state":"running"}`,
		`{"task":"` + task.ID + `","state":"done","handoff":"did it"}`,
	} {
		if _, err := d.Work(context.Background(), "ws_task_update", json.RawMessage(args)); err == nil || !strings.Contains(err.Error(), "whether it runs") {
			t.Fatalf("%s: %v; want a refusal that Afi changes what a task asks, not whether it runs", args, err)
		}
	}
	// The task is left exactly as it was: not started, not finished, not running.
	var read factory.WorkstreamTask
	f.request(t, "GET", "/v1/workstreams/"+d.id+"/tasks/"+task.ID, "operator-secret", nil, 200, &read)
	if read.State != task.State || read.Rev != task.Rev {
		t.Fatalf("a refused start changed the task: %+v, want %+v", read, task)
	}
}

func TestPersonalAfiTaskEditsObeyTheViewerPermission(t *testing.T) {
	f, d, task := personalTask(t)
	set := func(mode string) {
		t.Helper()
		var p api.AfiPermission
		rev, err := f.st.AfiSetting(d.id, "owner", afiTaskEdits, &p)
		if err != nil {
			t.Fatal(err)
		}
		p.Mode = mode
		if err := f.st.SetAfiSetting(d.id, "owner", afiTaskEdits, rev, &p, "audit-"+mode); err != nil {
			t.Fatal(err)
		}
	}
	set("never")
	if _, err := d.Work(context.Background(), "ws_task_update", json.RawMessage(`{"task":"`+task.ID+`","title":"mine now"}`)); err == nil || !strings.Contains(err.Error(), "Never") {
		t.Fatalf("never: %v", err)
	}
	set("ask")
	if _, err := d.Work(context.Background(), "ws_task_update", json.RawMessage(`{"task":"`+task.ID+`","title":"mine now"}`)); err == nil || !strings.Contains(err.Error(), "Ask") {
		t.Fatalf("ask: %v", err)
	}
}

// A CHECKLIST LINE SENT WITH ITS ID KEEPS ITS TICK, and who ticked it: the
// tool replaces the checklist whole, and only a line with no id is new.
func TestAfiReplacingAChecklistKeepsEachNamedLinesTick(t *testing.T) {
	f, d, task := personalTask(t)
	first, second := task.Checklist[0].ID, task.Checklist[1].ID
	// The person ticks the first line on the task page, saying it was them.
	ticked := []factory.TaskCheckItem{
		{ID: first, Text: "Outline", Done: true, Who: &factory.TaskDoneBy{Kind: factory.TaskByPerson, ID: "owner"}},
		{ID: second, Text: "Draft"},
	}
	data, _ := json.Marshal(map[string]any{"checklist": ticked})
	r := httptest.NewRequest("PATCH", "/v1/workstreams/"+d.id+"/tasks/"+task.ID, strings.NewReader(string(data)))
	r.RemoteAddr = "192.0.2.1:1234"
	r.Header.Set("Authorization", "Bearer operator-secret")
	r.Header.Set("If-Match", strconv.Itoa(task.Rev))
	w := httptest.NewRecorder()
	f.h.ServeHTTP(w, r)
	if w.Code != 200 {
		t.Fatalf("the person ticking a line: %d %s", w.Code, w.Body)
	}

	if _, err := personalDoorWork(t, d, "ws_task_update", `{"task":"`+task.ID+`","checklist":[{"id":"`+first+`","text":"Write the outline"},{"id":"`+second+`","text":"Draft"},{"text":"Check the numbers"}]}`); err != nil {
		t.Fatalf("Afi rewording the checklist: %v", err)
	}
	var read factory.WorkstreamTask
	f.request(t, "GET", "/v1/workstreams/"+d.id+"/tasks/"+task.ID, "operator-secret", nil, 200, &read)
	got := read.Checklist
	if len(got) != 3 || got[0].ID != first || got[0].Text != "Write the outline" || !got[0].Done ||
		got[0].Who == nil || got[0].Who.Kind != factory.TaskByPerson || got[0].Who.ID != "owner" ||
		got[1].Done || got[2].Done || got[2].ID == "" {
		t.Fatalf("the checklist after Afi's rewording is %+v (first line's who %+v)", got, got[0].Who)
	}
}

// ws_task_update now names who does a task and its place in its group (dogfood t-8iws), which the desk's Personal door
// answers. This server door does not change either from a conversation yet, and says so in plain words rather than
// refusing an argument it does not know.
func TestServerDoorRefusesADoerOrPlaceChangeInPlainWords(t *testing.T) {
	_, d, task := personalTask(t)
	for _, args := range []string{`{"task":"` + task.ID + `","done_by":"afi"}`, `{"task":"` + task.ID + `","after":""}`} {
		_, err := personalDoorWork(t, d, "ws_task_update", args)
		if err == nil || strings.Contains(err.Error(), "unknown field") || !strings.Contains(err.Error(), "in Tasks") {
			t.Fatalf("%s: %v", args, err)
		}
	}
}
