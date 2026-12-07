package serve

import (
	"github.com/Agent-Field/codeaf/internal/factory"
)

// afiOrderPauseRunsMost bounds the "Pause after N runs" preference.
const afiOrderPauseRunsMost = 100

// afiOrderFailedStreak counts how many of an order's newest finished runs, in
// a row, failed or were turned down. A run failed when its task failed or
// never reported back; it was turned down when its owner answered its Ask
// "Not right". A run that finished, was skipped, was stopped for another
// reason or was interrupted ends the streak, and a run still waiting or
// working is not counted either way.
func afiOrderFailedStreak(tasks []factory.WorkstreamTask, orderID string) int {
	runs := map[int64]factory.WorkstreamTask{}
	var newest int64
	for _, task := range tasks {
		if task.CameFrom.Kind != factory.TaskByOrder || task.CameFrom.OrderID != orderID {
			continue
		}
		runs[task.CameFrom.Run] = task
		newest = max(newest, task.CameFrom.Run)
	}
	streak := 0
	for n := newest; n > 0; n-- {
		task, ok := runs[n]
		if !ok {
			continue
		}
		switch {
		case task.State == factory.TaskUpNext || task.State == factory.TaskRunning || task.State == factory.TaskNeeds:
			continue
		case task.State == factory.TaskFailed || task.State == factory.TaskNoReport:
			streak++
		case task.State == factory.TaskStopped && task.StateReason == orderNotRight:
			streak++
		default:
			return streak
		}
	}
	return streak
}

// afiOrderPaused says an order Afi wrote has reached its author's "Pause after
// N runs": the author's preference in the order's workstream is set and the
// order's newest N finished runs failed or were turned down in a row. Only
// orders Afi wrote follow it, as only they follow the author's promotion runs.
func (h *Handler) afiOrderPaused(o factory.WorkstreamOrder) (bool, error) {
	if o.WordsBy != factory.TaskByAfi {
		return false, nil
	}
	prefs, err := h.readAfiPreferences(o.WS, o.CreatedBy.ID)
	if err != nil || prefs.PauseAfterRuns <= 0 {
		return false, err
	}
	tasks, err := h.config.Store.WorkstreamTasks(o.WS)
	if err != nil {
		return false, err
	}
	return afiOrderFailedStreak(tasks, o.ID) >= prefs.PauseAfterRuns, nil
}
