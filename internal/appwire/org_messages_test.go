package appwire

import (
	"encoding/json"
	"slices"
	"testing"
)

func TestOrgMessageAndLinkCallsUseScopedRoutes(t *testing.T) {
	tests := []struct {
		method, params, verb, path, match, body, feature string
	}{
		{"org.messages.start", `{"connection":"c","recipient":"@mia","text":"Hello","revision":0,"mentions":["mia"]}`, "POST", "/v1/messages/direct/mia", "0", `{"text":"Hello","mentions":["mia"]}`, FeatureOrgMessages},
		{"org.messages.send", `{"connection":"c","recipient":"mia","text":"Hello","revision":1}`, "POST", "/v1/messages/direct/mia", "1", `{"text":"Hello"}`, FeatureOrgMessages},
		{"org.messages.read", `{"connection":"c","recipient":"mia","cursor":3}`, "GET", "/v1/messages/direct/mia?cursor=3", "", "null", FeatureOrgMessages},
		{"org.messages.mentions", `{"connection":"c","cursor":5}`, "GET", "/v1/messages/mentions?cursor=5", "", "null", FeatureOrgMessages},
		{"links.policy", `{"connection":"c"}`, "GET", "/v1/settings", "", "null", FeatureOrgLinkPolicy},
		{"links.policy.set", `{"connection":"c","external_link_previews":false,"external_link_previews_rev":0}`, "PATCH", "/v1/settings", "", `{"external_link_previews":false,"external_link_previews_rev":0}`, FeatureOrgLinkPolicy},
		{"links.unfurl", `{"connection":"c","url":"https://example.com/a","consent_site":"example.com"}`, "POST", "/v1/links/unfurl", "", `{"url":"https://example.com/a","consent_site":"example.com"}`, FeatureOrgLinkUnfurl},
		{"links.unfurl.dismiss", `{"connection":"c","recipient":"mia","message":"msg_a","revision":2}`, "DELETE", "/v1/messages/direct/mia/msg_a/unfurl", "2", "null", FeatureOrgLinkUnfurl},
		{"links.unfurl.dismiss_agent", `{"connection":"c","workstream":"ws_a","turn":"turn_a","revision":0}`, "DELETE", "/v1/workstreams/ws_a/agent/messages/turn_a/unfurl", "0", "null", FeatureOrgLinkUnfurl},
	}
	for _, tc := range tests {
		t.Run(tc.method, func(t *testing.T) {
			e := &orgTaskActionEngine{}
			if _, err := methods[tc.method].call(e, []byte(tc.params)); err != nil {
				t.Fatal(err)
			}
			got := e.request
			body, err := json.Marshal(got.Body)
			if err != nil {
				t.Fatal(err)
			}
			if got.Method != tc.verb || got.Path != tc.path || got.IfMatch != tc.match || string(body) != tc.body {
				t.Fatalf("request = %+v, body = %s", got, body)
			}
			if !slices.Contains(helloFeatures(t, e), tc.feature) {
				t.Fatalf("hello is missing %q", tc.feature)
			}
		})
	}
}
