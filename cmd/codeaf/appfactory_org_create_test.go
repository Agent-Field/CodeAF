package main

import (
	"net/http"
	"testing"

	"github.com/Agent-Field/codeaf/internal/appwire"
	"github.com/Agent-Field/codeaf/internal/factory/api"
)

func TestAppCreatesLocalOrganizationAndRestoresOwner(t *testing.T) {
	useLocalHome(t)
	w := newFactoryWire(t, newAppFactoryHub())
	var made struct{ Connection string }
	w.must("factory.org_create_local", map[string]string{"name": "Acme"}, &made)
	var profile appwire.OrgProfile
	w.must("factory.org_profile", map[string]string{"connection": made.Connection}, &profile)
	if profile.Name != "Acme" {
		t.Fatalf("organization name = %q", profile.Name)
	}
	h := w.backend.factoryHub()
	row, bearer, err := h.target(made.Connection)
	if err != nil {
		t.Fatal(err)
	}
	response, err := http.Get(row.URL + "/v1/me")
	if err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	if response.StatusCode != http.StatusUnauthorized {
		t.Fatalf("anonymous /v1/me = %d", response.StatusCode)
	}
	w.backend.Close()
	next := newFactoryWire(t, newAppFactoryHub())
	next.must("factory.session_restore", appwire.FactorySessionRestoreParams{Factory: row.ID, URL: row.URL, Token: bearer}, nil)
	var me api.Me
	if err := next.backend.factoryHub().read(t.Context(), row.ID, "/v1/me", appFactorySmall, &me); err != nil || !me.Operator {
		t.Fatalf("restored first owner: operator = %t, error = %v", me.Operator, err)
	}
}
