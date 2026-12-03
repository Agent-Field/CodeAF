package appwire

import (
	"encoding/json"
	"net/http"
	"slices"
	"testing"
)

// An organization window reads the organization's crews through its
// connection: the list and one crew, under the hello word org_crews.
func TestOrgCrewsForwardThroughTheConnection(t *testing.T) {
	tests := []struct{ method, params, path string }{
		{"factory.org_crews", `{"connection":"c"}`, "/v1/crews"},
		{"factory.org_crew", `{"connection":"c","crew":"ag_1"}`, "/v1/crews/ag_1"},
	}
	for _, tc := range tests {
		e := &orgTaskActionEngine{}
		bind, ok := methods[tc.method]
		if !ok {
			t.Fatalf("%s is missing", tc.method)
		}
		if _, err := bind.call(e, json.RawMessage(tc.params)); err != nil {
			t.Fatal(err)
		}
		if e.request.Method != http.MethodGet || e.request.Path != tc.path {
			t.Fatalf("%s request %+v", tc.method, e.request)
		}
	}
	if _, err := methods["factory.org_crew"].call(&orgTaskActionEngine{}, json.RawMessage(`{"connection":"c","crew":"../x"}`)); err == nil {
		t.Fatal("a crew id that is not one path segment was forwarded")
	}
	if !slices.Contains(withFactoryOrgAgentsFeature(Hello{}, &orgTaskActionEngine{}).Features, FeatureOrgCrews) {
		t.Fatal("hello does not say org_crews")
	}
}
