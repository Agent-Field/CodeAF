package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/appwire"
	"github.com/Agent-Field/codeaf/internal/automation"
	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
)

func TestBriefZoneCrossFactoryReadAndClear(t *testing.T) {
	for _, scenario := range []string{"switch", "delayed-read-after-clear", "sign-out", "app-start", "failed-read", "backup-restore", "stale-clear", "rollout"} {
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
						if scenario == "stale-clear" && r.Method == http.MethodPut {
							if puts.Add(1) == 1 && r.Header.Get("If-Match") != "3" {
								w.WriteHeader(http.StatusBadRequest)
								return
							}
							if r.Header.Get("If-Match") != "4" {
								w.WriteHeader(http.StatusPreconditionFailed)
								return
							}
							orgJSON(w, 200, map[string]any{"handle": "member", "time_zone": "", "rev": 5})
							return
						}
						if scenario == "stale-clear" {
							orgJSON(w, 200, map[string]any{"handle": "member", "time_zone": zone, "rev": 4})
							return
						}
						if restored.Load() {
							orgJSON(w, 200, map[string]any{"handle": "member", "time_zone": "Asia/Kolkata", "rev": 3})
							return
						}
						if r.Method == http.MethodPut {
							if scenario == "rollout" {
								orgJSON(w, 200, map[string]any{"handle": "member", "time_zone": "", "rev": 4})
								return
							}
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
							if scenario == "rollout" {
								orgJSON(w, 200, map[string]any{"time_zone": zone, "rev": 3})
								return
							}
						}
						rev := 1
						if scenario == "backup-restore" {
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
				restored.Store(true)
				var pref factory.PersonTimeZone
				wire.must("org.people.time_zone_get", map[string]any{"connection": a}, &pref)
				if pref.Rev != 3 || pref.TimeZone != "Asia/Kolkata" || automation.BriefTimeZone(automationsRoot()).String() != pref.TimeZone {
					t.Fatalf("expected restored Factory preference, got %+v", pref)
				}
				return
			}
			if scenario == "stale-clear" {
				_, code, _ := wire.call("org.people.time_zone_set", map[string]any{"connection": a, "time_zone": "", "rev": 3})
				if code != appwire.CodeConflict || puts.Load() != 1 || automation.BriefTimeZone(automationsRoot()).String() != "America/Toronto" {
					t.Fatalf("expected a single rejected PUT and unchanged zone, got %q in %d PUTs", code, puts.Load())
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
			} else if scenario == "delayed-read-after-clear" || scenario == "rollout" {
				failMe.Store(true)
				expected := 1
				if scenario == "rollout" {
					expected = 3
				}
				wire.must("org.people.time_zone_set", map[string]any{"connection": a, "time_zone": "", "rev": expected}, nil)
				want = time.Local.String()
			} else {
				b := connect("Asia/Kolkata", false)
				wire.must("org.people.time_zone_get", map[string]any{"connection": b}, nil)
			}
			close(release)
			err := <-done
			if scenario != "sign-out" {
				if reply, ok := err.(*appwire.Error); !ok || reply.Code != appwire.CodeConflict {
					t.Fatalf("delayed GET should report a conflict, got %v", err)
				}
			}
			if got := automation.BriefTimeZone(automationsRoot()).String(); got != want {
				t.Fatalf("delayed Factory A GET activated %q, want %q", got, want)
			}
		})
	}
}
