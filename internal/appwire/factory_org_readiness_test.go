package appwire

import (
	"encoding/json"
	"net/http"
	"testing"
)

// AN ORGANIZATION'S READINESS IS ONE FIXED READ (Design 2 F13): the app names
// a connection and nothing else, the request is GET /v1/org/readiness, an
// answer with no key providers reads [], and an org engine announces it.
func TestOrgReadinessIsOneFixedReadAnnounced(t *testing.T) {
	e := &orgAccessEngine{}
	out, err := methods["factory.org_readiness"].call(e, json.RawMessage(`{"connection":"c1"}`))
	if err != nil {
		t.Fatal(err)
	}
	if len(e.got) != 1 || e.got[0].Method != http.MethodGet || e.got[0].Path != "/v1/org/readiness" {
		t.Fatalf("requests %+v", e.got)
	}
	if got := out.(*OrgReadiness); got.KeyProviders == nil {
		t.Fatal("key_providers is null, want []")
	}
	if h := withOrgReadinessFeature(Hello{}, e); len(h.Features) != 1 || h.Features[0] != FeatureOrgReadiness {
		t.Fatalf("announced %v", h.Features)
	}
	if h := withOrgReadinessFeature(Hello{}, &factoryEngine{}); len(h.Features) != 0 {
		t.Fatalf("an engine with no organization announced %v", h.Features)
	}
}
