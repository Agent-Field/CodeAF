package appwire

import (
	"encoding/json"
	"strings"
	"testing"
)

// An agent row names the project its conversation is marked as, and an
// unmarked one says nothing.
func TestAgentRowCarriesWorkstream(t *testing.T) {
	raw, _ := json.Marshal(Agent{ID: "a", Title: "t", State: StateIdle, Workstream: "ws-1"})
	if !strings.Contains(string(raw), `"workstream":"ws-1"`) {
		t.Fatalf("row = %s", raw)
	}
	raw, _ = json.Marshal(Agent{ID: "b", Title: "t", State: StateIdle})
	if strings.Contains(string(raw), `"workstream"`) {
		t.Fatalf("an unmarked row named a workstream: %s", raw)
	}
}
