package main

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/agentfield"
	"github.com/Agent-Field/codeaf/internal/factory/api"
	"github.com/Agent-Field/codeaf/internal/factory/lease"
	factoryrun "github.com/Agent-Field/codeaf/internal/factory/run"
)

type afLostCP struct {
	*afFakeCP
	readErr  error
	status   string
	instance string
}

func (c *afLostCP) ExecutionStatus(context.Context, string) (string, error) {
	return c.status, c.readErr
}
func (c *afLostCP) NodeInstance(context.Context, string) string { return c.instance }

func TestLostAgentFieldBuildEndsItsStep(t *testing.T) {
	appDayProfile(t)
	for _, scenario := range []string{"failed", "cancelled", "unknown", "not_found", "restart", "silent"} {
		t.Run(scenario, func(t *testing.T) {
			st, it, stage := afStepJob(t)
			cp := &afLostCP{afFakeCP: &afFakeCP{tree: afNode("exec-root", "build_issue", "running", "2026-11-08T12:00:00Z", "")}, status: "running", instance: "old"}
			now := time.Now()
			remote := &afRemote{items: st, floor: st, now: func() time.Time { return now }, conn: func() (afClient, string, bool) { return cp, "factory", true }}
			run, err := remote.dispatch(context.Background(), cp, "factory", stage.Target, map[string]any{})
			if err != nil {
				t.Fatal(err)
			}
			run.EndOwed = true
			it.Stream = &factory.Stream{Started: now, Phases: []factory.Phase{{Name: stage.Name, Kind: stage.Kind, State: factory.PhaseRunning, Round: 1}}}
			it.AgentFieldSteps = map[string]*factory.AgentFieldRun{stage.Name: run}
			if err := st.Update(it.ID, func(cur *factory.Item) error { *cur = it; return nil }); err != nil {
				t.Fatal(err)
			}
			_, _ = remote.syncTo(context.Background(), cp, st, it.ID, cp.tree, afPlace{step: stage.Name})
			switch scenario {
			case "not_found":
				cp.readErr = &agentfield.Error{Code: http.StatusNotFound}
			case "restart":
				// The control plane marks an execution its node's restart
				// left behind; the factory reads that mark.
				orphaned := "agent_restart_orphaned: previous instance old is gone"
				cp.tree.StatusReason = &orphaned
			case "silent":
				now = now.Add(afLostAfter + time.Minute)
			default:
				cp.status = scenario
			}
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			defer cancel()
			_, err = remote.Step(ctx, factoryrun.Job{Item: it, Stage: stage})
			if err == nil || errors.Is(err, context.DeadlineExceeded) {
				t.Fatalf("lost build kept running: %v", err)
			}
			got, _ := st.Get(it.ID)
			r := got.AgentFieldSteps[stage.Name]
			if r.Ended.IsZero() || r.EndOwed || r.Status != "failed" {
				t.Fatalf("lost run left live: %+v", r)
			}
			if !strings.Contains(err.Error(), "lost") && scenario != "failed" && scenario != "cancelled" {
				t.Fatalf("unexplained loss: %v", err)
			}
		})
	}
}

