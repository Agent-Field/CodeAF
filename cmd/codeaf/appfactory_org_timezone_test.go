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

func TestOrgMemberTimeZoneReachesTheBriefClock(t *testing.T) {
	t.Setenv("CODEAF_HOME", t.TempDir())
	org, wire, id := attachOrg(t)
	org.mu.Lock()
	org.answer = func(method, uri string) (int, any) {
		if uri != "/v1/me/time-zone" {
			return 0, nil
		}
		if method == http.MethodGet {
			return http.StatusOK, factory.PersonTimeZone{TimeZone: "America/Toronto", Rev: 3}
		}
		return http.StatusOK, factory.PersonTimeZone{Rev: 4}
	}
	org.mu.Unlock()

	wire.must("org.people.time_zone_get", map[string]any{"connection": id}, nil)
	if got := automation.BriefTimeZone(automationsRoot()).String(); got != "America/Toronto" {
		t.Fatalf("clock got %q after the confirmed member profile read", got)
	}
	wire.must("org.people.time_zone_set", map[string]any{"connection": id, "time_zone": "", "rev": 3}, nil)
	if got := automation.BriefTimeZone(automationsRoot()); got != time.Local {
		t.Fatalf("clock got %v after clearing the preference", got)
	}
}

func TestDelayedOrgMemberTimeZoneReadCannotUndoClear(t *testing.T) {
	t.Setenv("CODEAF_HOME", t.TempDir())
	waiting, release := make(chan struct{}), make(chan struct{})
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/me/time-zone":
			if r.Method == http.MethodGet {
				close(waiting)
				select {
				case <-release:
				case <-r.Context().Done():
					return
				}
				orgJSON(w, 200, map[string]any{"handle": "santosh", "time_zone": "America/Toronto", "rev": 3})
				return
			}
			orgJSON(w, 200, map[string]any{"handle": "santosh", "time_zone": "", "rev": 4})
		default:
			orgJSON(w, 200, map[string]any{"handle": "santosh", "mode": "team", "contract": api.Contract, "factory": api.Factory{Name: "Acme"}})
		}
	}))
	defer server.Close()
	defer cancel()
	wire := newFactoryWire(t, testFactoryHub(t))
	var conn appwire.FactoryConnection
	wire.must("factory.attach", map[string]any{"url": server.URL, "token": testHostToken}, &conn)
	var read factory.PersonTimeZone
	readDone := make(chan error, 1)
	go func() {
		readDone <- wire.backend.FactoryOrgCall(ctx, conn.ID, appwire.OrgRequest{Method: http.MethodGet, Path: "/v1/me/time-zone"}, &read)
	}()
	select {
	case <-waiting:
	case <-ctx.Done():
		t.Fatal("GET did not reach the server")
	}
	wire.must("org.people.time_zone_set", map[string]any{"connection": conn.ID, "time_zone": "", "rev": 3}, nil)
	close(release)
	if err := <-readDone; err != nil {
		t.Fatal(err)
	}
	if read.TimeZone != "" || read.Rev != 4 {
		t.Fatalf("delayed GET returned a superseded preference: %+v", read)
	}
	if got := automation.BriefTimeZone(automationsRoot()); got != time.Local {
		t.Fatalf("delayed GET restored %v after the member cleared it", got)
	}
}

func TestBriefZoneCrossFactoryReadAndClear(t *testing.T) {
	for _, scenario := range []string{"switch", "clear", "sign-out", "app-start"} {
		t.Run(scenario, func(t *testing.T) {
			t.Setenv("CODEAF_HOME", t.TempDir())
			waiting, release := make(chan struct{}), make(chan struct{})
			ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
			defer cancel()
			wire := newFactoryWire(t, testFactoryHub(t))
			var failMe atomic.Bool
			connect := func(zone string, block bool) string {
				var reads atomic.Int32
				server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					switch r.URL.Path {
					case "/v1/me/time-zone":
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
						orgJSON(w, 200, map[string]any{"handle": "member", "time_zone": zone, "rev": 1})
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
			if scenario == "clear" {
				failMe.Store(true)
				wire.must("org.people.time_zone_set", map[string]any{"connection": a, "time_zone": "", "rev": 1}, nil)
				if got := automation.BriefTimeZone(automationsRoot()); got != time.Local {
					t.Fatalf("clear left the old clock zone %v", got)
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
			go func() {
				defer cancel()
				done <- wire.backend.FactoryOrgCall(ctx, a, appwire.OrgRequest{Method: http.MethodGet, Path: "/v1/me/time-zone"}, &factory.PersonTimeZone{})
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
			} else {
				b := connect("Asia/Kolkata", false)
				wire.must("org.people.time_zone_get", map[string]any{"connection": b}, nil)
			}
			close(release)
			if err := <-done; err != nil && scenario != "sign-out" {
				t.Fatal(err)
			}
			if got := automation.BriefTimeZone(automationsRoot()).String(); got != want {
				t.Fatalf("delayed Factory A GET activated %q, want %q", got, want)
			}
		})
	}
}
