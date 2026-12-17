package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/appwire"
	"github.com/Agent-Field/codeaf/internal/factory/aisearch"
	"github.com/Agent-Field/codeaf/internal/factory/api"
)

// The search reads only issue jobs that are not dropped or dismissed, in the
// order the bar sent (ids it was not given are skipped), each with the words
// the judge reads off its desk.
func TestAISearchReadsTheCallersIssueJobsInTheBarsOrder(t *testing.T) {
	q := api.Queue{Jobs: []api.Job{
		{ID: 1, Repo: "acme/api", Num: 1, Kind: "issue", Title: "Ledger total is wrong", Desk: &api.JobDesk{Body: "the sum", Labels: []string{"bug"}, Triage: api.Triage{Area: "ledger"}}},
		{ID: 2, Repo: "acme/api", Num: 2, Kind: "issue", Title: "Dropped", State: api.StateDropped},
		{ID: 3, Repo: "acme/api", Num: 3, Kind: "issue", Title: "Dismissed", Dismissed: true},
		{ID: 4, Repo: "acme/api", Num: 4, Title: "No kind is an issue"},
		{ID: 5, Repo: "acme/api", Num: 5, Kind: "pull", Title: "A pull request"},
	}}
	all := appAISearchItems(q, nil)
	if len(all) != 2 || all[0].ID != 1 || all[1].ID != 4 {
		t.Fatalf("read %+v", all)
	}
	if all[0].Body != "the sum" || all[0].Labels[0] != "bug" || all[0].Triage.Area != "ledger" {
		t.Fatalf("words %+v", all[0])
	}
	if some := appAISearchItems(q, []int{4, 2, 9, 1}); len(some) != 2 || some[0].ID != 4 || some[1].ID != 1 {
		t.Fatalf("scoped %+v", some)
	}
}

// aiSearchOrg is a stub factory whose queue names a default model: the shape
// Ask AI reads before it starts anything. Mode is what /v1/me reports it as.
type aiSearchOrg struct {
	mode  string
	model string
}

func (o *aiSearchOrg) serve(w http.ResponseWriter, r *http.Request) {
	switch r.URL.Path {
	case "/v1/me", "/v1/about":
		orgJSON(w, 200, api.Me{Contract: api.Contract, Factory: api.Factory{Name: "Acme"}, Mode: o.mode, Profile: api.Profile{Handle: "santosh"}})
	case "/v1/queue":
		orgJSON(w, 200, api.Queue{Model: o.model, Jobs: []api.Job{{ID: 1, Repo: "acme/api", Num: 1, Kind: "issue", Title: "Ledger total is wrong"}}})
	default:
		orgRefuse(w, 404, "factory endpoint not found")
	}
}

// aiSearchOrgWire attaches a stub factory in the given mode through the real
// factory.attach, and answers what this app's models.list offers.
func aiSearchOrgWire(t *testing.T, mode string, offered []appwire.Model) (*factoryWire, string) {
	t.Helper()
	o := &aiSearchOrg{mode: mode, model: "org/only-there"}
	srv := httptest.NewServer(http.HandlerFunc(o.serve))
	t.Cleanup(srv.Close)
	w := newFactoryWire(t, testFactoryHub(t))
	w.backend.listModels = func() ([]appwire.Model, error) { return offered, nil }
	var conn appwire.FactoryConnection
	w.must("factory.attach", map[string]any{"url": srv.URL, "token": testHostToken}, &conn)
	return w, conn.ID
}

