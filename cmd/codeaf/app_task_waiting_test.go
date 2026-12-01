package main

import (
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/session"
)

// A HELD TASK SAYS WHY IT WAITS ON THE WIRE (review of live round 4). The
// engine kept the reason on the task's row and its app read, but the app's
// task list, its detail and task.changed dropped it, so the desk could only
// say queued. Every road now carries it as waiting.
func TestEveryAppTaskRoadCarriesWhyAHeldTaskWaits(t *testing.T) {
	const why = "Waiting for free memory · 900 MiB is free and a task starts with 1536 MiB (task.min_free_mb)"
	changed, ok := appTaskOf("a1", &session.TaskNotice{ID: 4, Title: "tidy", State: session.TaskQueued, Waiting: "machine busy", WaitingWhy: why}, false, "", time.Now())
	if !ok || changed.Waiting != why {
		t.Fatalf("task.changed waiting = %q (ok %v), want %q", changed.Waiting, ok, why)
	}
	listed := appTaskOfView("a1", session.AppTaskView{ID: "4", Title: "tidy", State: "waiting", Waiting: why})
	if listed.Waiting != why {
		t.Fatalf("tasks.list/get waiting = %q, want %q", listed.Waiting, why)
	}
	done, _ := appTaskOf("a1", &session.TaskNotice{ID: 5, Title: "done", State: session.TaskDone, Waiting: "machine busy", WaitingWhy: why}, false, "", time.Now())
	if done.Waiting != "" {
		t.Fatalf("a settled task still says it waits: %q", done.Waiting)
	}
}

// A RETRIED RUN ROW NAMES ITS SUCCESSOR, AND OFFERS RETRY, ALIKE ON EVERY
// ROAD (review of live round 4): task.changed suppressed Retry the saved read
// offered, and the run that took the work on was kept only in the checkpoint.
func TestEveryAppTaskRoadAgreesOnRetryAndTheSuccessor(t *testing.T) {
	changed, _ := appTaskOf("a1", &session.TaskNotice{ID: 4, Title: "tidy", State: session.TaskFailed, Stopped: true, RetriedAs: 9}, false, "", time.Now())
	listed := appTaskOfView("a1", session.AppTaskView{ID: "4", Title: "tidy", State: "stopped", RetriedAs: "9"})
	want := appTaskID("a1", 9)
	if changed.RetriedAs != want || listed.RetriedAs != want {
		t.Fatalf("retried_as: task.changed %q, tasks.list %q; want %q on both", changed.RetriedAs, listed.RetriedAs, want)
	}
	offered, _ := appTaskOf("a1", &session.TaskNotice{ID: 5, Title: "again", State: session.TaskFailed, Retryable: true}, false, "", time.Now())
	if !offered.Retryable || !appTaskOfView("a1", session.AppTaskView{ID: "5", State: "failed", Retryable: true}).Retryable {
		t.Fatal("a row the engine offers Retry on lost it on the wire")
	}
}
