package factory

import (
	"math"
	"time"
)

// RunnerTime is the wall time runners held a job, per machine: from when each
// hold began to when its runner was last heard. A hold is counted once, when
// it ends; one still held is not counted yet. Machine is the runner machine's
// name as it registered, "" when it gave none.
//
// USD is what the priced part of that time cost at the operator's price per
// hour for the machine in force when each hold ended, and PricedSeconds is how
// much of Seconds that covers: a machine priced after some of its time was
// counted carries an amount for the rest only. Both are zero for a machine
// that was never priced. NEVER A GUESS: a later price change rewrites nothing
// already counted.
type RunnerTime struct {
	Machine       string  `json:"machine,omitempty"`
	Seconds       float64 `json:"seconds"`
	PricedSeconds float64 `json:"priced_seconds,omitempty"`
	USD           float64 `json:"usd,omitempty"`
}

// MaxRunnerUSDPerHour is the highest price per hour an operator may set on a
// runner machine.
const MaxRunnerUSDPerHour = 1000

// ValidRunnerUSDPerHour says usd is a price per hour a machine may carry:
// more than zero and at most [MaxRunnerUSDPerHour].
func ValidRunnerUSDPerHour(usd float64) bool {
	return usd > 0 && usd <= MaxRunnerUSDPerHour && !math.IsInf(usd, 0) && !math.IsNaN(usd)
}

// AddRunnerTime counts d of runner time on machine to it, priced at
// usdPerHour when that is a valid price (zero counts the time unpriced). A
// zero or negative span counts nothing.
func AddRunnerTime(it *Item, machine string, d time.Duration, usdPerHour float64) {
	if d <= 0 {
		return
	}
	s := math.Round(d.Seconds())
	add := RunnerTime{Machine: machine, Seconds: s}
	if ValidRunnerUSDPerHour(usdPerHour) {
		add.PricedSeconds = s
		add.USD = math.Round(s/3600*usdPerHour*1e6) / 1e6
	}
	for i := range it.RunnerTime {
		if row := &it.RunnerTime[i]; row.Machine == machine {
			row.Seconds += add.Seconds
			row.PricedSeconds += add.PricedSeconds
			row.USD = math.Round((row.USD+add.USD)*1e6) / 1e6
			return
		}
	}
	it.RunnerTime = append(it.RunnerTime, add)
}