func TestStartupReconcilesLostBuildAndReleasesItsLease(t *testing.T) {
	appDayProfile(t)
	for _, state := range []factory.State{factory.StateRunning, factory.StateNew} {
		t.Run(string(state), func(t *testing.T) {
			st, it, stage := afStepJob(t)
			now := time.Now()
			it.Assignee = "sam"
			it.Stream = &factory.Stream{Started: now, Phases: []factory.Phase{{Name: stage.Name, Kind: stage.Kind, State: factory.PhaseRunning, Round: 1}}}
			it.AgentFieldSteps = map[string]*factory.AgentFieldRun{stage.Name: {Target: stage.Target, ExecutionID: "exec-root", RunID: "run-1", Began: now, Status: "running", EndOwed: true}}
			it.State = factory.StateQueued
			if err := st.Update(it.ID, func(cur *factory.Item) error { *cur = it; return nil }); err != nil {
				t.Fatal(err)
			}
			desk, err := lease.Open(st, lease.Options{})
			if err != nil {
				t.Fatal(err)
			}
			held, err := desk.Pull(lease.Worker{ID: "old-runner", Handle: "sam"})
			if err != nil {
				t.Fatal(err)
			}
			if state == factory.StateNew {
				if err := st.Update(it.ID, func(it *factory.Item) error { it.State = factory.StateNew; return nil }); err != nil {
					t.Fatal(err)
				}
			}
			cp := &afLostCP{afFakeCP: &afFakeCP{tree: afNode("exec-root", "build_issue", "running", "2026-11-08T12:00:00Z", "")}, readErr: &agentfield.Error{Code: http.StatusNotFound}}
			remote := &afRemote{items: st, floor: st, conn: func() (afClient, string, bool) { return cp, "factory", true }}
			if err := remote.Reconcile(context.Background()); err != nil {
				t.Fatal(err)
			}
			got, err := st.Get(it.ID)
			if err != nil {
				t.Fatal(err)
			}
			if got.AgentFieldSteps[stage.Name].Ended.IsZero() || got.Stream.Phases[0].State != factory.PhaseFailed || got.Failure == nil || factory.JobState(got) != "needs_you" {
				t.Fatalf("lost build remains unended: %+v", got)
			}
			if live, err := desk.HasLiveHold(it.ID); err != nil || live {
				t.Fatalf("lost build holds slot: live=%v err=%v", live, err)
			}
			if err := desk.Apply(held.ID, held.Worker, false, false, func(it *factory.Item) error { it.State = factory.StateRunning; return nil }); err == nil {
				t.Fatal("old runner revived lost build")
			}
			retry, _ := st.Get(it.ID)
			if err := factoryrun.StepControl(&retry, stage.Name, true, "", time.Now()); err != nil {
				t.Fatalf("normal Try again is unavailable: %v", err)
			}
			if err := remote.Reconcile(context.Background()); err != nil {
				t.Fatal(err)
			}
			after, _ := st.Get(it.ID)
			if len(after.Stream.Log) != len(got.Stream.Log) {
				t.Fatal("startup reconciliation repeated the loss line")
			}
		})
	}
}

func TestAgentFieldLossDoesNotMistakeProgressOrApprovalForSilence(t *testing.T) {
	appDayProfile(t)
	st, it, stage := afStepJob(t)
	cp := &afLostCP{afFakeCP: &afFakeCP{tree: afNode("exec-root", "build_issue", "running", "2026-11-08T12:00:00Z", "")}, status: "running"}
	now := time.Now()
	remote := &afRemote{items: st, now: func() time.Time { return now }}
	quiet := now.Add(-afLostAfter - time.Hour)
	run := factory.AgentFieldRun{Target: stage.Target, ExecutionID: "exec-root", RunID: "run-1", Began: quiet, ProgressAt: quiet, ProgressKey: remote.progressKey(cp.tree), NodeInstance: "old"}
	for _, scenario := range []string{"approval", "changed_tree", "transient_error", "recent_progress", "recent_note", "closing", "long_quiet_call", "other_instance", "unreadable_tree", "rejected"} {
		t.Run(scenario, func(t *testing.T) {
			observed := run
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			tree := cp.tree
			var treeErr error
			cp.readErr = nil
			cp.notes = nil
			cp.status, cp.instance = "running", "old"
			switch scenario {
			case "closing":
				cancel()
			case "approval":
				observed.Waiting = &factory.AgentFieldWait{Execution: "exec-root"}
			case "changed_tree":
				tree.Children = []agentfield.TreeNode{afNode("new", "write", "running", "2026-11-08T12:01:00Z", "")}
			case "transient_error":
				cp.readErr = errors.New("connection reset")
				observed.ProgressAt = now
			case "recent_progress":
				observed.ProgressAt = now.Add(-time.Minute)
			case "recent_note":
				cp.notes = map[string][]agentfield.Note{"exec-root": {{Message: "Checking the build", Timestamp: now.Add(-time.Minute)}}}
			case "long_quiet_call":
				// One long coder call: no new line for well over half an hour.
				observed.ProgressAt = now.Add(-90 * time.Minute)
			case "other_instance":
				// A node with several instances, or one draining for a
				// redeploy, reports another instance than the one running this
				// build; the build itself is still running.
				cp.instance = "new"
				observed.ProgressAt = now.Add(-45 * time.Minute)
			case "unreadable_tree":
				// The control plane cannot be read: no evidence of loss, however
				// long ago the last progress was.
				treeErr = errors.New("connection refused")
			case "rejected":
				// A person's Reject: the control plane says cancelled before the
				// tree shows its end.
				observed.Decisions = []factory.AgentFieldDecision{{Execution: "exec-root", Decision: factory.AgentFieldRejected}}
				observed.ProgressAt = now
				cp.status = "cancelled"
			}
			if words := remote.lostRun(ctx, cp, observed, tree, treeErr); words != "" {
				t.Fatal(words)
			}
		})
	}
	cp.notes = nil
	elapsed := int64(time.Hour.Milliseconds())
	tree := cp.tree
	tree.DurationMS = &elapsed
	if words := remote.lostRun(context.Background(), cp, run, tree, nil); words == "" {
		t.Fatal("elapsed time kept an orphaned execution alive")
	}
	_ = it
}

