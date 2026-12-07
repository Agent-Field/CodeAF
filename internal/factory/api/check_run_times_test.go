package api

import (
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
)

// A reader's job carries each check's forge times, absent when the forge gave
// none; a worker's report leaves them off, so a strict older factory still
// reads it, and the factory reads them again from the forge itself.
func TestAJobsPRCheckRunsCarryTheirForgeTimesToReadersOnly(t *testing.T) {
	start := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	end := start.Add(72 * time.Second)
	pr := &factory.PullRequest{Number: 7, URL: "u", State: factory.PROpen, CheckRuns: []factory.CheckRun{
		{Name: "build", State: "success", StartedAt: start, CompletedAt: end},
		{Name: "lint", State: "in_progress", StartedAt: start},
		{Source: "status", Name: "ci/legacy", State: "success"},
	}}
	j := FromItem(factory.Item{ID: 1, Repo: "o/r", Num: 3, Kind: factory.KindIssue, PullRequest: pr})
	runs := j.PR.CheckRuns
	if runs[0].StartedAt == nil || runs[0].CompletedAt == nil || runs[0].CompletedAt.Sub(*runs[0].StartedAt) != 72*time.Second {
		t.Fatalf("a finished check's times are %+v", runs[0])
	}
	if runs[1].StartedAt == nil || runs[1].CompletedAt != nil {
		t.Fatalf("an unfinished check's times are %+v, want a start and no finish", runs[1])
	}
	if runs[2].StartedAt != nil || runs[2].CompletedAt != nil {
		t.Fatalf("a status the forge gave no times carries %+v", runs[2])
	}
	if back := ToItem(j).PullRequest.CheckRuns[0]; !back.StartedAt.Equal(start) || !back.CompletedAt.Equal(end) {
		t.Fatalf("the times did not survive a round trip: %+v", back)
	}
	report := FromRunReport(factory.RunReport{PR: pr, Merge: &factory.MergeReport{State: "merged", PR: pr}}, ReportAdmits{RoundCostTables: true, FailureSummaries: true, SentBackBy: true})
	for _, c := range append(report.PR.CheckRuns, report.Merge.PR.CheckRuns...) {
		if c.StartedAt != nil || c.CompletedAt != nil {
			t.Fatalf("a worker's report sent check times %+v", c)
		}
	}
	if pr.CheckRuns[0].StartedAt.IsZero() {
		t.Fatal("building the report changed the runner's own pull request")
	}
}
