package factory

import "time"

// SpendAlert is one repository's spend reaching its alert share
// ([Spending.RepoDailyAlertPct]) on one UTC day: when the factory noticed,
// what had been spent that day, the cap and the share.
type SpendAlert struct {
	Repo     string    `json:"repo"`
	Day      string    `json:"day"` // 2006-01-02, UTC
	At       time.Time `json:"at"`
	SpentUSD float64   `json:"spent_usd"`
	CapUSD   float64   `json:"cap_usd"`
	Pct      int       `json:"pct"`
}
