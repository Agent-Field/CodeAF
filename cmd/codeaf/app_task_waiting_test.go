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
