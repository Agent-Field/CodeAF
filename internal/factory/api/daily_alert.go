package api

import (
	"encoding/json"
	"errors"
	"strings"
)

// FeatureRepoDailyAlert is in the factory's features when spending carries
// repo_daily_alert_pct and PATCH /v1/spending takes it.
const FeatureRepoDailyAlert = "repo_daily_alert"

// patchAlerts reads repo_daily_alert_pct: an object of repository to a whole
// percentage, or null for none.
func patchAlerts(raw json.RawMessage) (map[string]int, error) {
	if strings.TrimSpace(string(raw)) == "null" {
		return nil, nil
	}
	var entries map[string]*int
	if err := json.Unmarshal(raw, &entries); err != nil {
		return nil, errors.New("repo_daily_alert_pct must be an object of whole percentages, or null")
	}
	out := make(map[string]int, len(entries))
	for repo, pct := range entries {
		if pct == nil {
			return nil, errors.New("each repo_daily_alert_pct value must be a whole percentage")
		}
		out[repo] = *pct
	}
	return out, nil
}
