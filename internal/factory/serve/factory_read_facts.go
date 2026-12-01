package serve

import (
	"cmp"
	"slices"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
)

func unassignedIntake(it factory.Item) bool {
	if !factory.IsIssueJob(it) || it.State != factory.StateNew || factory.JobState(it) != "backlog" || it.Person() != "" ||
		len(it.SourceAssignees) != 0 || !factory.JobUnworked(it) {
		return false
	}
	if _, _, external := factory.SourceKey(it); external {
		return true
	}
	return it.Num > 0 && (it.Origin == factory.OriginForge || it.Origin == "")
}

func recordedPipelineRuns(items []factory.Item) (rows []api.PipelinePerformance, hasRun bool) {
	type pipelineKey struct{ repo, name string }
	byPipeline := map[pipelineKey]int{}
	for _, it := range items {
		run := it.Stream
		if !factory.IsIssueJob(it) || run == nil || run.Started.IsZero() {
			continue
		}
		hasRun = true
		if it.SelectedPipeline == "" || run.Ended.IsZero() || run.Ended.Before(run.Started) {
			continue
		}
		switch factory.JobState(it) {
		case "running", "queued":
			continue
		}
		key := pipelineKey{factory.RepoOf(it), it.SelectedPipeline}
		i, ok := byPipeline[key]
		if !ok {
			i = len(rows)
			byPipeline[key] = i
			rows = append(rows, api.PipelinePerformance{
				Repo: key.repo, Pipeline: key.name, StopsByStep: map[string]int{},
			})
		}
		row := &rows[i]
		row.Runs++
		row.DurationMS += run.Ended.Sub(run.Started).Milliseconds()
		row.SpentUSD += run.Spent
		if it.Failure != nil && it.Failure.Step != "" {
			row.StopsByStep[it.Failure.Step]++
		}
	}
	slices.SortFunc(rows, func(a, b api.PipelinePerformance) int {
		return cmp.Or(cmp.Compare(a.Repo, b.Repo), cmp.Compare(a.Pipeline, b.Pipeline))
	})
	return rows, hasRun
}

func recordedWeekJobSpend(items []factory.Item, now time.Time) *api.WeekJobSpend {
	year, month, day := now.Date()
	today := time.Date(year, month, day, 0, 0, 0, 0, now.Location())
	monday := today.AddDate(0, 0, -((int(today.Weekday()) + 6) % 7))
	end := today.AddDate(0, 0, 1)
	out := &api.WeekJobSpend{From: monday.Format(time.DateOnly), To: today.Format(time.DateOnly)}
	for _, it := range items {
		if usd, ok := factory.SpentIn(it, monday, end); ok {
			out.TotalUSD += usd
		}
	}
	return out
}
