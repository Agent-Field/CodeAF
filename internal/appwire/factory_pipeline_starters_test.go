package appwire

import (
	"encoding/json"
	"testing"
)

// The starters each carry the add_pipeline edit that adds them.
func TestPipelineStartersCarryTheirAddEdit(t *testing.T) {
	got := pipelineStarters()
	if len(got.Starters) != 3 {
		t.Fatalf("starters = %+v", got)
	}
	raw, _ := json.Marshal(got.Starters[0])
	var wire map[string]any
	_ = json.Unmarshal(raw, &wire)
	edit, _ := wire["edit"].(map[string]any)
	if wire["name"] != "bugfix" || edit["op"] != "add_pipeline" || edit["name"] != "bugfix" || len(edit["steps"].([]any)) != 5 {
		t.Fatalf("bugfix on the wire = %s", raw)
	}
}
