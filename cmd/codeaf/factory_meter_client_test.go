package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/agentfield"
	"github.com/Agent-Field/codeaf/internal/factory/api"
	factoryrun "github.com/Agent-Field/codeaf/internal/factory/run"
)

// fakeDoor is the organization server's grant routes, as the runner sees them.
type fakeDoor struct {
	mu      sync.Mutex
	grants  []api.FactoryModelGrant
	deleted []string
	state   api.FactoryModelGrantState
	bearers []string
	// checks is each cap check the runner sent, and checked what it answers.
	checks  []api.FactoryCapCheck
	checked api.FactoryModelGrantState
	// missing answers a grant read as the door does for a job it holds no
	// access for; gets counts the reads.
	missing bool
	gets    int
}

func (d *fakeDoor) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.bearers = append(d.bearers, r.Header.Get("Authorization"))
	switch {
	case r.Method == http.MethodPost && r.URL.Path == api.FactoryCapCheckPath:
		var c api.FactoryCapCheck
		_ = json.NewDecoder(r.Body).Decode(&c)
		d.checks = append(d.checks, c)
		_ = json.NewEncoder(w).Encode(d.checked)
	case r.Method == http.MethodPost && r.URL.Path == api.FactoryModelAccessPath:
		var g api.FactoryModelGrant
		_ = json.NewDecoder(r.Body).Decode(&g)
		d.grants = append(d.grants, g)
		_ = json.NewEncoder(w).Encode(api.FactoryModelAccess{Job: g.Job, Token: "cfj_x", ModelURL: api.FactoryModelPath})
	case r.Method == http.MethodGet:
		d.gets++
		if d.missing {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		_ = json.NewEncoder(w).Encode(d.state)
	case r.Method == http.MethodDelete:
		d.deleted = append(d.deleted, r.URL.Path)
		w.WriteHeader(http.StatusNoContent)
	}
}

func meteredStep(t *testing.T, door *fakeDoor, result string) (factory.Item, error) {
	return meteredStepCapped(t, door, result, 2)
}

func meteredStepCapped(t *testing.T, door *fakeDoor, result string, cap float64) (factory.Item, error) {
	t.Helper()
	after, _, err := meteredStepOn(t, door, result, cap, nil)
	return after, err
}

// meteredStepOn runs a metered step on a control plane whose nodes are nodes
// (nil: the fake's own), and answers what was dispatched.
func meteredStepOn(t *testing.T, door *fakeDoor, result string, cap float64, nodes []agentfield.NodeReasoners) (factory.Item, []map[string]any, error) {
	t.Helper()
	appDayProfile(t)
	prev := afRemoteEvery
	afRemoteEvery = 10 * time.Millisecond
	t.Cleanup(func() { afRemoteEvery = prev })
	srv := httptest.NewServer(door)
	t.Cleanup(srv.Close)
	st, it, stage := afStepJob(t)
	_ = st.Update(it.ID, func(it *factory.Item) error {
		it.Cap, it.Starter, it.Product, it.Repo = cap, "abir", "Platform", "acme/api"
		return nil
	})
	it, _ = st.Get(it.ID)
	cp := &afFakeCP{tree: afNode("exec-root", "build_issue", "succeeded", "2026-11-07T12:00:00Z", "2026-11-07T12:00:05Z"),
		result: json.RawMessage(result), nodes: nodes}
	meter := newFactoryMeterClient(func(k string) string {
		return map[string]string{"CODEAF_FACTORY_METER_URL": srv.URL, "CODEAF_FACTORY_RUNNER_MODEL_TOKEN": "cfs_runner-token-0000000000000000"}[k]
	})
	r := &afRemote{items: st, floor: st, meter: meter, conn: func() (afClient, string, bool) { return cp, "workaf-node", true }}
	_, err := r.Step(context.Background(), factoryrun.Job{Item: it, Stage: stage})
	after, _ := st.Get(it.ID)
	cp.mu.Lock()
	defer cp.mu.Unlock()
	return after, cp.dispatched, err
}

