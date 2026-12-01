package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory/api"
	"github.com/Agent-Field/codeaf/internal/factory/store"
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
	f.mu.Lock()
	reads := slices.Clone(f.reads)
	f.mu.Unlock()
	if slices.Contains(reads, "/v1/repos") || slices.Contains(reads, "/v1/runners") {
		t.Fatalf("readiness called operational reads: %v", reads)
	}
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
	floor, err := store.Open(v3FactoryRoot())
	if err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(map[string][]string{f.URL: {"previous-worker-fixture"}})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(floor.Root(), "worker.json"), raw, 0600); err != nil {
		t.Fatal(err)
	}
	var out struct {
		State string
	}
	params := map[string]string{"factory": alice.conn.ID}
	// Let the independent five-second capacity tick run before attach.
	f.mu.Lock()
	f.runnerAttachAfter = time.Now().Add(6 * time.Second)
	f.mu.Unlock()
	alice.w.must("factory.runner_register", params, &out)
	if out.State != "starting" {
		t.Fatalf("registration: %+v", out)
	}
	until := time.Now().Add(12 * time.Second)
	for time.Now().Before(until) {
		var roster struct {
			Runners []struct{ Owner string }
		}
		alice.w.must("factory.runners", params, &roster)
		for _, runner := range roster.Runners {
			if runner.Owner == "alice" {
				f.mu.Lock()
				reads := slices.Clone(f.reads)
				f.mu.Unlock()
				if slices.Contains(reads, "used previous worker") {
					t.Fatal("runner used a previous person's worker credential")
				}
				if slices.Contains(reads, api.RunnerSessionPath) {
					return
				}
			}
		}
		time.Sleep(25 * time.Millisecond)
	}
	t.Fatal("registration and a passive session check did not both reach the Factory")
}

func TestFactoryRunnerRegisterDoesNotReusePriorSignIn(t *testing.T) {
	f := startActionFactory(t)
	alice := signedIn(t, f, 1, "alice")
	bob := signedIn(t, f, 2, "bob")
	hub := alice.w.backend.factoryHub()
	params := map[string]string{"factory": alice.conn.ID}
	f.mu.Lock()
	f.runnerAttachAfter = time.Now().Add(10 * time.Second)
	f.mu.Unlock()
	alice.w.must("factory.runner_register", params, nil)
	hub.hold(alice.conn.ID, bob.w.backend.factoryHub().tokenFor(bob.conn.ID), time.Hour)
	alice.w.mustFail("factory.runner_register", params, "busy")
}

func TestAttachedRunnerStopsOnlyWhenLivenessEnds(t *testing.T) {
	hub := testFactoryHub(t)
	for _, tc := range []struct {
		name   string
		status int
		body   string
		ended  bool
	}{
		{"terminal GitHub expiry", http.StatusUnauthorized, "", true},
		{"unreadable account store", http.StatusBadGateway, "", false},
		{"malformed receipt", http.StatusOK, `{"session_id":`, false},
		{"missing session ID", http.StatusOK, `{}`, false},
		{"matching session ID", http.StatusOK, `{"session_id":"session_fixture"}`, false},
		{"replacement session ID", http.StatusOK, `{"session_id":"session_replacement"}`, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodGet || r.URL.Path != api.RunnerSessionPath {
					t.Errorf("liveness request: %s %s", r.Method, r.URL.Path)
				}
				w.WriteHeader(tc.status)
				_, _ = w.Write([]byte(tc.body))
			}))
			defer srv.Close()
			if got := hub.runnerSessionEnded(t.Context(), srv.URL, "held-token", "session_fixture"); got != tc.ended {
				t.Fatalf("liveness status %d ended=%t, want %t", tc.status, got, tc.ended)
			}
		})
	}
}
