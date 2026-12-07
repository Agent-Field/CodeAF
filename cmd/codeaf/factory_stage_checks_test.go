package main

import (
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/verification"
)

// A step's ended checks are the receipts this conversation run started and
// saw end, with their outcome; a running check and one from before the run
// are not among them.
func TestEndedStageChecksCountTheRunsOwnEndedChecks(t *testing.T) {
	since := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	done := since.Add(time.Minute)
	current := []verification.CurrentCheck{
		{ID: "old", Purpose: "go test", StartedAt: since.Add(-time.Hour), CompletedAt: &done, Outcome: "passed"},
		{ID: "a", Purpose: "go test", StartedAt: since.Add(time.Second), CompletedAt: &done, Outcome: "passed"},
		{ID: "b", Purpose: "go vet", StartedAt: since.Add(2 * time.Second), CompletedAt: &done, Outcome: "failed"},
		{ID: "c", Purpose: "go build", StartedAt: since.Add(3 * time.Second), Outcome: "running"},
	}
	got := endedStageChecks(current, since)
	if got == nil || got.Passed != 1 || got.Failed != 1 || len(got.Checks) != 2 {
		t.Fatalf("ended = %+v, want one passed and one failed", got)
	}
	if got.Checks[0] != (factory.CheckEnd{ID: "a", Purpose: "go test", Outcome: factory.CheckEndedPassed, EndedAt: done}) {
		t.Fatalf("first = %+v", got.Checks[0])
	}
	if endedStageChecks(current[3:], since) != nil {
		t.Fatal("a run with only a running check has ended checks")
	}
}
