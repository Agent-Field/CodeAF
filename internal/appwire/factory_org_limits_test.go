package appwire

import (
	"encoding/json"
	"net/http"
	"slices"
	"testing"
)

func TestScopeLimitsAndProjectSettingsForwardRevisionedRequests(t *testing.T) {
	tests := []struct {
		method, params, verb, path, match, body, feature string
	}{
		{"limits.scope_get", `{"connection":"c","scope":"org"}`, http.MethodGet, "/v1/org/limits", "", "null", FeatureSpendingScopeLimits},
		{"limits.scope_set", `{"connection":"c","scope":"project","id":"ws_1","month":"2026-11","rev":3,"limit_usd":null,"alert_thresholds":[75,90]}`, http.MethodPut, "/v1/workstreams/ws_1/limits", "3", `{"month":"2026-11","limit_usd":null,"alert_thresholds":[75,90]}`, FeatureSpendingScopeLimits},
		{"project.settings_get", `{"connection":"c","id":"ws_1"}`, http.MethodGet, "/v1/workstreams/ws_1", "", "null", FeatureProjectSettings},
		{"project.factory_policy", `{"connection":"c","id":"ws_1","rev":1,"merge_policy":"manual_only"}`, http.MethodPut, "/v1/workstreams/ws_1/factory-policy", "1", `{"merge_policy":"manual_only"}`, FeatureProjectFactoryPolicy},
	}
	for _, tc := range tests {
		t.Run(tc.method, func(t *testing.T) {
			e := &orgTaskActionEngine{}
			if _, err := methods[tc.method].call(e, json.RawMessage(tc.params)); err != nil {
				t.Fatal(err)
			}
			got := e.request
			body, err := json.Marshal(got.Body)
			if err != nil {
				t.Fatal(err)
			}
			if got.Method != tc.verb || got.Path != tc.path || got.IfMatch != tc.match || string(body) != tc.body {
				t.Fatalf("request %+v body %s", got, body)
			}
			if hello := withFactoryOrgMySpaceFeature(Hello{}, e); !slices.Contains(hello.Features, tc.feature) {
				t.Fatalf("hello lacks %s: %v", tc.feature, hello.Features)
			}
		})
	}
}
