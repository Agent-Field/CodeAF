package factory

import (
	"math"
	"time"
)

// RunnerTime is the wall time runners held a job, per machine: from when each
// hold began to when its runner was last heard. A hold is counted once, when
// it ends; one still held is not counted yet. Machine is the runner machine's
// name as it registered, "" when it gave none.
type RunnerTime struct {
	Machine string  `json:"machine,omitempty"`
	Seconds float64 `json:"seconds"`
}

// AddRunnerTime counts d of runner time on machine to it. A zero or negative
// span counts nothing.
func AddRunnerTime(it *Item, machine string, d time.Duration) {
	if d <= 0 {
		return
	}
	s := math.Round(d.Seconds())
	for i := range it.RunnerTime {
		if it.RunnerTime[i].Machine == machine {
			it.RunnerTime[i].Seconds += s
			return
		}
	}
	it.RunnerTime = append(it.RunnerTime, RunnerTime{Machine: machine, Seconds: s})
}