// THE STEP'S NODE CARRIES ITS JOB'S OWN ACCESS. A reasoner that declares
// model_access is handed the job's access (cfj_…) with the step, so its model
// calls are booked to this job even while another job runs on the same node.
// A reasoner that does not declare it is sent no access.
func TestAMeteredStepHandsItsNodeTheJobsAccess(t *testing.T) {
	declares := []agentfield.NodeReasoners{{ID: "swe-planner", HealthStatus: "active", Reasoners: []agentfield.Reasoner{{ID: "build_issue",
		InputSchema: json.RawMessage(`{"type":"object","properties":{"title":{"type":"string"},"model_access":{"type":"string"}},"required":["title"]}`)}}}}
	door := &fakeDoor{state: api.FactoryModelGrantState{Job: 1, State: api.FactoryGrantOpen}}
	_, sent, err := meteredStepOn(t, door, `{"success":true,"summary":"done"}`, 2, declares)
	if err != nil || len(sent) != 1 || sent[0]["model_access"] != "cfj_x" {
		t.Fatalf("dispatched %v, err %v", sent, err)
	}
	door = &fakeDoor{state: api.FactoryModelGrantState{Job: 1, State: api.FactoryGrantOpen}}
	_, sent, err = meteredStepOn(t, door, `{"success":true,"summary":"done"}`, 2, nil)
	if err != nil || len(sent) != 1 || sent[0]["model_access"] != nil {
		t.Fatalf("a node that does not declare model_access was sent %v, err %v", sent, err)
	}
}

// BEFORE A STEP GOES TO ITS NODE THE RUNNER OPENS THE JOB'S MODEL ACCESS, so
// the node's calls are the job's; after the run it copies what the node spent
// into the job's books, where the job's budget sees it, and ends the access.
func TestAMeteredStepRegistersItsGrantAndBooksWhatItsNodeSpent(t *testing.T) {
	door := &fakeDoor{state: api.FactoryModelGrantState{Job: 1, State: api.FactoryGrantOpen, SpentUSD: 0.6, NodeSpentUSD: 0.56}}
	after, err := meteredStep(t, door, `{"success":true,"summary":"done","pr_url":"https://github.com/o/r/pull/9"}`)
	if err != nil {
		t.Fatalf("step = %v", err)
	}
	if len(door.grants) != 1 {
		t.Fatalf("grants = %+v", door.grants)
	}
	g := door.grants[0]
	if g.Job != after.ID || g.Step != "build" || g.Repo != "acme/api" || g.StartedBy != "abir" ||
		g.Team != "Platform" || g.BudgetUSD != 2 || len(g.Services) != 2 || g.Services[0] != "swe-af" || g.Services[1] != "runner" || g.Role != "worker" {
		t.Fatalf("grant = %+v", g)
	}
	if after.NodeSpent != 0.56 || factory.JobLifetimeSpent(after) < 0.56 {
		t.Fatalf("the job's books = node %g, lifetime %g; want the node's $0.56", after.NodeSpent, factory.JobLifetimeSpent(after))
	}
	if len(door.deleted) != 1 || door.bearers[0] != "Bearer cfs_runner-token-0000000000000000" {
		t.Fatalf("deleted %v, bearers %v", door.deleted, door.bearers)
	}
}

// A run the door stopped at a repo, team or organization cap hands the floor a
// cap stop with the cap's own sentence, so the job pauses and asks rather than
// failing its step.
func TestAStepTheDoorCappedSaysWhichLimit(t *testing.T) {
	words := "The repository acme/api has reached its monthly Factory cap of $5.00, so its jobs are paused."
	door := &fakeDoor{state: api.FactoryModelGrantState{Job: 1, State: api.FactoryGrantCapped, Limit: api.FactoryLimitRepo, Words: words, NodeSpentUSD: 5, QuoteUSD: 0.25}}
	_, err := meteredStep(t, door, `{"success":false,"summary":"model refused: 402"}`)
	var stop factory.SpendCapStop
	if !errors.As(err, &stop) || stop.Limit != api.FactoryLimitRepo || !strings.Contains(stop.Words, "monthly Factory cap of $5.00") || stop.QuoteUSD != 0.25 {
		t.Fatalf("err = %#v", err)
	}
	// The capped grant stays, so the door refuses every call for the paused
	// job, the runner's own included, until the job is opened again.
	if len(door.deleted) != 0 {
		t.Fatalf("the capped job's access was ended: %v", door.deleted)
	}
}

