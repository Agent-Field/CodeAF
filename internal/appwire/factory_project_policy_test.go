package appwire

import (
	"encoding/json"
	"net/http"
	"slices"
	"testing"
)

func TestProjectProofRoutingForwardsRevisionedRecipientsAndProofRead(t *testing.T) {
	e := &orgTaskActionEngine{}
	if _, err := methods["project.factory_policy"].call(e, json.RawMessage(`{"connection":"c","id":"ws_1","proof_recipients":[]}`)); err == nil {
		t.Fatal("recipient write accepted without its revision")
	}
	if _, err := methods["project.factory_policy"].call(e, json.RawMessage(`{"connection":"c","id":"ws_1","rev":3,"proof_recipients":[]}`)); err != nil {
		t.Fatal(err)
	}
	body, err := json.Marshal(e.request.Body)
	if err != nil || e.request.Method != http.MethodPut || e.request.Path != "/v1/workstreams/ws_1/factory-policy" ||
		e.request.IfMatch != "3" || string(body) != `{"proof_recipients":[]}` {
		t.Fatalf("clear recipients forwarded as %+v, body %s, error %v", e.request, body, err)
	}
	if _, err := methods["project.factory_proofs"].call(e, json.RawMessage(`{"connection":"c","id":"ws_1"}`)); err != nil {
		t.Fatal(err)
	}
	if e.request.Method != http.MethodGet || e.request.Path != "/v1/workstreams/ws_1/factory-proofs" {
		t.Fatalf("proof read forwarded as %+v", e.request)
	}
	if hello := withFactoryOrgMySpaceFeature(Hello{}, e); !slices.Contains(hello.Features, FeatureProjectProofRouting) {
		t.Fatalf("hello lacks %s: %v", FeatureProjectProofRouting, hello.Features)
	}
}
