package run

import (
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
)

// EACH TRY OF A CHECK KEEPS ITS OWN TEST COUNTS: the round line a result is
// folded into carries the counts that try's command reported, a later copy of
// the same try that does not say them keeps them, the job's steps carry them
// per round, and a worker's report leaves them off (the factory counts them
// from the result it folds).
func TestEachTryOfACheckKeepsItsOwnTestCounts(t *testing.T) {
	now := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	check := factory.Stage{Name: "test", Kind: factory.StageCheck}
	it := &factory.Item{Stages: []factory.Stage{check}, Stream: &factory.Stream{Phases: []factory.Phase{{Name: "test", Kind: factory.StageCheck, State: factory.PhaseRunning, Round: 1}}}}
	foldResult(it, check, 0, factory.StageResult{Done: false, Chat: "c1", Tests: &factory.TestCounts{Command: "go test ./...", Passed: 160, Failed: 2}}, now)
	it.Stream.Phases[0].Round = 2
	foldResult(it, check, 0, factory.StageResult{Done: true, Chat: "c2", Tests: &factory.TestCounts{Command: "go test ./...", Passed: 162}}, now.Add(time.Minute))
	rounds := it.Stream.Phases[0].Rounds
	if len(rounds) != 2 || rounds[0].Tests == nil || rounds[0].Tests.Failed != 2 || rounds[1].Tests == nil || rounds[1].Tests.Passed != 162 {
		t.Fatalf("rounds = %+v", rounds)
	}
	factory.NoteRound(&it.Stream.Phases[0], factory.RoundLinesMost, factory.RoundLine{Round: 1, Chat: "c1", At: now})
	if got := it.Stream.Phases[0].Rounds[0].Tests; got == nil || got.Failed != 2 {
		t.Fatalf("a later copy of the try lost its counts: %+v", got)
	}
	job := api.FromItem(*it)
	if len(job.Steps) != 1 || len(job.Steps[0].Rounds) != 2 || job.Steps[0].Rounds[0].Tests == nil || job.Steps[0].Rounds[0].Tests.Passed != 160 {
		t.Fatalf("job steps = %+v", job.Steps)
	}
	report := api.FromRunReport(factory.RunReport{Stages: []factory.StageReport{{Name: "test", Round: 2, Rounds: it.Stream.Phases[0].Rounds}}}, api.ReportAdmits{SentBackBy: true, StepCopies: true})
	for _, s := range report.Steps {
		for _, r := range s.Rounds {
			if r.Tests != nil {
				t.Fatalf("a worker's report carried a try's counts: %+v", r)
			}
		}
	}
}
