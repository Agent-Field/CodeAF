package main

import (
	"context"
	"net/http"
	"net/http/httptest"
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
