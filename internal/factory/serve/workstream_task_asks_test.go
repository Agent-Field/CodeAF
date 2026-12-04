package serve

import (
	"strings"
	"testing"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/acl"
	"github.com/Agent-Field/codeaf/internal/factory/api"
)

// A PERSON ASKS ONE DECIDER (v2 J7 "Priya asks"). santosh raises an Ask on a
// task to abir, who is in the workstream; mia, who is not, is refused by name.
// (The fixture names every person Priya Nair.) The task waits, the thread
// says who asked whom, only abir answers, the
// answer is kept as a decision, and work that was up next is up next again.
func TestAPersonAsksOneDeciderInTheWorkstreamAndTheAnswerIsADecision(t *testing.T) {
	o, path := taskOrg(t, "edit")
	task := o.task(t, "santosh", path, api.TaskCreate{Title: "Fix the two crash reports", DoneBy: factory.TaskDoneBy{Kind: factory.TaskByPerson, ID: "santosh", Name: "santosh"}})
	ask := func(decider string) map[string]any {
		return map[string]any{"add_ask": map[string]any{"title": "Can the two crash fixes land before the 28th?", "decider": map[string]string{"id": decider, "name": decider}}}
	}

	var refused struct {
		Error string `json:"error"`
	}
	o.do(t, "santosh", "PATCH", path+"/tasks/"+task.ID, task.Rev, ask("mia"), 422, &refused)
	if !strings.Contains(refused.Error, "mia is not in this workstream") {
		t.Fatalf("an outsider was refused with %q", refused.Error)
	}
	o.do(t, "santosh", "PATCH", path+"/tasks/"+task.ID, task.Rev, ask("santosh"), 422, nil)

	var asked api.WorkstreamTask
	o.do(t, "santosh", "PATCH", path+"/tasks/"+task.ID, task.Rev, ask("abir"), 200, &asked)
	if asked.State != factory.TaskNeeds || len(asked.Asks) != 1 {
		t.Fatalf("asked %+v", asked)
	}
	a := asked.Asks[0]
	if a.Decider == nil || a.Decider.ID != "abir" || a.By == nil || a.By.Kind != factory.TaskByPerson || a.By.ID != "santosh" {
		t.Fatalf("the Ask names %+v, raised by %+v", a.Decider, a.By)
	}
	if len(a.Options) != 2 || a.Options[0].Label != "Yes" || a.Options[1].Label != "No" {
		t.Fatalf("a person's Ask offers %+v, want Yes and No", a.Options)
	}
	if !o.threadSays(t, path, task.ID, " asks Priya Nair: Can the two crash fixes land before the 28th?") {
		t.Fatal("the thread does not say who asked whom")
	}

	// Only the decider answers; their answer, in words or Yes/No, decides.
	o.do(t, "santosh", "POST", path+"/tasks/"+task.ID+"/answer", -1, api.TaskAnswer{Ask: a.ID, Option: "yes"}, 403, nil)
	var answered api.WorkstreamTask
	o.do(t, "abir", "POST", path+"/tasks/"+task.ID+"/answer", -1, api.TaskAnswer{Ask: a.ID, Option: "yes", Text: "if the review is done by the 26th"}, 200, &answered)
	if len(answered.Asks) != 0 || answered.State != factory.TaskUpNext {
		t.Fatalf("answered: %d Asks, state %s, want none and up next", len(answered.Asks), answered.State)
	}
	var ws api.Workstream
	o.do(t, "santosh", "GET", path, -1, nil, 200, &ws)
	found := false
	for _, d := range ws.Decisions {
		if d.Text == "Can the two crash fixes land before the 28th? Yes · if the review is done by the 26th" && d.By == "abir" {
			found = d.From != nil && d.From.Kind == factory.DecisionFromAsk && d.From.Task == task.ID
		}
	}
	if !found {
		t.Fatalf("the answer is not a decision: %+v", ws.Decisions)
	}

	// Finished work takes no Ask.
	var done api.WorkstreamTask
	cur := o.one(t, path, task.ID)
	o.do(t, "santosh", "PATCH", path+"/tasks/"+task.ID, cur.Rev, map[string]any{"state": "done"}, 200, &done)
	o.do(t, "santosh", "PATCH", path+"/tasks/"+task.ID, done.Rev, ask("abir"), 422, nil)
}

