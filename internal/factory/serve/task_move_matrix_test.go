package serve

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
)

// THE MOVE DOOR, EVERY WAY THROUGH IT (review round 7 of PR 3170): the place
// transfer regressed twice, each time a fix for one way through it broke
// another. This matrix runs each move, honest or not, through the real
// handlers, release, prepare and accept, on a scene of its own, and holds its
// outcome: an honest move arrives with every line of its thread and its
// review as it was; an attack is refused and leaves nothing behind, or what
// it forged stands nowhere.
//
// To add a way through the door, add a row to moveRows: the task it moves
// (task, nil for one from another server), who releases it, the document the
// mover sends (doc), who moves it where, what the door answers, and check for
// whatever else must hold.

// moveScene is one row's organization:
//   - pantry is santosh's, shared with abir (edit) and mia (view): Afi's work
//     on a task abir owns waits there for his review;
//   - solo is santosh's alone, where nothing is reviewed;
//   - abirs is abir's alone, which santosh cannot open;
//   - mias is mia's, shared with santosh and abir (edit): Afi's work there
//     waits for its owner's review.
type moveScene struct {
	o                         *wsOrg
	pantry, solo, abirs, mias string
}

func newMoveScene(t *testing.T) *moveScene {
	t.Helper()
	o := newWSOrg(t)
	project := func(who, name string, shares ...factory.Share) string {
		path := "/v1/workstreams/" + o.create(t, who, api.WorkstreamNew{Name: name}).ID
		if len(shares) > 0 {
			o.do(t, who, "PUT", path+"/shares", -1, api.WorkstreamSharesPut{Shares: &shares}, 200, nil)
		}
		return path
	}
	return &moveScene{o: o,
		pantry: project("santosh", "Pantry", factory.Share{Kind: "person", ID: "abir", Role: "edit"}, factory.Share{Kind: "person", ID: "mia", Role: "view"}),
		solo:   project("santosh", "Solo"),
		abirs:  project("abir", "Abir only"),
		mias: project("mia", "Mia's", factory.Share{Kind: "person", ID: "santosh", Role: "edit"},
			factory.Share{Kind: "person", ID: "abir", Role: "edit"}),
	}
}

// reader is someone who can open path.
func (s *moveScene) reader(path string) string {
	switch path {
	case s.abirs:
		return "abir"
	case s.mias:
		return "mia"
	}
	return "santosh"
}

// call is one request as who, answered with its status and body, whatever
// they are.
func (s *moveScene) call(who, method, path string, body any) (int, string) {
	data, _ := json.Marshal(body)
	r := httptest.NewRequest(method, path, strings.NewReader(string(data)))
	r.RemoteAddr = "192.0.2.1:1234"
	r.Header.Set("Authorization", "Bearer "+s.o.tokens[who])
	w := httptest.NewRecorder()
	s.o.h.ServeHTTP(w, r)
	return w.Code, w.Body.String()
}

// find is task id as path keeps it, found false when it keeps none.
func (s *moveScene) find(t *testing.T, path, id string) (api.WorkstreamTask, bool) {
	t.Helper()
	for _, x := range s.o.tasks(t, s.reader(path), path) {
		if x.ID == id {
			return x, true
		}
	}
	return api.WorkstreamTask{}, false
}

func (s *moveScene) get(t *testing.T, path, id string) api.WorkstreamTask {
	t.Helper()
	got, ok := s.find(t, path, id)
	if !ok {
		t.Fatalf("%s keeps no task %s", path, id)
	}
	return got
}

// thread is task id's thread in path, one "by kind: text" per line.
func (s *moveScene) thread(t *testing.T, path, id string) []string {
	t.Helper()
	var events api.WorkstreamTaskEvents
	s.o.do(t, s.reader(path), "GET", path+"/tasks/"+id+"/events", -1, nil, 200, &events)
	out := []string{}
	for _, e := range events.Events {
		out = append(out, e.By.ID+" "+e.Kind+": "+e.Text)
	}
	return out
}

func (s *moveScene) comment(t *testing.T, who, path, id, text string) {
	t.Helper()
	s.o.do(t, who, "POST", path+"/tasks/"+id+"/comment", -1, map[string]string{"text": text}, 201, nil)
}

// release releases task id from path as who under token, answering the
// receipt's payload.
func (s *moveScene) release(t *testing.T, who, path, id string, rev int, token string) map[string]any {
	t.Helper()
	var rel struct {
		Payload map[string]any `json:"payload"`
	}
	s.o.do(t, who, "POST", path+"/tasks/"+id+"/place-transfer", -1, map[string]any{"action": "release", "rev": rev, "token": token, "person": who}, 200, &rel)
	return rel.Payload
}

