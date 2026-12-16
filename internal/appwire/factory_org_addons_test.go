package appwire

import (
	"bytes"
	"context"
	"encoding/json"
	"log"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/Agent-Field/codeaf/internal/redact"
)

type routedOrgEngine struct {
	factoryEngine
	got     []OrgRequest
	answers map[string]string
}

func (e *routedOrgEngine) FactoryOrgCall(_ context.Context, _ string, req OrgRequest, out any) error {
	e.got = append(e.got, req)
	raw, ok := e.answers[req.Method+" "+req.Path]
	if !ok {
		return Errorf(CodeNotFound, "not found")
	}
	return json.Unmarshal([]byte(raw), out)
}

// Contract item 7 & Fix items 4, 5: Engine: factory.org_addons filters invalid
// entries and returns [] against a server without the field;
// factory.org_addon_code checks the mint origin against the announced add-on's
// URL, never logs the code, and does not register codes in redact's passing ring.
func TestOrgAddonsAndCodeForwardToTheServer(t *testing.T) {
	// Server with valid and invalid add-ons on GET /v1/org: invalid ones are dropped.
	e := &routedOrgEngine{
		answers: map[string]string{
			"GET /v1/org": `{"name":"Acme","set_up":true,"addons":[
				{"id":"example","name":"Example","icon":"shield","url":"https://addons.example.com/app"},
				{"id":"Bad_ID","name":"Bad ID","url":"https://bad.example.com"},
				{"id":"example","name":"Dup","url":"https://dup.example.com"},
				{"id":"remote-http","name":"Plain HTTP","url":"http://remote.example.com"},
				{"id":"local-v4","name":"Local v4","url":"http://127.0.0.1:8090/ui"},
				{"id":"local-v6","name":"Local v6","url":"http://[::1]:8091/ui"},
				{"id":"local-host","name":"Local Host","url":"http://localhost:8092"},
				{"id":"bad-scheme","name":"JS","url":"javascript:alert(1)"},
				{"id":"with-creds","name":"Creds","url":"https://u:p@creds.example.com"}
			]}`,
		},
	}
	out, err := methods["factory.org_addons"].call(e, json.RawMessage(`{"connection":"c1"}`))
	if err != nil {
		t.Fatalf("factory.org_addons: %v", err)
	}
	if len(e.got) != 1 || e.got[0].Method != http.MethodGet || e.got[0].Path != "/v1/org" {
		t.Fatalf("requests = %+v, want GET /v1/org", e.got)
	}
	addons, ok := out.(*OrgAddons)
	if !ok || len(addons.Addons) != 4 {
		t.Fatalf("factory.org_addons = %#v, want 4 valid add-ons", out)
	}
	gotIDs := []string{addons.Addons[0].ID, addons.Addons[1].ID, addons.Addons[2].ID, addons.Addons[3].ID}
	wantIDs := []string{"example", "local-v4", "local-v6", "local-host"}
	if !slices.Equal(gotIDs, wantIDs) {
		t.Fatalf("valid ids = %v, want %v", gotIDs, wantIDs)
	}

	// Older server omitting the addons field -> empty JSON array [].
	old := &routedOrgEngine{answers: map[string]string{"GET /v1/org": `{"name":"Legacy","set_up":true}`}}
	oldOut, err := methods["factory.org_addons"].call(old, json.RawMessage(`{"connection":"c1"}`))
	if err != nil {
		t.Fatalf("factory.org_addons (older server): %v", err)
	}
	rawOld, err := json.Marshal(oldOut)
	if err != nil || string(rawOld) != `{"addons":[]}` {
		t.Fatalf("older server answer = %s (err=%v), want {\"addons\":[]}", rawOld, err)
	}

	// factory.org_addon_code -> verifies origin against announced URL, never logs code,
	// and does not pollute redact's passing-secrets ring.
	const secretCode = "addon-handoff-code-never-logged-1234567890"
	var logBuf bytes.Buffer
	savedLog := log.Writer()
	log.SetOutput(&logBuf)
	t.Cleanup(func() { log.SetOutput(savedLog) })

	codeEngine := &routedOrgEngine{
		answers: map[string]string{
			"GET /v1/org":                   `{"name":"Acme","addons":[{"id":"example","name":"Example","url":"https://addons.example.com/app"},{"id":"local-v6","name":"Local","url":"http://[::1]:8091/ui"}]}`,
			"POST /v1/addons/example/code":  `{"code":"` + secretCode + `","expires_in":60,"origin":"https://addons.example.com"}`,
			"POST /v1/addons/local-v6/code": `{"code":"v6-code-987654321","expires_in":60,"origin":"http://[::1]:8091"}`,
		},
	}
	codeOut, err := methods["factory.org_addon_code"].call(codeEngine, json.RawMessage(`{"connection":"c1","addon_id":"example"}`))
	if err != nil {
		t.Fatalf("factory.org_addon_code: %v", err)
	}
	gotCode, ok := codeOut.(*OrgAddonCode)
	if !ok || gotCode.Code != secretCode || gotCode.ExpiresIn != 60 || gotCode.Origin != "https://addons.example.com" {
		t.Fatalf("factory.org_addon_code = %#v", codeOut)
	}
	if strings.Contains(logBuf.String(), secretCode) {
		t.Fatalf("factory.org_addon_code logged the code: %s", logBuf.String())
	}
	if redact.Secrets(secretCode) != secretCode {
		t.Fatal("factory.org_addon_code should not register short-lived codes in redact's passing ring")
	}

	// IPv6 loopback origin check succeeds.
	v6Out, err := methods["factory.org_addon_code"].call(codeEngine, json.RawMessage(`{"connection":"c1","addon_id":"local-v6"}`))
	if err != nil {
		t.Fatalf("factory.org_addon_code (v6): %v", err)
	}
	if got := v6Out.(*OrgAddonCode); got.Origin != "http://[::1]:8091" {
		t.Fatalf("v6 origin = %q", got.Origin)
	}

	// Mismatched origin in mint answer is refused (and code is not leaked in error).
	badOriginEngine := &routedOrgEngine{
		answers: map[string]string{
			"GET /v1/org":                  `{"name":"Acme","addons":[{"id":"example","name":"Example","url":"https://addons.example.com/app"}]}`,
			"POST /v1/addons/example/code": `{"code":"leaked-origin-mismatch-code","expires_in":60,"origin":"https://other.example.com"}`,
		},
	}
	_, err = methods["factory.org_addon_code"].call(badOriginEngine, json.RawMessage(`{"connection":"c1","addon_id":"example"}`))
	if wireCode(t, err) != CodeEngine {
		t.Fatalf("origin mismatch: err=%v, want CodeEngine", err)
	}
	if strings.Contains(err.Error(), "leaked-origin-mismatch-code") {
		t.Fatalf("origin mismatch error leaked code: %v", err)
	}

	// Add-on whose announced URL failed validation is refused before minting.
	badURLEngine := &routedOrgEngine{
		answers: map[string]string{
			"GET /v1/org":                  `{"name":"Acme","addons":[{"id":"example","name":"Example","url":"http://remote.example.com"}]}`,
			"POST /v1/addons/example/code": `{"code":"should-never-mint","expires_in":60,"origin":"http://remote.example.com"}`,
		},
	}
	_, err = methods["factory.org_addon_code"].call(badURLEngine, json.RawMessage(`{"connection":"c1","addon_id":"example"}`))
	if wireCode(t, err) != CodeNotFound || len(badURLEngine.got) != 1 {
		t.Fatalf("invalid announced url: err=%v requests=%+v", err, badURLEngine.got)
	}

	// Hello advertises org_addons only for engines that serve Factory + FactoryOrg.
	if h := withFactoryOrgFeature(Hello{}, &cannedOrgEngine{}); !slices.Contains(h.Features, FeatureOrgAddons) {
		t.Fatalf("org engine hello omitted %q: %v", FeatureOrgAddons, h.Features)
	}
	for _, nonOrg := range []Engine{&fakeEngine{}, &factoryEngine{}} {
		if h := withFactoryOrgFeature(Hello{}, nonOrg); slices.Contains(h.Features, FeatureOrgAddons) {
			t.Fatalf("%T hello announced %q", nonOrg, FeatureOrgAddons)
		}
	}
}

// Contract item 7: malformed addon_id values are rejected before sending any HTTP request.
func TestOrgAddonCodeRefusesBadAddonIDBeforeSending(t *testing.T) {
	for _, bad := range []string{"", "BadID", "-leading", "../me", "a/b", "a?b", "abcdefghijklmnopqrstuvwxyz0123456"} {
		e := &routedOrgEngine{answers: map[string]string{}}
		params, _ := json.Marshal(map[string]string{"connection": "c1", "addon_id": bad})
		_, err := methods["factory.org_addon_code"].call(e, params)
		if wireCode(t, err) != CodeBadParams || len(e.got) != 0 {
			t.Fatalf("addon_id=%q: err=%v requests=%+v", bad, err, e.got)
		}
	}
}
