package main

import (
	"net/http"
	"testing"

	"github.com/Agent-Field/codeaf/internal/appwire"
	"github.com/Agent-Field/codeaf/internal/devname"
	"github.com/Agent-Field/codeaf/internal/factory/api"
	"github.com/Agent-Field/codeaf/internal/home"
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

func TestAppHostedOrganizationRegistersAlongsidePersonalRunner(t *testing.T) {
	s := newLocalSetup(t)
	if _, err := devname.Set(home.Dir(), "Ron’s Mac Studio"); err != nil {
		t.Fatal(err)
	}
	personal := s.start()
	eventually(t, "the Personal runner holds its worker election", func() bool { return runnerHeld(s) })

	var made appwire.OrgCreateLocalResult
	s.must("factory.org_create_local", map[string]string{"name": "Acme"}, &made)
	org := map[string]string{"factory": made.Connection}
	s.must("factory.runner_register", org, nil)
	eventually(t, "the organization roster shows this computer signed in as its owner", func() bool {
		var roster api.Runners
		s.must("factory.runners", org, &roster)
		for _, runner := range roster.Runners {
			if runner.ID == s.backend.OrgRunnerID() && runner.Owner == "owner" && runner.Kind == api.RunnerThisMac && runner.State != api.RunnerOffline {
				if runner.Name != "Ron’s Mac Studio" {
					t.Fatalf("runner display name = %q, want the configured computer name", runner.Name)
				}
				return true
			}
		}
		return false
	})

	var roster api.Runners
	s.must("factory.runners", map[string]string{"factory": personal.Factory}, &roster)
	if len(roster.Runners) == 0 || !runnerHeld(s) {
		t.Fatal("adding the organization runner displaced the Personal runner")
	}
}

func TestAppHostedOrganizationReportsOptionalAgentHostingUnavailable(t *testing.T) {
	useLocalHome(t)
	w := newFactoryWire(t, newAppFactoryHub())
	var made appwire.OrgCreateLocalResult
	w.must("factory.org_create_local", map[string]string{"name": "Acme"}, &made)
	var list appwire.HostedListResult
	w.must("agents.hosted_list", map[string]string{"org": made.Connection}, &list)
	if list.Available || len(list.Agents) != 0 {
		t.Fatal("the organization advertises agent hosting without a configured host")
	}
}

func TestAppHostedOwnerRecoveryRequiresSignOutAndKeepsBootstrapClosed(t *testing.T) {
	useLocalHome(t)
	w := newFactoryWire(t, newAppFactoryHub())
	var made appwire.OrgCreateLocalResult
	w.must("factory.org_create_local", map[string]string{"name": "Acme"}, &made)
	args := map[string]string{"factory": made.Connection}
	w.mustFail("factory.org_recover_owner", args, appwire.CodeConflict)
	w.must("factory.sign_out", args, nil)
	w.backend.Close()

	next := newFactoryWire(t, newAppFactoryHub())
	next.must("factory.org_recover_owner", args, nil)
	h := next.backend.factoryHub()
	var me api.Me
	if err := h.read(t.Context(), made.Connection, "/v1/me", appFactorySmall, &me); err != nil || !me.Operator || me.Handle != "owner" {
		t.Fatalf("recovered owner: %+v, error = %v", me, err)
	}
	service := next.backend.hostedOrgs.services[made.Connection]
	row, err := service.handler.MintOperatorLink(false)
	if err != nil || row.Token != "" {
		t.Fatal("recovery reopened the first owner link")
	}
}
