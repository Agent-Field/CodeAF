package main

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/Agent-Field/codeaf/internal/appwire"
	"github.com/Agent-Field/codeaf/internal/factory/api"
)

// factory.github_status answers the factory's GET /v1/github for the caller,
// with the organization's GitHub App when its server has one and no app when
// it has none.
func TestFactoryGitHubStatusCarriesTheOrganizationsApp(t *testing.T) {
	stub := newEditStub(t, api.Me{Mode: api.FactoryTeam})
	r := newEditWire(t, stub, false, api.FactoryTeam, prToken)
	if !strings.Contains(r.hello, appwire.FeatureFactoryGitHubStatus) {
		t.Fatalf("hello does not announce %s: %s", appwire.FeatureFactoryGitHubStatus, r.hello)
	}
	stub.other = serveRaw(`{"login":"owner","via":"grant","granted_by":"owner","granted_at":"2026-12-11T12:00:00Z"}`)
	var plain map[string]json.RawMessage
	r.must("factory.github_status", appwire.FactoryRef{Factory: r.id}, &plain)
	if _, ok := plain["app"]; ok || string(plain["login"]) != `"owner"` || string(plain["factory"]) != `"`+r.id+`"` {
		t.Fatalf("no App: %v", plain)
	}
	stub.other = serveRaw(`{"login":"Agent-Field","via":"app","app":{"name":"Agent-Field WorkAF","account":"Agent-Field","selection":"selected","manage_url":"https://github.com/organizations/Agent-Field/settings/installations/7"}}`)
	var got appwire.FactoryGitHubStatus
	r.must("factory.github_status", appwire.FactoryRef{Factory: r.id}, &got)
	if got.App == nil || got.App.Account != "Agent-Field" || got.App.Selection != "selected" || got.Via != "app" ||
		got.App.ManageURL != "https://github.com/organizations/Agent-Field/settings/installations/7" {
		t.Fatalf("App: %+v", got)
	}
}

func TestFactoryGitHubStatusSharedApp(t *testing.T) {
	stub := newEditStub(t, api.Me{Mode: api.FactoryTeam})
	r := newEditWire(t, stub, false, api.FactoryTeam, prToken)
	stub.other = serveRaw(`{"via":"shared_app","granted_by":"owner","app":{"name":"Field","problem":"install it","manage_url":"https://github.com/apps/field/installations/new"}}`)
	var got appwire.FactoryGitHubStatus
	r.must("factory.github_status", appwire.FactoryRef{Factory: r.id}, &got)
	if got.Via != "shared_app" || got.GrantedBy != "owner" || got.App == nil || got.App.Name != "Field" || got.App.Problem != "install it" || got.App.ManageURL != "https://github.com/apps/field/installations/new" {
		t.Fatal("shared App status lost")
	}
}