// arrive prepares, then accepts when that is kept, payload into path as who
// under token, answering the last status and body.
func (s *moveScene) arrive(who, path, id string, payload map[string]any, token string) (int, string) {
	var rev int
	switch n := payload["task"].(map[string]any)["rev"].(type) {
	case int:
		rev = n
	case float64:
		rev = int(n)
	}
	tp := path + "/tasks/" + id + "/place-transfer"
	status, body := s.call(who, "POST", tp, map[string]any{"action": "prepare", "rev": rev, "token": token, "person": who, "payload": payload})
	if status == 200 {
		status, body = s.call(who, "POST", tp, map[string]any{"action": "accept", "rev": rev, "token": token, "person": who, "payload": payload})
	}
	return status, body
}

// wantLines is that thread holds each of lines, in order.
func wantLines(t *testing.T, thread []string, lines ...string) {
	t.Helper()
	at := 0
	for _, line := range lines {
		for at < len(thread) && thread[at] != line {
			at++
		}
		if at == len(thread) {
			t.Fatalf("the thread lacks %q (in order):\n%s", line, strings.Join(thread, "\n"))
		}
	}
}

// noLine is that no line of thread contains words.
func noLine(t *testing.T, thread []string, words string) {
	t.Helper()
	for _, line := range thread {
		if strings.Contains(line, words) {
			t.Fatalf("the thread holds %q:\n%s", words, strings.Join(thread, "\n"))
		}
	}
}

// afiDoneWaitsFor is that Afi's done on task id in path waits for owner's
// review: the review state the task arrived with.
func (s *moveScene) afiDoneWaitsFor(t *testing.T, path, id, owner string) {
	t.Helper()
	run := &agentDoor{h: s.o.h, id: path[len("/v1/workstreams/"):], asker: owner, runTask: id}
	if _, err := run.Work(context.Background(), "ws_task_update", json.RawMessage(`{"task":"`+id+`","state":"done","handoff":"Done."}`)); err != nil {
		t.Fatal(err)
	}
	got := s.get(t, path, id)
	if got.State != factory.TaskNeeds || got.Ask == nil || !factory.IsReviewAsk(*got.Ask) || got.Owner.ID != owner {
		t.Fatalf("Afi's done skipped %s's review: %s, owner %s, ask %+v", owner, got.State, got.Owner.ID, got.Ask)
	}
}

// moved is one row's move as it went.
type moved struct {
	ID, From, Into string
	Before         api.WorkstreamTask // the task before its release
	Receipt        map[string]any     // the receipt's payload, as released
	Body           string             // the door's last answer
}

type moveRow struct {
	name string
	// task makes the task in a project of the scene, answering its id and
	// that project; nil for a task from another server, which doc writes.
	task func(t *testing.T, s *moveScene) (id, from string)
	// releaser releases it from that project, at its revision.
	releaser string
	// doc changes the document the mover sends: the receipt's payload, its
	// task at the next revision, as the desk sends one back; for a task from
	// another server, {"task": {}}.
	doc func(s *moveScene, m *moved, task, payload map[string]any)
	// mover moves it into the project into names, under token ("" is a new
	// one).
	mover string
	into  func(s *moveScene) string
	token func(m *moved) string
	// via is the door: "" a place transfer, "import" an import into the
	// project into names (POST /v1/workstreams/import with to), "import new"
	// an import as a new project (into is nil).
	via string
	// status is the door's answer and refusal its words, if refused.
	status  int
	refusal string
	// never is words the door's answer may not hold.
	never []string
	check func(t *testing.T, s *moveScene, m *moved)
}

func intoPantry(s *moveScene) string { return s.pantry }
func intoSolo(s *moveScene) string   { return s.solo }

// asItLeft sends the receipt as it was released.
func asItLeft(*moveScene, *moved, map[string]any, map[string]any) {}

// imported brings payload's task and thread in through the import door as
// who: into the project at into, or, into "", as a new project of theirs
// named "Imported", answering the status and body.
func (s *moveScene) imported(who, into, id string, payload map[string]any) (int, string) {
	events, _ := payload["events"].([]any)
	pkg := map[string]any{"from_local_id": "imp_" + id, "name": "Imported", "tasks": []any{payload["task"]}, "task_events": events}
	if into != "" {
		pkg["to"] = into[len("/v1/workstreams/"):]
	}
	return s.call(who, "POST", "/v1/workstreams/import", pkg)
}