// ASK AI RUNS ON THIS COMPUTER, on this computer's own key and provider. For an
// organization the model is the organization's, so when this app does not
// offer it both the estimate and the start refuse in words naming it, and no
// run is kept; when it is offered the start goes on as before.
func TestAISearchOnAnOrganizationSaysWhenThisComputerCannotRunIt(t *testing.T) {
	ask := func(id string) map[string]any {
		return map[string]any{"factory": id, "question": "anything touching the ledger"}
	}
	w, id := aiSearchOrgWire(t, api.FactoryTeam, nil)
	// The registry is the engine's own and outlives one test, so what is
	// proved is that the refusals kept no NEW run.
	before := aiSearchRunsKept()
	for _, method := range []string{"factory.ai_search_estimate", "factory.ai_search"} {
		msg := w.mustFail(method, ask(id), appwire.CodeConflict)
		for _, want := range []string{"Ask AI runs on this computer", "doesn't offer org/only-there", "Settings › Models"} {
			if !strings.Contains(msg, want) {
				t.Errorf("%s: %q lacks %q", method, msg, want)
			}
		}
	}
	w.mustFail("factory.ai_search_status", map[string]any{"run": "s_none"}, appwire.CodeNotFound)
	if n := aiSearchRunsKept(); n != before {
		t.Fatalf("a refused start kept %d new runs", n-before)
	}

	w, id = aiSearchOrgWire(t, api.FactoryTeam, []appwire.Model{{ID: "org/only-there"}})
	var est appwire.FactoryAISearchEstimate
	w.must("factory.ai_search_estimate", ask(id), &est)
	if est.Model != "org/only-there" {
		t.Fatalf("estimate read model %q", est.Model)
	}
	var started appwire.FactoryAISearchStarted
	w.must("factory.ai_search", ask(id), &started)
	if !strings.HasPrefix(started.Run, "s_") || len(started.Run) < 10 {
		t.Fatalf("start answered %+v", started)
	}
	// No provider is connected here, so the run's own model call fails, and
	// it stays readable by id to its end, as any run does.
	if run := aiSearchWaitTilEnded(t, w, started.Run); run.Status.Model != "org/only-there" {
		t.Fatalf("the run read model %q", run.Status.Model)
	}
}

// aiSearchWaitTilEnded reads a run until it is done, failed or stopped. A run
// outlives the call that started it, and writes its factory's answers when it
// ends, so a test that started one waits here before its home goes away.
func aiSearchWaitTilEnded(t *testing.T, w *factoryWire, id string) appwire.FactoryAISearchRun {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for {
		run, err := w.backend.FactoryAISearchStatus(id)
		if err != nil {
			t.Fatal(err)
		}
		switch run.Status.Phase {
		case aisearch.PhaseDone, aisearch.PhaseFailed, aisearch.PhaseStopped:
			// The run's last act is its save, made under cacheMu; holding
			// that lock once proves it is over before the home goes away.
			appAISearch.cacheMu.Lock()
			appAISearch.cacheMu.Unlock()
			return run
		}
		if time.Now().After(deadline) {
			t.Fatalf("the run never finished: %+v", run.Status)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// aiSearchRunsKept is how many runs the registry holds, under its lock.
func aiSearchRunsKept() int {
	appAISearch.mu.Lock()
	defer appAISearch.mu.Unlock()
	return len(appAISearch.runs)
}

// A SOLO FACTORY IS NEVER ASKED what this computer offers: it is this
// computer's own factory, and Ask AI on it starts as before even when
// models.list here is empty or fails.
func TestAISearchOnASoloFactoryIsNotAskedWhatThisComputerOffers(t *testing.T) {
	w, id := aiSearchOrgWire(t, api.FactorySolo, nil)
	// The helper must never reach models.list for a solo factory; a list that
	// fails would refuse the start if it did.
	w.backend.listModels = func() ([]appwire.Model, error) {
		return nil, appwire.Errorf(appwire.CodeEngine, "models.list was read for a solo factory")
	}
	ask := map[string]any{"factory": id, "question": "anything touching the ledger"}
	var est appwire.FactoryAISearchEstimate
	w.must("factory.ai_search_estimate", ask, &est)
	var started appwire.FactoryAISearchStarted
	w.must("factory.ai_search", ask, &started)
	if !strings.HasPrefix(started.Run, "s_") {
		t.Fatalf("a solo start answered %+v", started)
	}
	// The run ends on its own (no provider is connected), and the test waits
	// for it: a run outlives its call and writes its answers when it ends.
	aiSearchWaitTilEnded(t, w, started.Run)
}
