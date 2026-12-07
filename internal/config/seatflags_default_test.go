package config

import (
	"testing"

	"github.com/Agent-Field/codeaf/internal/crewroute"
)

// A task whose every seat is named on the command line runs on those models,
// whatever the workspace default is: an unreachable default refuses only a
// seat that would sit on it.
func TestEverySeatNamedRunsWhenTheWorkspaceDefaultCannot(t *testing.T) {
	for _, name := range []string{APIKeyEnv, "OPENAI_API_KEY", ModelEnv, PlanModelEnv, CheckModelEnv, "CODEAF_BASE_URL"} {
		t.Setenv(name, "")
	}
	dir := t.TempDir()
	seats, err := ResolveSeats(dir, SeatFlags{Model: "test/model", PlanModel: "test/model", CheckModel: "test/model"},
		CrewAsk{Task: crewroute.Task{Text: "write the release note"}})
	if err != nil {
		t.Fatalf("every seat was named and the task was refused: %v", err)
	}
	for _, seat := range []Seat{seats.Work, seats.Plan, seats.Check} {
		if seat.Model != "test/model" || seat.Source != SeatFlag {
			t.Errorf("%s = %q from %q, want test/model from the flag", seat.Role, seat.Model, seat.Source)
		}
	}
}
