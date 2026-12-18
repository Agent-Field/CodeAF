package factory

import (
	"slices"
	"testing"
)

func TestMissingCheckExitOutlivesReceiptCap(t *testing.T) {
	args := CheckCommand([]string{".venv/bin/python", "-m", "pytest", "-k", "first or second"})
	// The original receipt may be beyond the 12 displayed notes.
	notes := []string{unresolvedCheckPrefix + " " + args + " (in /checkout) · unknown"}
	want := []string{"cd '/checkout' && " + args}
	if got := unmeasuredCommands(notes); !slices.Equal(got, want) {
		t.Fatalf("lost exact obligation: %v", got)
	}
}
