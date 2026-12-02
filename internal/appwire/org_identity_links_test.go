package appwire

import (
	"encoding/json"
	"slices"
	"testing"
)

func TestOrgIdentityLinkCallsUseThePersonsRoutes(t *testing.T) {
	tests := []struct {
		method, params, verb, path, body string
	}{
		{"org.identity_links.list", `{"connection":"c","person":"santosh"}`, "GET", "/v1/people/santosh/identity-links", "null"},
		{"org.identity_links.start", `{"connection":"c","person":"santosh","provider":"slack"}`, "POST", "/v1/people/santosh/identity-links", `{"provider":"slack"}`},
		{"org.identity_links.confirm", `{"connection":"c","person":"santosh","id":"il_a"}`, "POST", "/v1/people/santosh/identity-links/il_a/confirm", "null"},
		{"org.identity_links.revoke", `{"connection":"c","person":"santosh","id":"il_a"}`, "DELETE", "/v1/people/santosh/identity-links/il_a", "null"},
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
			if got.Method != tc.verb || got.Path != tc.path || string(body) != tc.body {
				t.Fatalf("request = %+v, body = %s", got, body)
			}
			for _, feature := range []string{FeatureOrgIdentityLinks, FeatureFactoryJobAuthorHandle} {
				if !slices.Contains(helloFeatures(t, e), feature) {
					t.Fatalf("hello is missing %q", feature)
				}
			}
		})
	}
	for _, bad := range []string{`{"connection":"c"}`, `{"connection":"c","person":"../x"}`} {
		if _, err := methods["org.identity_links.list"].call(&orgTaskActionEngine{}, []byte(bad)); err == nil {
			t.Fatalf("%s was sent", bad)
		}
	}
	if _, err := methods["org.identity_links.confirm"].call(&orgTaskActionEngine{}, []byte(`{"connection":"c","person":"santosh"}`)); err == nil {
		t.Fatal("a confirm with no link id was sent")
	}
}
