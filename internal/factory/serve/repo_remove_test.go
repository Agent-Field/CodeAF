package serve_test

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
	"github.com/Agent-Field/codeaf/internal/factory/serve"
	"github.com/Agent-Field/codeaf/internal/factory/store"
)

// REMOVING A REPOSITORY drops its connection from the factory: it leaves the
// watched list and its settings here, nothing works on it, and the removal is
// recorded as the operator's "disconnected repo". GitHub is not touched, and
// its finished jobs stay on the queue (Done) and readable by their own read.
func TestRepoRemoveDropsTheConnectionAndKeepsFinishedJobsReadable(t *testing.T) {
	f := newOffFloor(t, "acme/api", "acme/web")
	connects := 0
	f.h.Close()
	f.seam.ConnectGitHub = func(context.Context, string) error { connects++; return nil }
	f.h = serve.New(f.seam, f.cfg)
	t.Cleanup(f.h.Close)
	if err := f.st.SetAvailableRepos(store.AvailableRepos{Identity: "sam", Repos: []factory.RepoInfo{{Full: "acme/api"}, {Full: "acme/web"}}}); err != nil {
		t.Fatal(err)
	}
	discovery := filepath.Join(f.st.Root(), "available-repos.json")
	before, err := os.ReadFile(discovery)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.st.SetRepoBranchPrefix("acme/api", "fx/", "sam", time.Now()); err != nil {
		t.Fatal(err)
	}
	done := f.create(t, factory.Item{Num: 4, State: factory.StateShipped, DoneHow: "merged", Assignee: "sam"})
	backlog := f.create(t, factory.Item{Num: 3, State: factory.StateNew, Assignee: "sam"})

	checkJSON(t, verbRequest(f.h, "DELETE", "/v1/repos/acme/api", ""), 200)

	if got := f.watched(t); !reflect.DeepEqual(got, []string{"acme/web"}) {
		t.Fatalf("watched after remove = %v", got)
	}
	q := queueJobs(t, f, "")
	ids := map[int]api.Job{}
	for _, j := range q.Jobs {
		ids[j.ID] = j
	}
	if j, ok := ids[done.ID]; !ok || j.Repo != "acme/api" || j.State != api.StateDone {
		t.Fatalf("a removed repository's finished job left Done: %+v", q.Jobs)
	}
	if _, ok := ids[backlog.ID]; ok {
		t.Fatalf("a removed repository's unstarted job stayed on the queue: %+v", q.Jobs)
	}
	for _, r := range q.Repos {
		if strings.EqualFold(r.Name, "acme/api") {
			t.Fatalf("a removed repository is still connected: %+v", q.Repos)
		}
	}
	if j := f.read(t, done); j.ID != done.ID || j.Repo != "acme/api" || j.RepoOff || j.Can.RunAgain {
		t.Fatalf("finished job read = %+v", j)
	}
	prefixes, err := f.st.RepoBranchPrefixes()
	if err != nil || prefixes["acme/api"] != "" {
		t.Fatalf("a removed repository kept its settings: %v %v", prefixes, err)
	}
	after, err := os.ReadFile(discovery)
	if err != nil || string(after) != string(before) || connects != 0 {
		t.Fatalf("removing a repository touched GitHub: discovery changed %v, connects %d", string(after) != string(before), connects)
	}
	events, err := f.rec.Since(context.Background(), time.Time{})
	if err != nil || len(events) == 0 {
		t.Fatalf("events: %v %v", events, err)
	}
	last := events[len(events)-1]
	if last.Verb != "disconnected repo" || last.Handle != "sam" || !last.Actor.Operator || !strings.Contains(last.Detail, "removed acme/api") {
		t.Fatalf("removal recorded as %+v", last)
	}
}

// A REPOSITORY WITH WORK UNDER WAY IS NEVER REMOVED: the refusal names the
// work and nothing changes. There is no stop-and-remove.
func TestRepoRemoveIsRefusedWhileAJobRuns(t *testing.T) {
	f := newOffFloor(t, "acme/api")
	f.create(t, runningItem(12))

	w := verbRequest(f.h, "DELETE", "/v1/repos/acme/api", "")
	checkJSON(t, w, 409)
	words, reason := refusal(t, w)
	if reason != api.ReasonHasRunning || !strings.Contains(words, "api#12") || !strings.Contains(words, "not removed") {
		t.Fatalf("refusal = %q %q", reason, words)
	}
	if got := f.watched(t); !reflect.DeepEqual(got, []string{"acme/api"}) {
		t.Fatalf("a refused removal changed the list: %v", got)
	}
}