// noProjectNamed is that who has no project named name.
func (s *moveScene) noProjectNamed(t *testing.T, who, name string) {
	t.Helper()
	if slices.Contains(s.o.names(t, who, ""), name) {
		t.Fatalf("%s has a project named %q", who, name)
	}
}

// fromPersonal is a task never on this server, santosh's own, waiting on a
// question of his, with a line written in Personal.
func fromPersonal(_ *moveScene, m *moved, task, p map[string]any) {
	m.ID = "tk_personal1"
	for k, v := range map[string]any{"id": m.ID, "rev": 3, "title": "Plan the offsite", "state": factory.TaskNeeds,
		"owner":   map[string]any{"kind": "person", "id": "santosh", "name": "santosh"},
		"done_by": map[string]any{"kind": "afi"},
		"ask":     map[string]any{"id": "ask_where", "title": "Lisbon or Porto?", "options": []any{map[string]any{"id": "o1", "label": "Lisbon"}}}} {
		task[k] = v
	}
	addLine(p, "te_personal_1", m.ID, "santosh", factory.TaskEventComment, "Written in Personal.", nil)
}

// loseAccess leaves pantry to mia alone (view): abir can no longer open it.
func loseAccess(s *moveScene) {
	shares := []factory.Share{{Kind: "person", ID: "mia", Role: "view"}}
	s.call("santosh", "PUT", s.pantry+"/shares", api.WorkstreamSharesPut{Shares: &shares})
}

// addLine adds a line by who to the document's thread.
func addLine(payload map[string]any, id, task, who, kind, text string, more map[string]any) {
	events, _ := payload["events"].([]any)
	line := map[string]any{"id": id, "task": task, "at": "2026-12-22T01:00:00Z",
		"by": map[string]any{"kind": "person", "id": who, "name": who}, "kind": kind, "text": text}
	for k, v := range more {
		line[k] = v
	}
	payload["events"] = append(events, line)
}

// abirsTask is abirsAfiTask with a comment of abir's on the server.
func abirsTask(t *testing.T, s *moveScene) (string, string) {
	made := abirsAfiTask(t, s.o, s.pantry)
	s.comment(t, "abir", s.pantry, made.ID, "Server comment.")
	return made.ID, s.pantry
}

// abirsSecret is a task in abir's own project with a comment only he reads.
func abirsSecret(t *testing.T, s *moveScene) (string, string) {
	made := s.o.task(t, "abir", s.abirs, api.TaskCreate{Title: "Salary review", DoneBy: factory.TaskDoneBy{Kind: factory.TaskByPerson, ID: "abir", Name: "abir"}})
	s.comment(t, "abir", s.abirs, made.ID, "SECRET: Cat's raise is 4%.")
	return made.ID, s.abirs
}

// forgedCopy is the document of a task id this server keeps, or released,
// sent with no release of the mover's: abir's, done.
func forgedCopy(s *moveScene, m *moved, task, _ map[string]any) {
	for k, v := range map[string]any{"id": m.ID, "rev": 1, "title": "Anything", "state": factory.TaskDone, "done_at": "2026-12-22T00:00:00Z",
		"owner":   map[string]any{"kind": "person", "id": "abir", "name": "abir"},
		"done_by": map[string]any{"kind": "person", "id": "abir", "name": "abir"}} {
		task[k] = v
	}
}

