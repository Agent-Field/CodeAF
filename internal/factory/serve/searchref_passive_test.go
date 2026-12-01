package serve

import (
	"fmt"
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