// LIVE TEST 2026-11-23 #33: a one-click answer to a person's question had no
// Undo. It lets nothing happen by itself, so whoever answered can take it back:
// the question opens again and the decision it made is withdrawn.
func TestTheAnswerToAPersonsQuestionCanBeUndoneByWhoeverGaveIt(t *testing.T) {
	o, path := taskOrg(t, "edit")
	task := o.task(t, "santosh", path, api.TaskCreate{Title: "Pick the launch photo", DoneBy: factory.TaskDoneBy{Kind: factory.TaskByPerson, ID: "santosh", Name: "santosh"}})
	var asked api.WorkstreamTask
	o.do(t, "santosh", "PATCH", path+"/tasks/"+task.ID, task.Rev, map[string]any{"add_ask": map[string]any{"title": "The beach photo?", "decider": map[string]string{"id": "abir", "name": "abir"}}}, 200, &asked)
	a := asked.Asks[0]

	var answered api.WorkstreamTask
	o.do(t, "abir", "POST", path+"/tasks/"+task.ID+"/answer", -1, api.TaskAnswer{Ask: a.ID, Option: "yes"}, 200, &answered)
	if len(answered.Undoable) != 1 || answered.Undoable[0].Ask.ID != a.ID {
		t.Fatalf("the answer is not kept to undo: %+v", answered.Undoable)
	}
	o.do(t, "santosh", "PATCH", path+"/tasks/"+task.ID, answered.Rev, map[string]any{"undo_answer": a.ID}, 403, nil)

	var undone api.WorkstreamTask
	o.do(t, "abir", "PATCH", path+"/tasks/"+task.ID, answered.Rev, map[string]any{"undo_answer": a.ID}, 200, &undone)
	if undone.State != factory.TaskNeeds || len(undone.Asks) != 1 || undone.Asks[0].ID != a.ID || len(undone.Undoable) != 0 {
		t.Fatalf("after the undo: state %s, %d Asks, %d undoable", undone.State, len(undone.Asks), len(undone.Undoable))
	}
	var ws api.Workstream
	o.do(t, "santosh", "GET", path, -1, nil, 200, &ws)
	for _, d := range ws.Decisions {
		if strings.HasPrefix(d.Text, "The beach photo?") && d.State != factory.DecisionWithdrawn {
			t.Fatalf("the decision still stands: %+v", d)
		}
	}
}

// AN ASK GOES ONLY TO SOMEONE WHOSE ROLE ANSWERS (live 2026-11-27, C14: Bob
// asked Ann, who had Can view; her Inbox offered Yes and No, and the server
// refused her answer with "only Ann Avery answers this Ask"). Answering is the
// answer verb (factory.MayAnswerAsk): an Ask to someone without it is refused
// when it is raised, and someone whose role lost it after being asked is told
// their role is why.
func TestAnAskGoesOnlyToSomeoneWhoseRoleAnswers(t *testing.T) {
	o, path := taskOrg(t, "view")
	share := func(role string) {
		shares := []factory.Share{{Kind: "person", ID: "abir", Role: role}}
		o.do(t, "santosh", "PUT", path+"/shares", -1, api.WorkstreamSharesPut{Shares: &shares}, 200, nil)
	}
	task := o.task(t, "santosh", path, api.TaskCreate{Title: "Pick the launch date", DoneBy: factory.TaskDoneBy{Kind: factory.TaskByPerson, ID: "santosh", Name: "santosh"}})
	ask := map[string]any{"add_ask": map[string]any{"title": "The 3rd or the 10th?", "decider": map[string]string{"id": "abir", "name": "abir"}}}

	var refused struct {
		Error string `json:"error"`
	}
	for _, role := range []string{"view", "comment"} {
		share(role)
		o.do(t, "santosh", "PATCH", path+"/tasks/"+task.ID, task.Rev, ask, 422, &refused)
		if !strings.Contains(refused.Error, "does not let them answer questions") {
			t.Fatalf("an Ask to Can %s was refused with %q", role, refused.Error)
		}
	}

	// Asked while they could answer, then moved to Can view: told why.
	share("edit")
	var asked api.WorkstreamTask
	o.do(t, "santosh", "PATCH", path+"/tasks/"+task.ID, task.Rev, ask, 200, &asked)
	share("view")
	o.do(t, "abir", "POST", path+"/tasks/"+task.ID+"/answer", -1, api.TaskAnswer{Ask: asked.Asks[0].ID, Option: "yes"}, 403, &refused)
	if !strings.Contains(refused.Error, "your role in this workstream does not let you answer") {
		t.Fatalf("a decider without Answer was refused with %q", refused.Error)
	}

	// Whoever asked hands it on, so it never waits on someone who can't answer.
	cur := o.one(t, path, task.ID)
	var handed api.WorkstreamTask
	o.do(t, "santosh", "PATCH", path+"/tasks/"+task.ID, cur.Rev, map[string]any{"ask_hand": map[string]any{"ask": asked.Asks[0].ID, "to": map[string]string{"id": "santosh", "name": "santosh"}}}, 200, &handed)
	if len(handed.Asks) != 1 || handed.Asks[0].Decider == nil || handed.Asks[0].Decider.ID != "santosh" {
		t.Fatalf("handed on: %+v", handed.Asks)
	}
	o.do(t, "santosh", "POST", path+"/tasks/"+task.ID+"/answer", -1, api.TaskAnswer{Ask: asked.Asks[0].ID, Option: "yes"}, 200, nil)
}

