package api

// ScopeLimitPut replaces the cap for the given UTC month. Null clears the cap.
type ScopeLimitPut struct {
	Month           string   `json:"month"`
	LimitUSD        *float64 `json:"limit_usd"`
	AlertThresholds *[]int   `json:"alert_thresholds,omitempty"`
}

// ScopeLimit reports current UTC calendar-month spending policy.
type ScopeLimit struct {
	OrgMonthlyCap
	Rev                   int    `json:"rev"`
	Currency              string `json:"currency"`
	ResetAt               string `json:"reset_at"`
	AlertThresholds       []int  `json:"alert_thresholds"`
	ActiveAlertThresholds []int  `json:"active_alert_thresholds"`
	AtCapBehavior         string `json:"at_cap_behavior"`
	// Split is a project's month in three parts that add up to SpentUSD:
	// its agent's turns, its chats, and its Factory jobs. Absent for the
	// organization and a crew.
	Split *ScopeSpendSplit `json:"split,omitempty"`
}

// ScopeSpendSplit is where a project's month went (D2-P11).
type ScopeSpendSplit struct {
	AgentUSD float64 `json:"agent_usd"`
	ChatsUSD float64 `json:"chats_usd"`
	JobsUSD  float64 `json:"jobs_usd"`
}

// Total is the month the split adds up to.
func (s ScopeSpendSplit) Total() float64 { return s.AgentUSD + s.ChatsUSD + s.JobsUSD }