// A job with no budget of its own that the organization's default job budget
// stopped takes that budget as its own, so the job's budget stop pauses it and
// asks the person who started it to raise the budget or stop the job.
func TestAJobStoppedAtTheDefaultBudgetTakesItAsItsOwn(t *testing.T) {
	door := &fakeDoor{state: api.FactoryModelGrantState{Job: 1, State: api.FactoryGrantCapped, Limit: "job",
		Words: "Factory job #1 has reached its budget of $2.00, so it is paused.", BudgetUSD: 2, NodeSpentUSD: 2}}
	after, _ := meteredStepCapped(t, door, `{"success":false,"summary":"model refused: 402"}`, 0)
	if after.Cap != 2 || after.NodeSpent != 2 {
		t.Fatalf("job = cap %v, node spent %v; want the $2 default budget as its own", after.Cap, after.NodeSpent)
	}
}

// A YES AT A CAP ASKS THE DOOR FIRST. The runner sends the job's grant and the
// refused quote to the door's cap check: open clears the step to run again,
// capped answers the cap still in the way, with its own sentence.
func TestTheRunnerAsksTheDoorWhetherTheCapNowAllowsTheQuote(t *testing.T) {
	door := &fakeDoor{}
	srv := httptest.NewServer(door)
	t.Cleanup(srv.Close)
	st, it, _ := afStepJob(t)
	_ = st.Update(it.ID, func(it *factory.Item) error {
		it.Cap, it.Starter, it.Product, it.Repo = 2, "mia", "Platform", "acme/api"
		return nil
	})
	meter := newFactoryMeterClient(func(k string) string {
		return map[string]string{"CODEAF_FACTORY_METER_URL": srv.URL, "CODEAF_FACTORY_RUNNER_MODEL_TOKEN": "cfs_runner-token-0000000000000000"}[k]
	})
	r := &afRemote{items: st, floor: st, meter: meter}
	stop := factory.SpendCapStop{Limit: api.FactoryLimitRepo, Words: "repo words", QuoteUSD: 0.25}
	const team = "The team Platform has reached its monthly Factory cap of $1.00, so its jobs are paused."
	door.checked = api.FactoryModelGrantState{Job: it.ID, State: api.FactoryGrantCapped, Limit: api.FactoryLimitTeam, Words: team, QuoteUSD: 0.25}
	still, err := r.SpendCapClear(context.Background(), it.ID, stop)
	if err != nil || still.Limit != api.FactoryLimitTeam || still.Words != team || still.QuoteUSD != 0.25 {
		t.Fatalf("still = %+v, err %v", still, err)
	}
	if len(door.checks) != 1 || door.checks[0].QuoteUSD != 0.25 || door.checks[0].Grant.Job != it.ID ||
		door.checks[0].Grant.Repo != "acme/api" || door.checks[0].Grant.Team != "Platform" || door.checks[0].Grant.StartedBy != "mia" {
		t.Fatalf("checks = %+v", door.checks)
	}
	door.checked = api.FactoryModelGrantState{Job: it.ID, State: api.FactoryGrantOpen}
	if still, err := r.SpendCapClear(context.Background(), it.ID, stop); err != nil || still.Words != "" {
		t.Fatalf("an open cap answered %+v, err %v", still, err)
	}
}

