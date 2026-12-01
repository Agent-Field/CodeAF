package main

import (
	"net/http"
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/automation"
	"github.com/Agent-Field/codeaf/internal/factory"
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
