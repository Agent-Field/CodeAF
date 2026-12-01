package main

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/appwire"
	"github.com/Agent-Field/codeaf/internal/automation"
	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
)

func TestBriefZoneCrossFactoryReadAndClear(t *testing.T) {
	for _, scenario := range []string{"switch", "delayed-read-after-clear", "sign-out", "app-start", "failed-read", "backup-restore", "retry"} {
		t.Run(scenario, func(t *testing.T) {
			t.Setenv("CODEAF_HOME", t.TempDir())
			waiting, release := make(chan struct{}), make(chan struct{})
			ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
			defer cancel()
			wire := newFactoryWire(t, testFactoryHub(t))
			var failMe, failZone, restored atomic.Bool
			var puts atomic.Int32
			connect := func(zone string, block bool) string {
				var reads atomic.Int32
				server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					switch r.URL.Path {
					case "/v1/me/time-zone":
						if failZone.Load() {
							w.WriteHeader(http.StatusServiceUnavailable)
							return
						}
						if restored.Load() && r.Method == http.MethodPut {
							puts.Add(1)
							if r.Header.Get("If-Match") != "3" {
								w.WriteHeader(http.StatusPreconditionFailed)
								return
							}
							orgJSON(w, 200, map[string]any{"handle": "member", "time_zone": "", "rev": 4})
							return
						}
						if restored.Load() {
							orgJSON(w, 200, map[string]any{"handle": "member", "time_zone": zone, "rev": 3})
							return
						}
						if r.Method == http.MethodPut {
							orgJSON(w, 200, map[string]any{"handle": "member", "time_zone": "", "rev": 2})
							return
						}
						if block && reads.Add(1) == 2 {
							close(waiting)
							select {
							case <-release:
							case <-r.Context().Done():
								return
							}
						}
						rev := 1
						if scenario == "retry" {
							rev = 8
						}
						orgJSON(w, 200, map[string]any{"handle": "member", "time_zone": zone, "rev": rev})
					case "/v1/me/sessions/session_timezone":
						w.WriteHeader(http.StatusNoContent)
					case "/v1/me":
						if failMe.Load() {
							w.WriteHeader(http.StatusServiceUnavailable)
							return
						}
						fallthrough
					default:
						orgJSON(w, 200, map[string]any{"handle": "member", "mode": "team", "contract": api.Contract, "session_id": "session_timezone"})
					}
				}))
				t.Cleanup(server.Close)
				var conn appwire.FactoryConnection
				wire.must("factory.attach", map[string]any{"url": server.URL, "token": testHostToken}, &conn)
				return conn.ID
			}
			a := connect("America/Toronto", true)
			wire.must("org.people.time_zone_get", map[string]any{"connection": a}, nil)
			if got := automation.BriefTimeZone(automationsRoot()).String(); got != "America/Toronto" {
				t.Fatalf("initial zone = %q", got)
			}
			if scenario == "failed-read" {
				b := connect("Asia/Kolkata", false)
				failZone.Store(true)
				_, code, _ := wire.call("org.people.time_zone_get", map[string]any{"connection": b})
				if code == "" || automation.BriefTimeZone(automationsRoot()).String() != "America/Toronto" {
					t.Fatalf("failed read changed the confirmed clock zone")
				}
				return
			}
			if scenario == "backup-restore" {
				// An older app wrote rev 8 to disk. The restored Factory is at 3.
				path := filepath.Join(automationsRoot(), "brief-time-zone")
				row, err := wire.backend.factoryHub().rowOf(a)
				if err != nil {
					t.Fatal(err)
				}
				key := fmt.Sprintf("%x", sha256.Sum256([]byte(row.URL+"\x00member")))
				legacy, err := json.Marshal(map[string]any{"owner": briefZoneOwner(a, testHostToken), "epoch": 1, "active": key, "profiles": map[string]any{key: map[string]any{"zone": "America/Toronto", "rev": 8}}})
				if err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(path, legacy, 0600); err != nil {
					t.Fatal(err)
				}
				reopened := newFactoryWire(t, testFactoryHub(t))
				restored.Store(true)
				var conn appwire.FactoryConnection
				reopened.must("factory.attach", map[string]any{"url": row.URL, "token": testHostToken}, &conn)
				var pref factory.PersonTimeZone
				reopened.must("org.people.time_zone_get", map[string]any{"connection": a}, &pref)
				if pref.Rev != 3 {
					t.Fatalf("Factory returned rev 3, got %d", pref.Rev)
				}
				return
			}
			if scenario == "retry" {
				restored.Store(true)
				var pref factory.PersonTimeZone
				wire.must("org.people.time_zone_set", map[string]any{"connection": a, "time_zone": "", "rev": 8}, &pref)
				if pref.Rev != 4 || puts.Load() != 2 || automation.BriefTimeZone(automationsRoot()) != time.Local {
					t.Fatalf("expected one conflict retry and confirmed clear, got %+v in %d PUTs", pref, puts.Load())
				}
				return
			}
			if scenario == "app-start" {
				reopened := newFactoryWire(t, testFactoryHub(t))
				reopened.must("factory.list", map[string]any{}, nil)
				if got := automation.BriefTimeZone(automationsRoot()).String(); got != "America/Toronto" {
					t.Fatalf("app startup changed the confirmed clock zone to %q", got)
				}
				return
			}
			done := make(chan error, 1)
			var read factory.PersonTimeZone
			go func() {
				defer cancel()
				done <- wire.backend.FactoryOrgCall(ctx, a, appwire.OrgRequest{Method: http.MethodGet, Path: "/v1/me/time-zone"}, &read)
			}()
			select {
			case <-waiting:
			case <-ctx.Done():
				t.Fatal("delayed GET did not reach Factory A")
			}
			want := "Asia/Kolkata"
			if scenario == "sign-out" {
				wire.must("factory.sign_out", map[string]any{"factory": a}, nil)
				want = time.Local.String()
			} else if scenario == "delayed-read-after-clear" {
				failMe.Store(true)
				wire.must("org.people.time_zone_set", map[string]any{"connection": a, "time_zone": "", "rev": 1}, nil)
				want = time.Local.String()
			} else {
				b := connect("Asia/Kolkata", false)
				wire.must("org.people.time_zone_get", map[string]any{"connection": b}, nil)
			}
			close(release)
			if err := <-done; err != nil && scenario != "sign-out" {
				t.Fatal(err)
			}
			if scenario == "delayed-read-after-clear" && (read.TimeZone != "" || read.Rev != 2) {
				t.Fatalf("delayed GET returned a superseded preference: %+v", read)
			}
			if got := automation.BriefTimeZone(automationsRoot()).String(); got != want {
				t.Fatalf("delayed Factory A GET activated %q, want %q", got, want)
			}
		})
	}
}