// THE RUNNER'S OWN CALLS FOR A JOB ARE THE JOB'S. Before one goes to the door
// naming a job the door holds no access for (between steps, before the first),
// the runner opens the job's access for its own calls alone, from the job's
// repo, person, team and budget; it asks the door once, not on every call.
func TestTheRunnerOpensAJobsAccessForItsOwnCalls(t *testing.T) {
	door := &fakeDoor{missing: true}
	srv := httptest.NewServer(door)
	t.Cleanup(srv.Close)
	st, it, _ := afStepJob(t)
	_ = st.Update(it.ID, func(it *factory.Item) error {
		it.Cap, it.Starter, it.Product, it.Repo = 2, "mia", "Platform", "acme/api"
		return nil
	})
	meter := newFactoryMeterClient(func(k string) string {
		return map[string]string{"CODEAF_FACTORY_METER_URL": srv.URL, "CODEAF_FACTORY_RUNNER_MODEL_TOKEN": "cfs_runner-token-0000000000000000"}[k]
	})
	open := meter.jobOpener(st.Get)
	for range 2 {
		if err := open(context.Background(), it.ID); err != nil {
			t.Fatal(err)
		}
	}
	if len(door.grants) != 1 {
		t.Fatalf("grants = %+v, want one", door.grants)
	}
	g := door.grants[0]
	if g.Job != it.ID || g.Repo != "acme/api" || g.StartedBy != "mia" || g.Team != "Platform" || g.BudgetUSD != 2 ||
		len(g.Services) != 1 || g.Services[0] != "runner" {
		t.Fatalf("grant = %+v, want the job's, for the runner alone", g)
	}
	// A job the door already holds access for (a step's, or a paused one's)
	// is left as it is.
	door2 := &fakeDoor{state: api.FactoryModelGrantState{Job: it.ID, State: api.FactoryGrantCapped}}
	srv2 := httptest.NewServer(door2)
	t.Cleanup(srv2.Close)
	meter2 := newFactoryMeterClient(func(k string) string {
		return map[string]string{"CODEAF_FACTORY_METER_URL": srv2.URL, "CODEAF_FACTORY_RUNNER_MODEL_TOKEN": "cfs_runner-token-0000000000000000"}[k]
	})
	if err := meter2.jobOpener(st.Get)(context.Background(), it.ID); err != nil || len(door2.grants) != 0 {
		t.Fatalf("grants = %+v, err %v; want the held access left alone", door2.grants, err)
	}
	// Approval can end a grant between leases, even on the same runner.
	keep := factoryLocalLease(st, meter)
	keep(srv.URL, api.WorkerLease{Job: it.ID})
	if err := open(t.Context(), it.ID); err != nil || len(door.grants) != 2 {
		t.Fatalf("next lease did not reopen access: grants=%v, err=%v", door.grants, err)
	}
	// A job this runner does not have is not opened.
	if err := open(context.Background(), it.ID+100); err == nil {
		t.Fatal("a job the runner does not have was opened")
	}
}

// A job paused at a spending limit is never opened for the runner's own calls,
// even once the door no longer holds its capped access: it stays paused until
// its person says yes or raises the budget.
func TestTheRunnerDoesNotOpenAJobPausedAtALimit(t *testing.T) {
	door := &fakeDoor{missing: true}
	srv := httptest.NewServer(door)
	t.Cleanup(srv.Close)
	st, it, _ := afStepJob(t)
	_ = st.Update(it.ID, func(it *factory.Item) error {
		it.Repo, it.Starter = "acme/api", "mia"
		it.State, it.QKind, it.Question = factory.StateNeedsYou, factory.QKindSpendCap, "Carry on once the cap is raised, or stop?"
		return nil
	})
	meter := newFactoryMeterClient(func(k string) string {
		return map[string]string{"CODEAF_FACTORY_METER_URL": srv.URL, "CODEAF_FACTORY_RUNNER_MODEL_TOKEN": "cfs_runner-token-0000000000000000"}[k]
	})
	if err := meter.jobOpener(st.Get)(context.Background(), it.ID); err == nil || len(door.grants) != 0 {
		t.Fatalf("opened the paused job: grants %+v, err %v", door.grants, err)
	}
}