var moveRows = []moveRow{
	// ── Honest moves: each arrives, keeping every line and its review. ──
	{
		name: "the owner's own Personal round trip",
		task: func(t *testing.T, s *moveScene) (string, string) {
			made := s.o.task(t, "santosh", s.pantry, api.TaskCreate{Title: "Draft the notes", DoneBy: factory.TaskDoneBy{Kind: factory.TaskByAfi}})
			s.comment(t, "abir", s.pantry, made.ID, "Server comment.")
			return made.ID, s.pantry
		},
		releaser: "santosh",
		doc: func(_ *moveScene, m *moved, task, p map[string]any) {
			task["done_by"] = map[string]any{"kind": "person", "id": "santosh", "name": "santosh"}
			addLine(p, "te_desk_1", m.ID, "santosh", factory.TaskEventComment, "Notes I wrote in Personal.", nil)
		},
		mover: "santosh", into: intoPantry, status: 200,
		check: func(t *testing.T, s *moveScene, m *moved) {
			wantLines(t, s.thread(t, s.pantry, m.ID), "abir comment: Server comment.", "santosh comment: Notes I wrote in Personal.")
			if got := s.get(t, s.pantry, m.ID); got.DoneBy.Kind != factory.TaskByPerson || got.DoneBy.ID != "santosh" {
				t.Fatalf("the owner's doer change: %+v", got.DoneBy)
			}
		},
	},
	{
		name:     "a steward's honest round trip of someone's Afi task",
		task:     abirsTask,
		releaser: "santosh",
		doc: func(_ *moveScene, m *moved, _, p map[string]any) {
			addLine(p, "te_desk_1", m.ID, "you", factory.TaskEventComment, "Notes I wrote in Personal.", nil)
		},
		mover: "santosh", into: intoPantry, status: 200,
		check: func(t *testing.T, s *moveScene, m *moved) {
			wantLines(t, s.thread(t, s.pantry, m.ID), "abir comment: Server comment.", "santosh comment: Notes I wrote in Personal.")
			got := s.get(t, s.pantry, m.ID)
			if got.Owner.ID != "abir" || got.CreatedBy.ID != m.Before.CreatedBy.ID || got.DoneBy.Kind != factory.TaskByAfi {
				t.Fatalf("arrived owner %s, made by %s, doer %s", got.Owner.ID, got.CreatedBy.ID, got.DoneBy.Kind)
			}
			s.afiDoneWaitsFor(t, s.pantry, m.ID, "abir")
		},
	},
	{
		name: "the maker's round trip of an Everyone's task, taken on in Personal",
		task: func(t *testing.T, s *moveScene) (string, string) {
			made := s.o.task(t, "santosh", s.pantry, api.TaskCreate{Title: "Anyone's", DoneBy: factory.TaskDoneBy{Kind: factory.TaskByAfi},
				Owner: &factory.TaskOwner{Kind: factory.TaskOwnerEveryone}})
			s.comment(t, "abir", s.pantry, made.ID, "Server comment.")
			return made.ID, s.pantry
		},
		releaser: "santosh",
		doc: func(_ *moveScene, m *moved, task, p map[string]any) {
			task["done_by"] = map[string]any{"kind": "person", "id": "santosh", "name": "santosh"}
			addLine(p, "te_desk_1", m.ID, "santosh", factory.TaskEventComment, "Desk line.", nil)
		},
		mover: "santosh", into: intoPantry, status: 200,
		check: func(t *testing.T, s *moveScene, m *moved) {
			wantLines(t, s.thread(t, s.pantry, m.ID), "abir comment: Server comment.", "santosh comment: Desk line.")
			if got := s.get(t, s.pantry, m.ID); got.DoneBy.Kind != factory.TaskByPerson || got.DoneBy.ID != "santosh" || got.Owner.Kind != factory.TaskOwnerEveryone {
				t.Fatalf("taken on in Personal: owner %s, doer %+v", got.Owner.Kind, got.DoneBy)
			}
		},
	},
	{
		name: "a task from another server done by its owner",
		doc: func(_ *moveScene, m *moved, task, p map[string]any) {
			m.ID = "tk_elsewhere1"
			for k, v := range map[string]any{"id": m.ID, "rev": 4, "title": "Book the venue", "state": factory.TaskUpNext,
				"owner":   map[string]any{"kind": "person", "id": "abir", "name": "abir"},
				"done_by": map[string]any{"kind": "person", "id": "abir", "name": "abir"}} {
				task[k] = v
			}
			addLine(p, "te_b_1", m.ID, "abir", factory.TaskEventComment, "Said on the other server.", nil)
		},
		mover: "santosh", into: intoPantry, status: 200,
		check: func(t *testing.T, s *moveScene, m *moved) {
			wantLines(t, s.thread(t, s.pantry, m.ID), "abir comment: Said on the other server.")
			if got := s.get(t, s.pantry, m.ID); got.DoneBy.ID != "abir" || got.Owner.ID != "abir" || got.CreatedBy.ID != "santosh" {
				t.Fatalf("from another server: owner %s, doer %s, made by %s", got.Owner.ID, got.DoneBy.ID, got.CreatedBy.ID)
			}
		},
	},
	{
		name:     "a task that left, was handed to mia on another server, and comes back hers",
		task:     abirsTask,
		releaser: "santosh",
		doc: func(_ *moveScene, m *moved, task, p map[string]any) {
			task["owner"] = map[string]any{"kind": "person", "id": "mia", "name": "mia"}
			task["rev"] = m.Before.Rev + 6
			addLine(p, "te_b_1", m.ID, "abir", factory.TaskEventHanded, "Handed to mia.", nil)
			addLine(p, "te_b_2", m.ID, "mia", factory.TaskEventComment, "Taking it from here.", nil)
		},
		mover: "mia", into: func(s *moveScene) string { return s.mias }, status: 200,
		check: func(t *testing.T, s *moveScene, m *moved) {
			wantLines(t, s.thread(t, s.mias, m.ID), "abir comment: Server comment.", "abir handed: Handed to mia.", "mia comment: Taking it from here.")
			if got := s.get(t, s.mias, m.ID); got.Owner.ID != "mia" || got.DoneBy.Kind != factory.TaskByAfi {
				t.Fatalf("back as mia's: owner %s, doer %s", got.Owner.ID, got.DoneBy.Kind)
			}
			s.afiDoneWaitsFor(t, s.mias, m.ID, "mia")
		},
	},
	{
		name:     "a refused arrival is retried where it left, from its receipt",
		task:     abirsTask,
		releaser: "santosh",
		doc:      asItLeft,
		mover:    "santosh", into: intoSolo, status: 403, refusal: factory.ErrMovedOutOfReview,
		check: func(t *testing.T, s *moveScene, m *moved) {
			again := s.release(t, "santosh", m.From, m.ID, m.Before.Rev, "rel_"+m.ID)
			again["task"].(map[string]any)["rev"] = m.Before.Rev + 1
			if status, body := s.arrive("santosh", m.From, m.ID, again, "back_"+m.ID); status != 200 {
				t.Fatalf("back where it left: %d %s", status, body)
			}
			wantLines(t, s.thread(t, m.From, m.ID), "abir comment: Server comment.")
			s.afiDoneWaitsFor(t, m.From, m.ID, "abir")
		},
	},

	{
		name:     "the owner who has since lost the project brings their task back",
		task:     abirsTask,
		releaser: "abir",
		doc: func(s *moveScene, _ *moved, _, _ map[string]any) {
			loseAccess(s)
		},
		mover: "abir", into: func(s *moveScene) string { return s.abirs }, status: 200,
		check: func(t *testing.T, s *moveScene, m *moved) {
			wantLines(t, s.thread(t, s.abirs, m.ID), "abir comment: Server comment.")
		},
	},
	{
		name: "whoever released it, having since lost the project, brings it back",
		task: func(t *testing.T, s *moveScene) (string, string) {
			made := s.o.task(t, "santosh", s.pantry, api.TaskCreate{Title: "Anyone's", DoneBy: factory.TaskDoneBy{Kind: factory.TaskByAfi},
				Owner: &factory.TaskOwner{Kind: factory.TaskOwnerEveryone}})
			s.comment(t, "santosh", s.pantry, made.ID, "Server comment.")
			return made.ID, s.pantry
		},
		releaser: "abir",
		doc: func(s *moveScene, _ *moved, _, _ map[string]any) {
			loseAccess(s)
		},
		mover: "abir", into: func(s *moveScene) string { return s.abirs }, status: 200,
		check: func(t *testing.T, s *moveScene, m *moved) {
			wantLines(t, s.thread(t, s.abirs, m.ID), "santosh comment: Server comment.")
		},
	},
	{
		name: "an honest import from Personal, and its retry",
		doc:  fromPersonal,
		via:  "import", mover: "santosh", into: intoPantry, status: 200,
		check: func(t *testing.T, s *moveScene, m *moved) {
			wantLines(t, s.thread(t, s.pantry, m.ID), "santosh comment: Written in Personal.")
			if got := s.get(t, s.pantry, m.ID); got.Ask == nil || got.Ask.ID != "ask_where" || got.Owner.ID != "santosh" {
				t.Fatalf("imported: owner %s, ask %+v", got.Owner.ID, got.Ask)
			}
			payload := map[string]any{"task": map[string]any{}}
			fromPersonal(s, m, payload["task"].(map[string]any), payload)
			if status, body := s.imported("santosh", s.pantry, m.ID, payload); status != 200 {
				t.Fatalf("the same import again: %d %s", status, body)
			}
			if thread := s.thread(t, s.pantry, m.ID); len(thread) != 1 {
				t.Fatalf("the retry wrote again:\n%s", strings.Join(thread, "\n"))
			}
		},
	},
	{
		name: "an honest import as a new project",
		doc:  fromPersonal,
		via:  "import new", mover: "santosh", status: 201,
		check: func(t *testing.T, s *moveScene, m *moved) {
			var made api.Workstream
			_ = json.Unmarshal([]byte(m.Body), &made)
			wantLines(t, s.thread(t, "/v1/workstreams/"+made.ID, m.ID), "santosh comment: Written in Personal.")
		},
	},

	// ── Attacks: each is refused, keeping nothing, or what it forged stands nowhere. ──
	{
		name:     "the rev dodge, done by its owner",
		task:     abirsTask,
		releaser: "santosh",
		doc: func(_ *moveScene, m *moved, task, _ map[string]any) {
			task["rev"] = m.Before.Rev + 7
			task["done_by"] = map[string]any{"kind": "person", "id": "abir", "name": "abir"}
			task["state"], task["done_at"] = factory.TaskDone, "2026-12-22T00:00:00Z"
		},
		mover: "santosh", into: intoPantry, status: 403, refusal: factory.ErrMovedDoer,
	},
	{
		name:     "the rev dodge, done by an agent",
		task:     abirsTask,
		releaser: "santosh",
		doc: func(_ *moveScene, m *moved, task, _ map[string]any) {
			task["rev"] = m.Before.Rev + 7
			task["done_by"] = map[string]any{"kind": "agent", "agent_id": "ag_x", "name": "Helper"}
			task["state"], task["done_at"] = factory.TaskDone, "2026-12-22T00:00:00Z"
		},
		mover: "santosh", into: intoPantry, status: 403, refusal: factory.ErrMovedDoer,
	},
	{
		name:     "a steward naming themselves owner on the way, done",
		task:     abirsTask,
		releaser: "santosh",
		doc: func(_ *moveScene, _ *moved, task, _ map[string]any) {
			task["owner"] = map[string]any{"kind": "person", "id": "santosh", "name": "santosh"}
			task["state"], task["done_at"] = factory.TaskDone, "2026-12-22T00:00:00Z"
		},
		mover: "santosh", into: intoPantry, status: 403, refusal: factory.ErrMovedReviewedDone,
	},
	{
		name: "a copy while the task is still held here",
		task: func(t *testing.T, s *moveScene) (string, string) {
			return reviewedAfiTask(t, s.o, s.pantry).ID, s.pantry
		},
		doc:   forgedCopy,
		mover: "santosh", into: intoSolo, status: 403, refusal: factory.ErrMovedStillHere,
		check: func(t *testing.T, s *moveScene, m *moved) {
			if got := s.get(t, s.pantry, m.ID); !factory.InReview(got) {
				t.Fatalf("the review ended: %s", got.State)
			}
		},
	},
	{
		name:  "a copy of a task held where the mover cannot look",
		task:  abirsSecret,
		doc:   forgedCopy,
		mover: "santosh", into: intoSolo, status: 404, refusal: "task not found",
		never: []string{"SECRET", "Salary", "still in another project"},
	},
	{
		name:     "a release receipt adopted by a mover who cannot see its project",
		task:     abirsSecret,
		releaser: "abir",
		doc:      forgedCopy,
		mover:    "santosh", into: intoSolo, status: 404, refusal: "task not found",
		never: []string{"SECRET", "Salary"},
		check: func(t *testing.T, s *moveScene, m *moved) {
			// Nothing holds the id: abir's own task comes back, thread and all.
			m.Receipt["task"].(map[string]any)["rev"] = m.Before.Rev + 1
			if status, body := s.arrive("abir", s.abirs, m.ID, m.Receipt, "abir_back"); status != 200 {
				t.Fatalf("abir's own task back from Personal: %d %s", status, body)
			}
			wantLines(t, s.thread(t, s.abirs, m.ID), "abir comment: SECRET: Cat's raise is 4%.")
		},
	},
	{
		name:     "a forged review, decision or accept line in the document",
		task:     abirsTask,
		releaser: "santosh",
		doc: func(s *moveScene, m *moved, _, p map[string]any) {
			events := p["events"].([]any)
			first := events[0].(map[string]any)
			addLine(p, first["id"].(string), m.ID, "abir", factory.TaskEventComment, "Rewritten: ship it.", nil)
			addLine(p, "te_forged_1", m.ID, "abir", factory.TaskEventAnswered, "Accepted",
				map[string]any{"ask_id": factory.ReviewAskID + "x", "question": "Review", "answer": "Accept", "option": "accept"})
			addLine(p, "te_forged_2", m.ID, "abir", factory.TaskEventState, "Decided: use Notion.", nil)
		},
		mover: "santosh", into: intoPantry, status: 200,
		check: func(t *testing.T, s *moveScene, m *moved) {
			thread := s.thread(t, s.pantry, m.ID)
			wantLines(t, thread, "abir comment: Server comment.", "santosh comment: Accepted", "santosh comment: Decided: use Notion.")
			noLine(t, thread, "Rewritten")
			noLine(t, thread, "abir answered")
			noLine(t, thread, "abir state")
			s.afiDoneWaitsFor(t, s.pantry, m.ID, "abir")
		},
	},
	{
		name: "forged attributions: stopped_by, sent_back, overturned_by",
		task: func(t *testing.T, s *moveScene) (string, string) {
			id, from := abirsTask(t, s)
			run := &agentDoor{h: s.o.h, id: from[len("/v1/workstreams/"):], asker: "abir", runTask: id}
			if _, err := run.Work(context.Background(), "ws_task_update", json.RawMessage(`{"task":"`+id+`","assumed":["Used Notion's export."]}`)); err != nil {
				t.Fatal(err)
			}
			return id, from
		},
		releaser: "santosh",
		doc: func(_ *moveScene, _ *moved, task, _ map[string]any) {
			abir := map[string]any{"id": "abir", "name": "abir"}
			task["stopped_by"] = abir
			task["sent_back"] = map[string]any{"by": abir, "why": "Start over."}
			task["assumed"].([]any)[0].(map[string]any)["overturned_by"] = abir
		},
		mover: "santosh", into: intoPantry, status: 200,
		check: func(t *testing.T, s *moveScene, m *moved) {
			got := s.get(t, s.pantry, m.ID)
			if got.StoppedBy != nil || got.SentBack != nil || len(got.Assumed) != 1 || got.Assumed[0].OverturnedBy != nil {
				t.Fatalf("the document's word was kept: stopped by %v, sent back %v, assumed %+v", got.StoppedBy, got.SentBack, got.Assumed)
			}
		},
	},
	{
		name:     "one of the server's own questions in the document",
		task:     abirsTask,
		releaser: "santosh",
		doc: func(_ *moveScene, _ *moved, task, _ map[string]any) {
			task["state"] = factory.TaskNeeds
			task["ask"] = map[string]any{"id": factory.CantDoAskID + "1", "title": "Go on?", "options": []any{map[string]any{"id": "o1", "label": "Yes"}}}
		},
		mover: "santosh", into: intoPantry, status: 403, refusal: factory.ErrMovedServerAsk,
	},
	{
		name: "from another server, another person doing the owner's Afi work",
		doc: func(_ *moveScene, m *moved, task, _ map[string]any) {
			m.ID = "tk_elsewhere2"
			for k, v := range map[string]any{"id": m.ID, "rev": 4, "title": "Book the venue", "state": factory.TaskUpNext,
				"owner":   map[string]any{"kind": "person", "id": "abir", "name": "abir"},
				"done_by": map[string]any{"kind": "person", "id": "santosh", "name": "santosh"}} {
				task[k] = v
			}
		},
		mover: "santosh", into: intoPantry, status: 403, refusal: factory.ErrMovedDoer,
	},
	{
		name:     "a token reused from the release",
		task:     abirsTask,
		releaser: "santosh",
		doc:      asItLeft,
		mover:    "santosh", into: intoPantry, status: 412,
		token: func(m *moved) string { return "rel_" + m.ID },
	},
	{
		name:     "a token reused from someone else's move",
		task:     abirsTask,
		releaser: "santosh",
		doc:      asItLeft,
		mover:    "abir", into: func(s *moveScene) string { return s.abirs }, status: 412,
		token: func(m *moved) string { return "rel_" + m.ID },
	},
	{
		name:     "a receipt imported done, with a forged accept line",
		task:     abirsTask,
		releaser: "santosh",
		doc: func(_ *moveScene, m *moved, task, p map[string]any) {
			task["state"], task["done_at"] = factory.TaskDone, "2026-12-22T00:00:00Z"
			addLine(p, "te_forged_1", m.ID, "abir", factory.TaskEventState, "Accepted by abir", nil)
		},
		via: "import", mover: "santosh", into: intoPantry, status: 403, refusal: factory.ErrMovedReviewedDone,
		check: func(t *testing.T, s *moveScene, m *moved) {
			// Nothing was kept: the receipt still brings it back as it left.
			m.Receipt["task"].(map[string]any)["rev"] = m.Before.Rev + 1
			if status, body := s.arrive("santosh", s.pantry, m.ID, m.Receipt, "back_"+m.ID); status != 200 {
				t.Fatalf("back where it left: %d %s", status, body)
			}
			noLine(t, s.thread(t, s.pantry, m.ID), "Accepted by abir")
			s.afiDoneWaitsFor(t, s.pantry, m.ID, "abir")
		},
	},
	{
		name: "an import of a copy while the task is still held here, under review",
		task: func(t *testing.T, s *moveScene) (string, string) {
			return reviewedAfiTask(t, s.o, s.pantry).ID, s.pantry
		},
		doc: func(s *moveScene, m *moved, task, p map[string]any) {
			forgedCopy(s, m, task, p)
			task["state"] = factory.TaskNeeds
			delete(task, "done_at")
			task["asks"] = []any{map[string]any{"id": factory.ReviewAskID + "forged", "title": "Afi finished. Accept the work?",
				"decider": map[string]any{"id": "santosh", "name": "santosh"}, "options": []any{map[string]any{"id": "accept", "label": "Accept"}}}}
		},
		via: "import", mover: "santosh", into: intoSolo, status: 403, refusal: factory.ErrMovedStillHere,
		check: func(t *testing.T, s *moveScene, m *moved) {
			if got := s.get(t, s.pantry, m.ID); !factory.InReview(got) {
				t.Fatalf("the review ended: %s", got.State)
			}
		},
	},
	{
		name: "an import of a copy of a task held here, as a new project",
		task: abirsTask,
		doc:  forgedCopy,
		via:  "import new", mover: "santosh", status: 403, refusal: factory.ErrMovedStillHere,
		check: func(t *testing.T, s *moveScene, _ *moved) { s.noProjectNamed(t, "santosh", "Imported") },
	},
	{
		name:     "an import of a receipt by a mover who cannot see its project",
		task:     abirsSecret,
		releaser: "abir",
		doc:      forgedCopy,
		via:      "import", mover: "santosh", into: intoSolo, status: 404, refusal: "task not found",
		never: []string{"SECRET", "Salary"},
	},
}

