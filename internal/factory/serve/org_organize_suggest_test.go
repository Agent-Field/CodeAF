package serve

import (
	"testing"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
)

// A PROPOSAL IS KEPT ONLY WHEN IT NAMES AN ITEM AND A PROJECT THE PASS WAS
// GIVEN, once per item: a model cannot invent a destination or move
// something it was not shown.
func TestProposedMovesKeepOnlyGivenItemsAndProjects(t *testing.T) {
	in := organizeInput{
		items:    []api.OrganizeSuggestion{{Kind: "chat", ID: "c1", Name: "Pricing chat"}, {Kind: "file", ID: "f1", Name: "notes.md"}},
		projects: []factory.OrgWorkstream{{ID: "ws_billing", Name: "Billing v2"}},
	}
	text := "Here you go:\n" + `[{"id":"c1","to":"ws_billing","why":"pricing"},{"id":"c1","to":"ws_billing"},{"id":"f1","to":"ws_secret"},{"id":"x9","to":"ws_billing"}]`
	got := organizeSuggestionsFrom(text, in)
	if len(got) != 1 || got[0].ID != "c1" || got[0].Kind != "chat" || got[0].To != "ws_billing" || got[0].ToName != "Billing v2" {
		t.Fatalf("proposals = %+v", got)
	}
}
