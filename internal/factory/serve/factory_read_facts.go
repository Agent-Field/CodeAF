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
	type pipelineSample struct {
		row                  api.PipelinePerformance
		durationMS, spentUSD []float64
	}
	byPipeline := map[pipelineKey]*pipelineSample{}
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
		sample := byPipeline[key]
		if sample == nil {
			sample = &pipelineSample{row: api.PipelinePerformance{Repo: key.repo, Pipeline: key.name, StopsByStep: map[string]int{}}}
			byPipeline[key] = sample
		}
		duration := run.Ended.Sub(run.Started).Milliseconds()
		sample.row.Runs++
		sample.row.DurationMS += duration
		sample.row.SpentUSD += run.Spent
		sample.durationMS = append(sample.durationMS, float64(duration))
		sample.spentUSD = append(sample.spentUSD, run.Spent)
		if it.Failure != nil && it.Failure.Step != "" {
			sample.row.StopsByStep[it.Failure.Step]++
		}
	}
	for _, sample := range byPipeline {
		sample.row.MedianDurationMS = median(sample.durationMS)
		sample.row.MedianSpentUSD = median(sample.spentUSD)
		rows = append(rows, sample.row)
	}
	slices.SortFunc(rows, func(a, b api.PipelinePerformance) int {
		return cmp.Or(cmp.Compare(a.Repo, b.Repo), cmp.Compare(a.Pipeline, b.Pipeline))
	})
	return rows, hasRun
}

// median is called only for non-empty run samples.
func median(values []float64) float64 {
	slices.Sort(values)
	left, right := (len(values)-1)/2, len(values)/2
	return (values[left] + values[right]) / 2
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
