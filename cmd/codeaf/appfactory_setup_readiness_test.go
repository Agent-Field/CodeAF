package main

import (
	"testing"
	"time"
)

func TestFactoryReadinessAndJoinUseExistingConnection(t *testing.T) {
	f := startActionFactory(t)
	alice := signedIn(t, f, 1, "alice")
	params := map[string]string{"factory": alice.conn.ID}
	var ready struct {
		Runners *int      `json:"online_runners"`
		Watched *[]string `json:"watched_repos"`
	}
	alice.w.must("factory.setup_readiness", params, &ready)
	if ready.Runners == nil || *ready.Runners != 0 || ready.Watched == nil {
		t.Fatalf("readiness: %+v", ready)
	}
	var join struct {
		Argv []string
	}
	alice.w.must("factory.runner_join_command", params, &join)
	if len(join.Argv) != 6 || join.Argv[3] != alice.conn.URL || join.Argv[4] != "--token" {
		t.Fatalf("runner command: %+v", join)
	}
	alice.w.neverSaid(f.secrets(alice)...)
}

func TestFactoryRunnerRegisterAppearsInRoster(t *testing.T) {
	f := startActionFactory(t)
	alice := signedIn(t, f, 1, "alice")
	var out struct {
		State string
	}
	params := map[string]string{"factory": alice.conn.ID}
	alice.w.must("factory.runner_register", params, &out)
	if out.State != "starting" {
		t.Fatalf("registration: %+v", out)
	}
	until := time.Now().Add(5 * time.Second)
	for time.Now().Before(until) {
		var roster struct {
			Runners []struct{ Owner string }
		}
		alice.w.must("factory.runners", params, &roster)
		for _, runner := range roster.Runners {
			if runner.Owner == "alice" {
				return
			}
		}
		time.Sleep(25 * time.Millisecond)
	}
	t.Fatal("registration did not appear in the Factory roster")
}
