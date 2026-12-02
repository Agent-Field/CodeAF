package api

import "time"

type AfiPermission struct {
	EffectiveSpendCapUSD *float64 `json:"effective_spend_cap_usd,omitempty"`
	Mode                 string   `json:"mode"`
	Effective            bool     `json:"effective"`
	Rev                  int      `json:"rev"`
	AuditID              string   `json:"audit_id,omitempty"`
	// Inherited says the project has no choice of its own and Mode is the
	// person's default for every project (AfiPermissionDefault).
	Inherited bool `json:"inherited,omitempty"`
}

// AfiPermissionDefault is a person's Afi permission for one action in every
// project without its own choice. It has no effective reading: that is
// decided per project, by the person's rights there.
type AfiPermissionDefault struct {
	Mode    string `json:"mode"`
	Rev     int    `json:"rev"`
	AuditID string `json:"audit_id,omitempty"`
}

type AfiPermissionSet struct {
	Mode string `json:"mode"`
}

type AfiPreferences struct {
	AfiPreferencesSet
	Rev int `json:"rev"`
}

type AfiPreferencesSet struct {
	Tone          string `json:"tone"`
	BriefLength   string `json:"brief_length"`
	PlanningModel string `json:"planning_model,omitempty"`
	TrustDefault  string `json:"trust_default,omitempty"`
	PromotionRuns int    `json:"promotion_runs,omitempty"`
	PauseSeconds  int    `json:"pause_seconds,omitempty"`
	RetentionDays int    `json:"retention_days,omitempty"`
	// PauseAfterRuns switches an order Afi wrote off, before its next run,
	// once that many of its newest finished runs failed or were turned down
	// in a row; 0 never pauses.
	PauseAfterRuns int `json:"pause_after_runs,omitempty"`
}

type AfiAskAnswerQuoteRequest struct {
	TaskAnswer
	Approved bool `json:"approved"`
}

type AfiAskAnswerQuote struct {
	QuoteID   string    `json:"quote_id"`
	ExpiresAt time.Time `json:"expires_at"`
}
