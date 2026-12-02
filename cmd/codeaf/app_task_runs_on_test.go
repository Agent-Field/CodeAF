package main

import (
	"testing"

	"github.com/Agent-Field/codeaf/internal/session"
)

// A TASK SAYS WHICH COMPUTER RUNS IT, by name: the computer that took it
// elsewhere, else the paired computer it was placed on, else this one.
func TestATaskSaysWhichComputerRunsIt(t *testing.T) {
	remote := &session.TaskNotice{Computer: "studio", Remote: &session.TaskRemoteRecord{Executor: session.TaskExecutor{Name: "Build box.local"}}}
	if got := appTaskRunsOn(remote); got == nil || got.Name != "Build box" || got.Here {
		t.Fatalf("taken elsewhere: %+v", got)
	}
	if got := appTaskRunsOn(&session.TaskNotice{Computer: "studio"}); got == nil || got.Name != "studio" || got.Here {
		t.Fatalf("placed on a paired computer: %+v", got)
	}
	if got := appTaskRunsOn(&session.TaskNotice{}); got != nil && !got.Here {
		t.Fatalf("here: %+v", got)
	}
}
