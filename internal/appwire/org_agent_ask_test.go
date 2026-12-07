package appwire

import (
	"encoding/json"
	"slices"
	"testing"
)

// A canvas's ask to an organization's agent and the list it picks from go to
// the organization's own routes, as the person, under hello org.agents.ask.
func TestOrgAgentAskUsesTheOrganizationsRoutes(t *testing.T) {
	tests := []struct{ method, params, verb, path, body string }{
		{"org.agents.reachable", `{"connection":"c"}`, "GET", "/v1/agents/reachable", "null"},
		{"org.agents.ask", `{"connection":"c","agent":"ag_1","text":" Does this sound like us? ","place":{"kind":"canvas","id":"cv_1","name":"Launch","frame":"Hero"},"tz":"Europe/Paris"}`,
			"POST", "/v1/agents/ag_1/ask", `{"text":"Does this sound like us?","place":{"kind":"canvas","id":"cv_1","name":"Launch","frame":"Hero"},"tz":"Europe/Paris"}`},
	}
	for _, tc := range tests {
		t.Run(tc.method, func(t *testing.T) {
			e := &orgTaskActionEngine{}
			if _, err := methods[tc.method].call(e, []byte(tc.params)); err != nil {
				t.Fatal(err)
			}
			body, _ := json.Marshal(e.request.Body)
			if e.request.Method != tc.verb || e.request.Path != tc.path || string(body) != tc.body {
				t.Fatalf("request = %+v, body = %s", e.request, body)
			}
			if !slices.Contains(helloFeatures(t, e), FeatureOrgAgentsAsk) {
				t.Fatalf("hello is missing %q", FeatureOrgAgentsAsk)
			}
		})
	}
	for _, bad := range []string{
		`{"connection":"c","agent":"ag_1","text":"  ","place":{"kind":"canvas","id":"cv_1","name":"Launch"}}`,
		`{"connection":"c","agent":"ag/1","text":"hi","place":{"kind":"canvas","id":"cv_1","name":"Launch"}}`,
		`{"connection":"c","agent":"ag_1","text":"hi","place":{"kind":"page","id":"p_1","name":"Notes"}}`,
		`{"connection":"c","agent":"ag_1","text":"hi","place":{"kind":"canvas","id":"cv_1"}}`,
	} {
		if _, err := methods["org.agents.ask"].call(&orgTaskActionEngine{}, []byte(bad)); err == nil {
			t.Errorf("%s was sent", bad)
		}
	}
}
