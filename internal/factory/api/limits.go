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
}
