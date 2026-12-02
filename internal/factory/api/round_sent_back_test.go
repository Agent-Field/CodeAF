package api

import (
	"testing"

	"github.com/Agent-Field/codeaf/internal/factory"
)

// sent_back_by crosses to a factory that admits it, and is left off for one
// that did not: an older factory reads a worker's report strictly and would
// refuse the whole report for a field it does not know.
func TestARoundsSentBackByCrossesOnlyToAFactoryThatAdmitsIt(t *testing.T) {
	report := factory.RunReport{Stages: []factory.StageReport{{Name: "build", Round: 2,
		Rounds: []factory.RoundLine{{Round: 1, Chat: "c1", SentBackBy: "test"}}}}}
	old := FromRunReport(report)
	if got := old.Steps[0].Rounds[0].SentBackBy; got != "" {
		t.Fatalf("a factory that did not admit sent_back_by was sent %q", got)
	}
	admitted := FromRunReport(report, ReportAdmits{SentBackBy: true})
	if got := admitted.Steps[0].Rounds[0].SentBackBy; got != "test" {
		t.Fatalf("an admitting factory was sent sent_back_by %q, want test", got)
	}
	back := ToWorkerReport(admitted)
	if got := back.Stages[0].Rounds[0].SentBackBy; got != "test" {
		t.Fatalf("the factory read sent_back_by back as %q, want test", got)
	}
	if got := roundsWire(back.Stages[0].Rounds)[0].SentBackBy; got != "test" {
		t.Fatalf("a reader's job carries sent_back_by %q, want test", got)
	}
}
