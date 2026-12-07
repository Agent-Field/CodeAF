package tui3

import (
	"testing"

	"github.com/Agent-Field/codeaf/internal/session"
)

// A ROW SERVED UNDER A RESOLVED ID STILL WEARS ITS ROLE WORD. The settings bind
// the floating alias; the ledger names the model the alias resolved to, and the
// page joins by the alias the rows asked for when the served id binds nothing.
func TestASpendRowServedUnderAResolvedIdKeepsTheAliasRole(t *testing.T) {
	lines := []session.UsageLine{{
		Model: "deepseek/deepseek-v4-flash-0731", ModelRequested: "~deepseek/deepseek-v4-flash-latest", Calls: 1, USD: 0.01,
	}}
	models := session.UsageByModel(lines)
	if len(models) != 1 || models[0].Requested != "~deepseek/deepseek-v4-flash-latest" {
		t.Fatalf("models = %+v, want one row keeping the alias", models)
	}
	r := spendReading{}.crewed(spendCrew{role: map[string]string{"deepseek/deepseek-v4-flash-latest": "conversation"}})
	if got := r.modelRole(models[0]); got != "conversation" {
		t.Fatalf("role = %q, want conversation through the alias", got)
	}
}