// A ROLE GIVEN BY A GRANT PUTS THEM IN THE WORKSTREAM (C15, 2026-11-27). The
// Share sheet keeps an organization's own role as a grant; mia holds
// "reviewer" (view, comment, answer) that way, so she is among its people with
// her role's name and verbs, can be asked, and answers without Edit.
func TestAPersonWithAGrantedRoleIsInTheWorkstreamAndAnswers(t *testing.T) {
	o := newWSOrg(t)
	o.setAccessPolicy(t, func(p *acl.Policy) {
		p.Roles = append(p.Roles, acl.Role{Name: "reviewer", Verbs: []string{acl.VerbView, acl.VerbComment, acl.VerbAnswer}})
	})
	ws := o.create(t, "santosh", api.WorkstreamNew{Name: "Pantry"})
	path := "/v1/workstreams/" + ws.ID
	shares := []factory.Share{{Kind: "person", ID: "abir", Role: "view"}}
	o.do(t, "santosh", "PUT", path+"/shares", -1, api.WorkstreamSharesPut{Shares: &shares}, 200, nil)
	o.do(t, "santosh", "POST", accessWorkstreamPath(ws.ID)+"/grants", -1, personGrant("mia", "reviewer"), 201, nil)

	var got api.Workstream
	o.do(t, "santosh", "GET", path, -1, nil, 200, &got)
	byID := map[string]api.WorkstreamMember{}
	for _, m := range got.People {
		byID[m.ID] = m
	}
	if m := byID["mia"]; !m.Granted || m.RoleName != "reviewer" || m.Role != factory.RoleComment || strings.Join(m.Verbs, ",") != "view,comment,answer" {
		t.Fatalf("mia among the people: %+v", m)
	}
	if m := byID["abir"]; m.Granted || m.RoleName != "" || strings.Join(m.Verbs, ",") != "view" {
		t.Fatalf("abir among the people: %+v", m)
	}

	task := o.task(t, "santosh", path, api.TaskCreate{Title: "Pick the launch date", DoneBy: factory.TaskDoneBy{Kind: factory.TaskByPerson, ID: "santosh", Name: "santosh"}})
	var asked, answered api.WorkstreamTask
	o.do(t, "santosh", "PATCH", path+"/tasks/"+task.ID, task.Rev, map[string]any{"add_ask": map[string]any{"title": "The 3rd or the 10th?", "decider": map[string]string{"id": "mia", "name": "mia"}}}, 200, &asked)
	o.do(t, "mia", "POST", path+"/tasks/"+task.ID+"/answer", -1, api.TaskAnswer{Ask: asked.Asks[0].ID, Option: "yes"}, 200, &answered)
	if len(answered.Asks) != 0 {
		t.Fatalf("mia's answer left %d Asks open", len(answered.Asks))
	}
}
