package main

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/appwire"
)

// AN EMPTY SEARCH SAYS WHAT IT READ: search.all's local groups carry how many
// conversations, crews and tasks it read through, counted from the same lists
// it searched, and leave the count out where it is not known exactly (the
// message index and factory queues).
func TestAppSearchAllSaysHowManyObjectsEachGroupSearched(t *testing.T) {
	root := resolvedTempDir(t)
	_, workspace := wakeEnvironment(t, root)
	rec := newAppRecorder()
	backend := newAppBackend(rec, appOpenInProcess)
	backend.profileDir = filepath.Join(root, "profile")
	defer backend.Close()
	spoken, err := mustCreate(t, backend, appwire.CreateAsk{Workspace: workspace})
	if err != nil {
		t.Fatalf("create = %v", err)
	}
	if _, err := backend.Send(spoken.ID, "say done", ""); err != nil {
		t.Fatalf("send = %v", err)
	}
	rec.waitFor(t, 30*time.Second, func(event string, data any) bool {
		d, ok := data.(appwire.TurnDone)
		return ok && d.Agent == spoken.ID
	})

	listed, err := backend.ListAgents("")
	if err != nil {
		t.Fatal(err)
	}
	crews, err := backend.CrewList(true)
	if err != nil {
		t.Fatal(err)
	}
	_, tasks := backend.searchTasks("", 1)
	groups, err := backend.SearchAll("zzqx-no-such-words", 8)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]*int{appwire.HitAgent: appSearched(len(listed)), appwire.HitCrew: appSearched(len(crews)), appwire.HitTask: appSearched(tasks), appwire.HitMessage: nil, appwire.HitJob: nil}
	for _, g := range groups {
		if len(g.Hits) != 0 {
			t.Fatalf("%s found %+v for words nobody wrote", g.Kind, g.Hits)
		}
		w, ok := want[g.Kind]
		if !ok {
			continue
		}
		switch {
		case w == nil && g.Searched != nil:
			t.Errorf("%s claimed %d searched; its count is not known exactly", g.Kind, *g.Searched)
		case w != nil && (g.Searched == nil || *g.Searched != *w):
			t.Errorf("%s searched = %v, want %d", g.Kind, g.Searched, *w)
		}
	}
	if len(listed) == 0 || *want[appwire.HitAgent] == 0 {
		t.Fatal("the spoken conversation was not among those searched")
	}
}
