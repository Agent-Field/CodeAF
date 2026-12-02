package serve

import (
	"cmp"
	"slices"
	"strings"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
)

// afiForecasts gives each running item a finish and a first-ask forecast read
// off recorded history, and lists the ranged asks as LikelyNext. A run that
// was resumed, answered or is still queued has no comparable start and gets
// neither; nothing here runs a model or invents a time.
func (h *Handler) afiForecasts(out *api.AfiGlance, tasks []factory.WorkstreamTask, leases taskLeaseLookup) error {
	byKey := map[[2]string]factory.WorkstreamTask{}
	for _, t := range tasks {
		byKey[[2]string{t.WS, t.ID}] = t
	}
	now := h.clock()
	history := h.config.Store.TaskTimingHistory()
	for i := range out.Running {
		item := &out.Running[i]
		task, ok := byKey[[2]string{item.Workstream, item.ID}]
		if !ok {
			continue
		}
		run, found, err := leases(task.WS, task.ID)
		if err != nil {
			return err
		}
		if !found || run.Queued || run.Answered || run.Resumes != 0 {
			continue
		}
		started, err := time.Parse(time.RFC3339Nano, run.Started)
		if err != nil || started.After(now) {
			continue
		}
		done, err := history.Run(task)
		if err != nil {
			return err
		}
		item.DoneBy = api.ForecastOf("run_timings", started, now, done)
		if task.DoneBy.Kind == factory.TaskByAfi && len(factory.OpenAsks(task)) == 0 && len(task.Asks) == 0 {
			asks, err := history.Ask(task)
			if err != nil {
				return err
			}
			item.AsksBy = api.ForecastOf("ask_timings", started, now, asks)
		}
	}
	out.LikelyNext = likelyNext(out.Running)
	return nil
}

// likelyNext is the running items whose first ask has a range, soonest first.
func likelyNext(running []api.AfiGlanceTask) []api.AfiGlanceTask {
	var out []api.AfiGlanceTask
	for _, item := range running {
		if item.AsksBy != nil && item.AsksBy.Earliest != "" {
			out = append(out, item)
		}
	}
	slices.SortFunc(out, func(a, b api.AfiGlanceTask) int {
		return cmp.Or(strings.Compare(a.AsksBy.Earliest, b.AsksBy.Earliest), strings.Compare(a.ID, b.ID))
	})
	return out
}
