package api

type AfiPermission struct {
	EffectiveSpendCapUSD *float64 `json:"effective_spend_cap_usd,omitempty"`
	Mode                 string   `json:"mode"`
	Effective            bool     `json:"effective"`
	Rev                  int      `json:"rev"`
	AuditID              string   `json:"audit_id,omitempty"`
}

type AfiPermissionSet struct {
	Mode string `json:"mode"`
}

type AfiPreferences struct {
	AfiPreferencesSet
	Rev int `json:"rev"`
}

type AfiPreferencesSet struct {
	Tone        string `json:"tone"`
	BriefLength string `json:"brief_length"`
}
