package store

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
)

// An agent's handle is lowercase, unique in the organization and set once.
// Agents kept before handles existed get one from their name, a numeric
// suffix telling apart two with the same name, oldest first.
func TestOrgAgentHandlesAreUniqueAndSetOnce(t *testing.T) {
	st := open(t)
	t0 := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	legacy := `{"ag_b":{"id":"ag_b","name":"Brand Voice","owner":"priya","created_at":"2026-01-02T00:00:00Z","updated_at":"2026-01-02T00:00:00Z"},` +
		`"ag_a":{"id":"ag_a","name":"brand voice!","owner":"lena","created_at":"2026-01-01T00:00:00Z","updated_at":"2026-01-01T00:00:00Z"}}`
	if err := os.WriteFile(filepath.Join(st.root, orgAgentsFile), []byte(legacy), 0o600); err != nil {
		t.Fatal(err)
	}
	read, err := st.OrgAgents()
	if err != nil {
		t.Fatal(err)
	}
	if read["ag_a"].Handle != "brand-voice" || read["ag_b"].Handle != "brand-voice-2" {
		t.Fatalf("backfilled handles = %q, %q", read["ag_a"].Handle, read["ag_b"].Handle)
	}

	added, err := st.EditOrgAgents(func(all factory.OrgAgents) error {
		all["ag_c"] = factory.OrgAgent{ID: "ag_c", Name: "Brand voice", Owner: "santosh", CreatedAt: t0.Add(72 * time.Hour)}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if added["ag_c"].Handle != "brand-voice-3" || added["ag_a"].Handle != "brand-voice" {
		t.Fatalf("new agent's handle = %q (first %q)", added["ag_c"].Handle, added["ag_a"].Handle)
	}

	if _, err := st.EditOrgAgents(func(all factory.OrgAgents) error {
		a := all["ag_c"]
		a.Handle, a.Name = "copy", "Copy"
		all["ag_c"] = a
		return nil
	}); err == nil {
		t.Fatal("a handle changed after it was set")
	}
	if _, err := st.EditOrgAgents(func(all factory.OrgAgents) error {
		all["ag_d"] = factory.OrgAgent{ID: "ag_d", Name: "Other", Handle: "brand-voice", Owner: "santosh"}
		return nil
	}); err == nil {
		t.Fatal("two agents share a handle")
	}
	if _, err := st.EditOrgAgents(func(all factory.OrgAgents) error {
		all["ag_e"] = factory.OrgAgent{ID: "ag_e", Name: "Loud", Handle: "Loud", Owner: "santosh"}
		return nil
	}); err == nil {
		t.Fatal("a handle that is not lowercase was kept")
	}

	kept, err := st.OrgAgents()
	if err != nil {
		t.Fatal(err)
	}
	if len(kept) != 3 || kept["ag_c"].Handle != "brand-voice-3" || kept["ag_c"].Name != "Brand voice" {
		t.Fatalf("a refused edit changed the agents: %+v", kept)
	}

	renamed, err := st.EditOrgAgents(func(all factory.OrgAgents) error {
		a := all["ag_a"]
		a.Name = "Copy desk"
		all["ag_a"] = a
		return nil
	})
	if err != nil || renamed["ag_a"].Handle != "brand-voice" {
		t.Fatalf("renaming changed the handle: %q %v", renamed["ag_a"].Handle, err)
	}
}
