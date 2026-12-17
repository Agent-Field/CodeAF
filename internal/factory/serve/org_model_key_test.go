package serve

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/Agent-Field/codeaf/internal/factory/api"
)

// A fake key standing in for the one a deployment hands the server through
// its environment; never a real one.
const testServerModelKey = "sk-or-test-server-key"

// THE SERVER'S OWN AI FEATURES RUN ON THE SERVER'S OWN KEY WHEN SETTINGS
// HOLDS NONE. A deployment that gives the org server its provider key only
// through the environment still pays for its agents: scope answers payer
// org. The key saved in Settings still wins, so an operator can choose a
// different key there. With neither there is no payer. The server's key is
// never shown, not even its tail.
func TestOrgScopePaysWithTheServerModelKeyWhenSettingsHoldsNone(t *testing.T) {
	o := newPWOrgWith(t, nil)
	o.h.config.WorkstreamAgentModel = func(string) string { return "deepseek/deepseek-v4.1-flash" }
	operator := o.signUp(o.operatorLink(), "santosh", pwOperator)
	member := o.signUp(o.invite(operator), "abir", pwAbir)

	payer := func(token string) string {
		t.Helper()
		w := o.do("GET", "/v1/org/scope", token, nil, "")
		if w.Code != 200 {
			t.Fatalf("GET /v1/org/scope = %d %s", w.Code, w.Body)
		}
		var out api.OrgScope
		if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
			t.Fatal(err)
		}
		return out.Model.Payer
	}
	keysBody := func() string {
		t.Helper()
		w := o.do("GET", "/v1/org/keys", operator, nil, "")
		if w.Code != 200 {
			t.Fatalf("GET /v1/org/keys = %d %s", w.Code, w.Body)
		}
		return w.Body.String()
	}

	// With neither a Settings key nor a server key the organization pays
	// for nothing.
	if got := payer(member); got != api.OrgScopePayerNone {
		t.Fatalf("with no key at all payer %q, want %q", got, api.OrgScopePayerNone)
	}

	// The server's own key from its environment is enough.
	o.h.config.ServerModelKey = testServerModelKey
	if got := payer(member); got != api.OrgScopePayerOrg {
		t.Fatalf("with only the server's key payer %q, want %q", got, api.OrgScopePayerOrg)
	}
	if got := o.h.orgModelKey(); got != testServerModelKey {
		t.Fatalf("orgModelKey() = %q, want the server's key", got)
	}
	if body := keysBody(); strings.Contains(body, testServerModelKey) {
		t.Fatalf("the key list carried the server's key: %s", body)
	}
	if w := o.do("GET", "/v1/org/scope", member, nil, ""); strings.Contains(w.Body.String(), testServerModelKey) {
		t.Fatalf("scope carried the server's key: %s", w.Body)
	}

	// A key saved in Settings outranks the server's own.
	if w := o.do("PUT", "/v1/org/keys/openrouter", operator, api.OrgKeyPut{Key: testOrgKey}, ""); w.Code != 200 {
		t.Fatalf("set org key = %d %s", w.Code, w.Body)
	}
	if got := o.h.orgModelKey(); got != testOrgKey {
		t.Fatalf("orgModelKey() = %q, want the Settings key", got)
	}
	if got := payer(member); got != api.OrgScopePayerOrg {
		t.Fatalf("with a Settings key payer %q, want %q", got, api.OrgScopePayerOrg)
	}
	if body := keysBody(); !strings.Contains(body, `"last4":"WXYZ"`) || strings.Contains(body, testServerModelKey) {
		t.Fatalf("the key list should show only the Settings key's tail: %s", body)
	}

	// Removing the Settings key falls back to the server's own again.
	if w := o.do("DELETE", "/v1/org/keys/openrouter", operator, nil, ""); w.Code != 204 {
		t.Fatalf("delete org key = %d %s", w.Code, w.Body)
	}
	if got := o.h.orgModelKey(); got != testServerModelKey {
		t.Fatalf("after delete orgModelKey() = %q, want the server's key", got)
	}
	if body := keysBody(); strings.Contains(body, testServerModelKey) {
		t.Fatalf("the empty key list carried the server's key: %s", body)
	}
}

// A HANDLER WITH NO STORE STILL RUNS ON THE SERVER'S OWN KEY: the store is
// what reads Settings, and its absence says nothing about the environment.
func TestOrgModelKeyWithoutAStoreIsTheServerModelKey(t *testing.T) {
	o := newPWOrgWith(t, nil)
	o.h.config.Store = nil
	if got := o.h.orgModelKey(); got != "" {
		t.Fatalf("orgModelKey() = %q, want empty", got)
	}
	o.h.config.ServerModelKey = testServerModelKey
	if got := o.h.orgModelKey(); got != testServerModelKey {
		t.Fatalf("orgModelKey() = %q, want the server's key", got)
	}
}