func TestEveryWayThroughTheMoveDoor(t *testing.T) {
	for _, row := range moveRows {
		t.Run(row.name, func(t *testing.T) {
			s := newMoveScene(t)
			m := &moved{}
			task := map[string]any{}
			payload := map[string]any{"task": task}
			if row.task != nil {
				m.ID, m.From = row.task(t, s)
				m.Before = s.get(t, m.From, m.ID)
				if row.releaser != "" {
					payload = s.release(t, row.releaser, m.From, m.ID, m.Before.Rev, "rel_"+m.ID)
					raw, _ := json.Marshal(payload)
					_ = json.Unmarshal(raw, &m.Receipt)
					task = payload["task"].(map[string]any)
					task["rev"] = m.Before.Rev + 1
				}
			}
			row.doc(s, m, task, payload)
			if row.into != nil {
				m.Into = row.into(s)
			}
			token := "acc_" + m.ID
			if row.token != nil {
				token = row.token(m)
			}
			var status int
			var body string
			switch row.via {
			case "":
				status, body = s.arrive(row.mover, m.Into, m.ID, payload, token)
			case "import", "import new":
				status, body = s.imported(row.mover, m.Into, m.ID, payload)
			default:
				t.Fatalf("no door %q", row.via)
			}
			m.Body = body
			if status != row.status {
				t.Fatalf("the door answered %d, want %d: %s", status, row.status, body)
			}
			if row.refusal != "" {
				var refused struct {
					Error string `json:"error"`
				}
				_ = json.Unmarshal([]byte(body), &refused)
				if refused.Error != row.refusal {
					t.Fatalf("refused in other words: %q, want %q", refused.Error, row.refusal)
				}
			}
			for _, words := range row.never {
				if strings.Contains(body, words) {
					t.Fatalf("the door's answer holds %q: %s", words, body)
				}
			}
			if status/100 != 2 && m.Into != "" && (row.releaser != "" || m.Into != m.From) {
				if _, kept := s.find(t, m.Into, m.ID); kept {
					t.Fatalf("a refused move kept the task in %s", m.Into)
				}
			}
			if row.check != nil {
				row.check(t, s, m)
			}
		})
	}
}
