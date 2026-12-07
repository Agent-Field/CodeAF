package serve

import (
	"cmp"
	"encoding/json"
	"maps"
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

func recordedPipelineRuns(items []factory.Item) (rows []api.PipelinePerformance, hasRun, truncated bool) {
	type pipelineKey struct{ repo, name string }
	type pipelineSample struct {
		row                           api.PipelinePerformance
		durationMS, spentUSD, proofMS []float64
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
		switch it.State {
		case factory.StateRunning, factory.StateQueued:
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
		if pr := it.PullRequest; pr != nil && pr.State == factory.PRMerged {
			sample.row.Merged++
		}
		if took, ok := proofTook(run); ok {
			sample.row.Proved++
			sample.proofMS = append(sample.proofMS, float64(took.Milliseconds()))
		}
	}
	for _, sample := range byPipeline {
		sample.row.MedianDurationMS = median(sample.durationMS)
		sample.row.MedianSpentUSD = median(sample.spentUSD)
		if len(sample.proofMS) > 0 {
			sample.row.MedianProofMS = median(sample.proofMS)
		}
		rows = append(rows, sample.row)
	}
	slices.SortFunc(rows, func(a, b api.PipelinePerformance) int {
		return cmp.Or(cmp.Compare(a.Repo, b.Repo), cmp.Compare(a.Pipeline, b.Pipeline))
	})
	const maxPipelines = 128
	const maxPerformanceBytes = 128 << 10
	if len(rows) > maxPipelines {
		rows, truncated = rows[:maxPipelines], true
	}
	bytes := 2 // array brackets
	for i := range rows {
		row := &rows[i]
		if len(row.StopsByStep) > factory.StageMost {
			keys := slices.Collect(maps.Keys(row.StopsByStep))
			slices.SortFunc(keys, func(a, b string) int {
				return cmp.Or(cmp.Compare(row.StopsByStep[b], row.StopsByStep[a]), cmp.Compare(a, b))
			})
			for _, step := range keys[factory.StageMost:] {
				delete(row.StopsByStep, step)
			}
			truncated = true
		}
		raw, err := json.Marshal(row)
		if err != nil || bytes+len(raw)+1 > maxPerformanceBytes {
			return rows[:i], hasRun, true
		}
		bytes += len(raw) + 1
	}
	return rows, hasRun, truncated
}

// proofTook is how long a run's finished proof step took in its last round.
func proofTook(run *factory.Stream) (time.Duration, bool) {
	for _, ph := range run.Phases {
		if ph.Name == factory.ProofName && ph.State == factory.PhaseDone && !ph.Started.IsZero() && !ph.At.Before(ph.Started) {
			return ph.At.Sub(ph.Started), true
		}
	}
	return 0, false
}

// median is called only for non-empty run samples.
func median(values []float64) float64 {
	slices.Sort(values)
	left, right := (len(values)-1)/2, len(values)/2
	return (values[left] + values[right]) / 2
}

func recordedWeekJobSpend(items []factory.Item, now time.Time) *api.WeekJobSpend {
	year, month, day := now.Date()
	// Use UTC as a calendar for local date labels, as the Morning brief
	// does for yesterday. Local midnight may belong to the prior date.
	today := time.Date(year, month, day, 0, 0, 0, 0, time.UTC)
	monday := today.AddDate(0, 0, -((int(today.Weekday()) + 6) % 7))
	out := &api.WeekJobSpend{From: monday.Format(time.DateOnly), To: today.Format(time.DateOnly)}
	for _, it := range items {
		at := factory.SpentAt(it)
		if at.IsZero() {
			continue
		}
		year, month, day := at.In(now.Location()).Date()
		placed := time.Date(year, month, day, 0, 0, 0, 0, time.UTC)
		if !placed.Before(monday) && !placed.After(today) {
			usd := factory.JobLifetimeSpent(it) + it.SpentCleared
			if usd > 0 {
				out.TotalUSD += usd
			}
		}
	}
	return out
}

// queueFrame preserves the established reply if optional facts would push it
// over the Desk transport limit. The trailing newline also occupies a byte.
func queueFrame(q api.Queue) []byte {
	raw, _ := json.Marshal(q)
	if len(raw) < api.QueueReadMaxBytes {
		return raw
	}
	if len(q.PipelinePerformance) > 0 {
		q.PipelinePerformance = nil
		q.PipelinePerformanceTruncated = true
		raw, _ = json.Marshal(q)
		if len(raw) < api.QueueReadMaxBytes {
			return raw
		}
	}
	for i := range q.Jobs {
		job := &q.Jobs[i]
		job.QueuePosition, job.UnassignedIntake, job.RouteRefusal = 0, false, ""
	}
	raw, _ = json.Marshal(q)
	if len(raw) < api.QueueReadMaxBytes {
		return raw
	}
	q.PipelinePerformanceTruncated = false
	q.WeekJobSpend, q.HasRecordedRuns, q.SetupClaim = nil, false, nil
	if q.Desk != nil {
		for i := range q.Desk.Sources {
			q.Desk.Sources[i].Tried = time.Time{}
		}
	}
	raw, _ = json.Marshal(q)
	return raw
}
