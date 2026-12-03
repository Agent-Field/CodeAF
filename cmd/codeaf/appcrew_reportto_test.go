package main

import (
	"testing"
	"time"

	teamstore "github.com/Agent-Field/codeaf/internal/teams"
)

// A CREW SAYS WHERE ITS REPORT GOES: a closing report is a decision on the
// person, so it lands in the person's inbox; once a report closed the crew,
// the destination names that report.
func TestAppCrewSaysItsReportGoesToThePersonsInbox(t *testing.T) {
	backend, _, _, id := crewBackend(t)
	crew, err := backend.CrewGet(id)
	if err != nil {
		t.Fatal(err)
	}
	if to := crew.ReportTo; to == nil || to.Kind != "inbox" || to.Name != "you" || to.ID != "" {
		t.Fatalf("an open crew's report destination = %+v", to)
	}
	if err := teamstore.Update(backend.profileDir, func(f *teamstore.File) error {
		return f.Disband(id, time.Now(), "pkt-report")
	}); err != nil {
		t.Fatal(err)
	}
	crew, err = backend.CrewGet(id)
	if err != nil {
		t.Fatal(err)
	}
	if to := crew.ReportTo; to == nil || to.Kind != "inbox" || to.ID != "pkt-report" {
		t.Fatalf("a closed crew's report destination = %+v", to)
	}
}
