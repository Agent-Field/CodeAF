package main

import (
	"testing"

	"github.com/Agent-Field/codeaf/internal/appwire"
	"github.com/Agent-Field/codeaf/internal/home"
)

func TestInviteInboxFollowsEngineHomeWithSharedProfile(t *testing.T) {
	firstHome, _, _ := useLocalHome(t)
	secondHome := testHome(t)
	factory := newCheckFactory(t, advertises)

	first := newFactoryWire(t, newAppFactoryHub())
	first.must("factory.org_create_local", map[string]string{"name": "Home One"}, nil)
	first.must("invites.inbox_add", map[string]string{"link": factory.link()}, nil)
	first.backend.Close()

	readHome := func() (appwire.InviteInboxResult, appwire.FactoryList) {
		w := newFactoryWire(t, newAppFactoryHub())
		defer w.backend.Close()
		var inbox appwire.InviteInboxResult
		w.must("invites.inbox", map[string]string{}, &inbox)
		var factories appwire.FactoryList
		w.must("factory.list", map[string]string{}, &factories)
		return inbox, factories
	}

	t.Setenv(home.EnvVar, secondHome)
	if inbox, factories := readHome(); len(inbox.Invites) != 0 || len(factories.Factories) != 0 {
		t.Fatalf("a fresh engine home contains %d invitations and %d factories", len(inbox.Invites), len(factories.Factories))
	}
	t.Setenv(home.EnvVar, firstHome)
	if inbox, factories := readHome(); inbox.Open != 1 || len(inbox.Invites) != 1 || len(factories.Factories) != 1 {
		t.Fatalf("the original engine home has %d invitations, %d open, and %d factories", len(inbox.Invites), inbox.Open, len(factories.Factories))
	}
}
