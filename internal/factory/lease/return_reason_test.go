package lease_test

import (
	"strings"
	"testing"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/lease"
	"github.com/Agent-Field/codeaf/internal/factory/run"
)

func TestStartedJobReturnPathsWriteAReason(t *testing.T) {
	for _, path := range []string{"hand_back", "expired_remote_lease", "expired_native_lease", "stop", "stop_step", "budget", "unassign", "decline_start"} {
		t.Run(path, func(t *testing.T) {
			f := setup(t)
			it := factory.Item{Assignee: "sam", State: factory.StateQueued, Cap: 1, Stages: []factory.Stage{{Name: "build", Kind: factory.StageAgentField, On: true}}, Stream: &factory.Stream{Phases: []factory.Phase{{Name: "build", State: factory.PhaseRunning, Round: 1}}}}
			if path == "expired_remote_lease" {
				it = liveRemoteJob(false)
				it.Assignee = "sam"
				it.State = factory.StateQueued
			}
			saved := f.add(t, it)
			held, err := f.desk.Pull(worker("runner", "sam"))
			if err != nil {
				t.Fatal(err)
			}
			doors := lease.NewDoors(f.desk)
			switch path {
			case "hand_back":
				err = f.desk.HandBack(held.ID, held.Worker)
			case "expired_remote_lease", "expired_native_lease":
				f.now = held.ExpiresAt
				_, err = f.desk.Expire()
			case "stop":
				err = doors.Stop(saved.ID)
			case "stop_step":
				err = doors.StepControl(saved.ID, "build", false, "")
			case "budget":
				err = f.store.Update(saved.ID, func(it *factory.Item) error { return run.StopAtBudget(it, f.now) })
			case "unassign":
				err = f.desk.UnassignPerson("sam")
			case "decline_start":
				err = f.store.Update(saved.ID, func(it *factory.Item) error {
					it.State = factory.StateNeedsYou
					it.QKind = factory.QKindAskFirst
					return run.DeclineAskFirst(it, "not now")
				})
			}
			if err != nil {
				t.Fatal(err)
			}
			got, err := f.store.Get(saved.ID)
			if err != nil {
				t.Fatal(err)
			}
			if got.Stream == nil || len(got.Stream.Log) == 0 || strings.TrimSpace(got.Stream.Log[len(got.Stream.Log)-1].Text) == "" {
				t.Fatalf("%s returned without a reason in its log", path)
			}
		})
	}
}

func TestLeaseExpiryBeforeFirstReportDoesNotInventARun(t *testing.T) {
	f := setup(t)
	job := f.add(t, factory.Item{Assignee: "sam"})
	held, err := f.desk.Pull(worker("runner", "sam"))
	if err != nil {
		t.Fatal(err)
	}
	f.now = held.ExpiresAt
	if _, err := f.desk.Expire(); err != nil {
		t.Fatal(err)
	}
	got, err := f.store.Get(job.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Stream != nil {
		t.Fatal("expiry before the first report must not create a run stream")
	}
	if got.State != factory.StateNeedsYou || got.Question != "Runner went offline mid-step" || got.Failure == nil || got.Failure.Code != factory.CodeMachineLost {
		t.Fatalf("expiry must retain its explanation: state=%s question=%q has_failure=%t", got.State, got.Question, got.Failure != nil)
	}
}

func TestLegacyBacklogBuildIsTakenForReconciliation(t *testing.T) {
	f := setup(t)
	job := liveRemoteJob(false)
	job.State = factory.StateNew
	job.Assignee = "sam"
	saved := f.add(t, job)
	held, err := f.desk.Pull(worker("new-runner", "sam"))
	if err != nil || held.Job != saved.ID || held.ThreadOnly {
		t.Fatalf("legacy build left unread in Backlog: hold=%+v err=%v", held, err)
	}
}

// A live remote run recorded on the job alone (no step, no stream yet) whose
// lease expires is queued again with its line, not a panic inside the store.
func TestLeaseExpiryOfALiveRemoteRunWithoutAStream(t *testing.T) {
	f := setup(t)
	it := liveRemoteJob(false)
	it.AgentField, it.AgentFieldSteps, it.Stream = it.AgentFieldSteps["build"], nil, nil
	saved := f.add(t, it)
	held, err := f.desk.Pull(worker("runner", "sam"))
	if err != nil {
		t.Fatal(err)
	}
	f.now = held.ExpiresAt
	if _, err := f.desk.Expire(); err != nil {
		t.Fatal(err)
	}
	got, err := f.store.Get(saved.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Stream == nil || len(got.Stream.Log) == 0 || !strings.Contains(got.Stream.Log[len(got.Stream.Log)-1].Text, "runner went offline") {
		t.Fatalf("expired live run left no line: state=%s stream=%+v", got.State, got.Stream)
	}
}
