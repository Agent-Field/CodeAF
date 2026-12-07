package main

import (
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory/jira"
	"github.com/Agent-Field/codeaf/internal/factory/store"
)

// A Jira source's status lists the tickets the factory refused before they
// became jobs (Design 2 F06), newest first, each with its key, title, reason
// and time; a status with none sends none.
func TestJiraStatusCarriesTheRefusedTickets(t *testing.T) {
	at := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	st := jira.Status{Connected: true, Health: jira.Health{Refused: []store.SourceRefusal{{At: at, ID: "OPS-9", Title: "Restart stuck export workers", Why: "priority must be p0, p1, p2 or p3"}}}}
	out := jiraWireStatus("f1", st)
	if len(out.Refused) != 1 {
		t.Fatalf("refused = %+v, want one", out.Refused)
	}
	got := out.Refused[0]
	if !got.At.Equal(at) || got.ID != "OPS-9" || got.Title != "Restart stuck export workers" || got.Why != "priority must be p0, p1, p2 or p3" {
		t.Fatalf("refused = %+v", got)
	}
	if out := jiraWireStatus("f1", jira.Status{Connected: true}); out.Refused != nil {
		t.Fatalf("refused = %+v, want none", out.Refused)
	}
}