func TestLostBuildFailsTheRunnerAndSettlesItsBudget(t *testing.T) {
	appDayProfile(t)
	st, it, stage := afStepJob(t)
	if err := st.Update(it.ID, func(it *factory.Item) error { it.State = factory.StateNew; it.Tier = factory.TierOwner; return nil }); err != nil {
		t.Fatal(err)
	}
	cp := &afLostCP{afFakeCP: &afFakeCP{tree: afNode("exec-root", "build_issue", "running", "2026-11-08T12:00:00Z", "")}, status: "unknown"}
	door := &fakeDoor{state: api.FactoryModelGrantState{Job: it.ID, State: api.FactoryGrantOpen, NodeSpentUSD: 0.56}}
	meter := &factoryMeterClient{base: "http://meter.test", token: "fixture", client: &http.Client{Transport: roundTripper(func(req *http.Request) (*http.Response, error) {
		rec := httptest.NewRecorder()
		door.ServeHTTP(rec, req)
		return rec.Result(), nil
	})}}
	remote := &afRemote{items: st, floor: st, meter: meter, conn: func() (afClient, string, bool) { return cp, "factory", true }}
	runner := factoryrun.New(factoryrun.Options{Store: st, Benches: 1, Exec: map[factory.StageKind]factoryrun.Executor{factory.StageAgentField: factoryrun.ExecutorFunc(remote.Step)}})
	t.Cleanup(func() { _ = runner.Stop(it.ID) })
	if err := runner.Launch(it.ID); err != nil {
		t.Fatal(err)
	}
	got := afUntil(t, st, it.ID, "lost build settled", func(it factory.Item) bool { return it.Failure != nil && !runner.Running(it.ID) })
	if got.Stream.Phases[0].State != factory.PhaseFailed || got.Failure.Step != stage.Name || got.NodeSpent != 0.56 {
		t.Fatalf("lost build not failed and booked: %+v", got)
	}
	losses := 0
	for _, line := range got.Stream.Log {
		if strings.Contains(line.Text, "SWE-AF build was lost") {
			losses++
		}
	}
	if losses != 1 {
		t.Fatalf("want one plain loss line, got %+v", got.Stream.Log)
	}
	door.mu.Lock()
	defer door.mu.Unlock()
	if len(door.deleted) != 1 {
		t.Fatalf("model grant held: %+v", door.deleted)
	}
	if err := factoryrun.StepControl(&got, stage.Name, true, "", time.Now()); err != nil {
		t.Fatalf("Try again refused: %v", err)
	}
}
