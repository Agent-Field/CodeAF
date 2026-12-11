package serve

import (
	"fmt"
	"slices"
	"testing"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
	"github.com/Agent-Field/codeaf/internal/factory/store"
)

func TestSearchReferenceReadsSkipLiveProjections(t *testing.T) {
	o := newWSOrg(t)
	ws := o.create(t, "santosh", api.WorkstreamNew{Name: "Launch"})
	o.h.seam.Load = func() (factory.Snapshot, error) {
		return factory.Snapshot{}, fmt.Errorf("test forbids live job projections")
	}
	var work api.WorkHome
	o.do(t, "santosh", "GET", "/v1/searchref/work", -1, nil, 200, &work)
	if len(work.Workstreams) == 0 {
		t.Fatal("passive Work lost the visible project")
	}
	o.do(t, "santosh", "GET", "/v1/searchref/people?query=mia", -1, nil, 200, nil)
	o.do(t, "santosh", "GET", "/v1/searchref/workstreams/"+ws.ID+"/files", -1, nil, 200, nil)
}

func TestSearchReferenceWorkRanksExactTitlesBeforeTheWindow(t *testing.T) {
	o := newWSOrg(t)
	ws := o.create(t, "santosh", api.WorkstreamNew{Name: "Launch"})
	if err := o.st.EditWorkstreamTasks(func(w store.TaskWrite) error {
		for i := range 512 {
			title := "Launch details"
			if i == 0 {
				title = "Unrelated"
			}
			if i == 511 {
				title = "Launch"
			}
			if err := w.Put(factory.WorkstreamTask{WS: ws.ID, ID: fmt.Sprintf("t%03d", i), Title: title,
				Owner: factory.TaskOwner{Kind: factory.TaskOwnerPerson, ID: "santosh"}}, 0); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	var work api.WorkHome
	o.do(t, "santosh", "GET", "/v1/searchref/work?query=launch", -1, nil, 200, &work)
	if len(work.Tasks) == 0 || work.Tasks[0].ID != "t511" || !work.Truncated {
		t.Fatalf("exact match did not rank within the window of %d items", len(work.Tasks))
	}
	for _, task := range work.Tasks {
		if task.Title == "Unrelated" {
			t.Fatal("unmatched task consumed a work slot")
		}
	}
}

func TestSearchReferenceDirectoryFiltersExactRecipientBeforeTheWindow(t *testing.T) {
	o := newWSOrg(t)
	for i := range 110 {
		o.h.viewer.see(api.Profile{Handle: fmt.Sprintf("a%03d", i), Name: "Mia"}, o.now, o.now, "")
	}
	var people api.People
	o.do(t, "santosh", "GET", "/v1/searchref/people?query=mi&recipient=mia", -1, nil, 200, &people)
	if len(people.People) != 1 || people.People[0].Handle != "mia" || people.Truncated {
		t.Fatalf("recipient filtered after the window: %d people, truncated %v", len(people.People), people.Truncated)
	}
}

func TestSearchReferenceExactHandleWinsDisplayNameTies(t *testing.T) {
	o := newWSOrg(t)
	for i := range 110 {
		o.h.viewer.see(api.Profile{Handle: fmt.Sprintf("a%03d", i), Name: "mia"}, o.now, o.now, "")
	}
	var people api.People
	o.do(t, "santosh", "GET", "/v1/searchref/people?query=mia", -1, nil, 200, &people)
	if len(people.People) == 0 || people.People[0].Handle != "mia" {
		t.Fatal("exact handle was lost among display-name ties")
	}
	var exact api.People
	o.do(t, "santosh", "GET", "/v1/searchref/people?handle=mia", -1, nil, 200, &exact)
	if len(exact.People) != 1 || exact.People[0].Handle != "mia" || exact.Truncated {
		t.Fatal("exact reference lookup included fuzzy candidates")
	}
}

func TestSearchReferenceWorkFiltersRelatedTasksAndAsksBeforeTheWindow(t *testing.T) {
	o := newWSOrg(t)
	ws := o.create(t, "santosh", api.WorkstreamNew{Name: "Launch"})
	if err := o.st.EditWorkstreamTasks(func(w store.TaskWrite) error {
		for i := range 502 {
			task := factory.WorkstreamTask{WS: ws.ID, ID: fmt.Sprintf("t%03d", i), Title: "Task",
				Owner: factory.TaskOwner{Kind: factory.TaskOwnerPerson, ID: "santosh"}}
			if i < 500 {
				task.State = factory.TaskNeeds
				task.Ask = &factory.TaskAsk{ID: "other", By: &factory.TaskEventBy{Kind: factory.TaskByPerson, ID: "mia"}, Decider: &factory.PersonRef{ID: "abir"}}
			} else if i == 500 {
				task.Owner.ID = "mia"
			} else {
				task.State = factory.TaskNeeds
				task.Ask = &factory.TaskAsk{ID: "mine", By: &factory.TaskEventBy{Kind: factory.TaskByPerson, ID: "mia"}}
			}
			if err := w.Put(task, 0); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		Query string
		Count int
		Last  string
	}{
		{"person=mia", 2, "t501"}, {"asked_by=mia", 1, "t501"},
	} {
		var work api.WorkHome
		o.do(t, "santosh", "GET", "/v1/searchref/work?"+tc.Query, -1, nil, 200, &work)
		if len(work.Tasks) != tc.Count || work.Tasks[len(work.Tasks)-1].ID != tc.Last || work.Truncated {
			t.Fatalf("%s: %d tasks, truncated=%v", tc.Query, len(work.Tasks), work.Truncated)
		}
	}
}

func TestSearchReferenceKeepsAll33EligibleAsksOnOneTask(t *testing.T) {
	o := newWSOrg(t)
	ws := o.create(t, "santosh", api.WorkstreamNew{Name: "Launch"})
	task := factory.WorkstreamTask{WS: ws.ID, ID: "task", Title: "Task", State: factory.TaskNeeds,
		Owner: factory.TaskOwner{Kind: factory.TaskOwnerPerson, ID: "santosh"}}
	for i := range 33 {
		task.Asks = append(task.Asks, factory.TaskAsk{ID: fmt.Sprint(i), Title: "Confirm?",
			By: &factory.TaskEventBy{Kind: factory.TaskByPerson, ID: "mia"}})
	}
	if err := o.st.EditWorkstreamTasks(func(w store.TaskWrite) error { return w.Put(task, 0) }); err != nil {
		t.Fatal(err)
	}
	var work api.WorkHome
	o.do(t, "santosh", "GET", "/v1/searchref/work?asked_by=mia", -1, nil, 200, &work)
	if len(work.Tasks) != 1 || len(work.Tasks[0].Asks) != 33 || work.Truncated {
		t.Fatalf("eligible Asks were clipped: %+v", work)
	}
}

func TestSearchReferenceDirectoryExcludesTeammatesBeforeTheWindow(t *testing.T) {
	o := newWSOrg(t)
	const team = "tm_large"
	members := make([]string, 0, 110)
	for i := range 110 {
		handle := fmt.Sprintf("a%03d", i)
		members = append(members, handle)
		o.h.viewer.see(api.Profile{Handle: handle, Name: handle}, o.now, o.now, "")
	}
	if err := o.st.ChangeTeams(func(teams *[]store.Team) error {
		*teams = append(*teams, store.Team{ID: team, Name: "Large team", Members: members})
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	hasMia := func(rows []api.Person) bool {
		return slices.ContainsFunc(rows, func(p api.Person) bool { return p.Handle == "mia" })
	}
	var before, after api.People
	o.do(t, "santosh", "GET", "/v1/searchref/people", -1, nil, 200, &before)
	if !before.Truncated || hasMia(before.People) {
		t.Fatal("the ordinary directory did not demonstrate a crowded first page")
	}
	o.do(t, "santosh", "GET", "/v1/searchref/people?exclude_team="+team, -1, nil, 200, &after)
	if after.Truncated || !hasMia(after.People) {
		t.Fatalf("team members filled the filtered directory window: got %d people, truncated %v", len(after.People), after.Truncated)
	}
	for _, person := range after.People {
		if slices.Contains(members, person.Handle) || person.You || person.Role != roleMember {
			t.Fatalf("ineligible teammate %+v", person)
		}
	}
	o.do(t, "santosh", "GET", "/v1/searchref/people?exclude_team=tm_missing", -1, nil, 404, nil)
}
