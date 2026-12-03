package main

import (
	"testing"

	"github.com/Agent-Field/codeaf/internal/factory"
)

// THE FACTORY METER BOOKS A JOB ON THE PERSON THE LEDGER DOES. A member reads
// "mine" in three places: the month's ledger, a phone's day and the Factory
// meter. The ledger and the phone ask [factory.SpendPerson]: the person the
// job's latest start was made for, else who started it, then who took it,
// then its assignee. The meter's grant stopped after the first two, so a job a
// rule started for nobody, with no starter and an assignee, was hers on her
// phone and in her ledger and was booked under nobody in the meter.
func TestTheFactoryMeterBooksAJobOnThePersonTheLedgerDoes(t *testing.T) {
	for _, tc := range []struct {
		why  string
		job  factory.Item
		want string
	}{
		{"the latest start's person", factory.Item{ID: 1, Starter: "Sam", Assignee: "priya", StartedBy: &factory.JobStart{By: "Mia", How: factory.StartByHand}}, "mia"},
		{"the starter, when the start names nobody", factory.Item{ID: 2, Starter: "Sam", Assignee: "priya", StartedBy: &factory.JobStart{How: factory.StartByRule}}, "sam"},
		{"the taker, with no starter", factory.Item{ID: 3, Taker: "Abir", Assignee: "priya"}, "abir"},
		{"the assignee, when a rule started it for nobody", factory.Item{ID: 4, Assignee: "Priya", StartedBy: &factory.JobStart{How: factory.StartByRule}}, "priya"},
		{"nobody", factory.Item{ID: 5}, ""},
	} {
		if got := factory.SpendPerson(tc.job); got != tc.want {
			t.Errorf("%s: the ledger's person of job %d = %q, want %q", tc.why, tc.job.ID, got, tc.want)
		}
		if got := factoryMeterGrant(tc.job, "build", "swe-af.build").StartedBy; got != tc.want {
			t.Errorf("%s: the meter books job %d on %q, want %q, the ledger's person", tc.why, tc.job.ID, got, tc.want)
		}
	}
}
