package main

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/appwire"
)

func TestPersonalFallbackOptInRestoreOffAndMemberIsolation(t *testing.T) {
	f := startActionFactory(t)
	alice, bob := signedIn(t, f, 1, "alice"), signedIn(t, f, 2, "bob")
	hub := alice.w.backend.factoryHub()
	params := map[string]any{"factory": alice.conn.ID}
	check := func(want bool) {
		t.Helper()
		var got struct{ Allowed, Enabled bool }
		alice.w.must("factory.runner_fallback", params, &got)
		if !got.Allowed || got.Enabled != want {
			t.Fatalf("expected enabled=%v, got %+v", want, got)
		}
	}
	check(false)
	params["enabled"] = true
	check(true)
	first := hub.registeredRunnerSnapshot()
	check(true)
	if first == nil || hub.registeredRunnerSnapshot() != first {
		t.Fatal("registration was not idempotent")
	}
	hub.stopRegisteredRunner()
	aliceToken := hub.tokenFor(alice.conn.ID)
	hub.mu.Lock()
	delete(hub.sessions, alice.conn.ID)
	hub.rows = nil
	hub.loaded = false
	hub.mu.Unlock()
	delete(params, "enabled")
	saved, err := alice.w.backend.FactorySessionRestore(t.Context(), appwire.FactorySessionRestoreParams{Factory: alice.conn.ID, URL: alice.conn.URL, Token: aliceToken})
	if err != nil || !saved.Kept {
		t.Fatal("session not restored", err)
	}
	until := time.Now().Add(5 * time.Second)
	for hub.registeredRunnerSnapshot() == nil && time.Now().Before(until) {
		time.Sleep(10 * time.Millisecond)
	}
	if hub.registeredRunnerSnapshot() == nil {
		t.Fatal("saved session did not restore registration")
	}
	hub.stopRegisteredRunner()
	hub.hold(alice.conn.ID, bob.w.backend.factoryHub().tokenFor(bob.conn.ID), time.Hour)
	check(false)
	alice.w.must("factory.me", params, nil)
	if hub.registeredRunnerSnapshot() != nil {
		t.Fatal("another member inherited consent")
	}
	hub.hold(alice.conn.ID, aliceToken, time.Hour)
	delete(params, "enabled")
	alice.w.must("factory.me", params, nil)
	if hub.registeredRunnerSnapshot() == nil {
		t.Fatal("runner did not come back for the original session")
	}
	params["enabled"] = false
	check(false)
	delete(params, "enabled")
	alice.w.must("factory.me", params, nil)
	if hub.registeredRunnerSnapshot() != nil {
		t.Fatal("disabled computer resumed")
	}
	params["enabled"] = true
	check(true)
	hub.dropSession(alice.conn.ID, aliceToken)
	hub.stopRegisteredRunner()
	hub.hold(alice.conn.ID, aliceToken, time.Hour)
	delete(params, "enabled")
	check(false)
	alice.w.neverSaid(f.secrets(alice)...)
}

func TestPersonalFallbackServerPolicyPersistsAfterTokenRotation(t *testing.T) {
	path := filepath.Join(t.TempDir(), "factory.yml")
	if err := os.WriteFile(path, []byte("mode: team\norganization_runners_only: true\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := factoryHostConfigAt(path, true); err != nil {
		t.Fatal(err)
	}
	config, err := readFactoryHostConfig(path)
	if err != nil || !config.OrganizationRunnersOnly {
		t.Fatal("lost team runner policy", err)
	}
}
