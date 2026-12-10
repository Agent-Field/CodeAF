package serve

import (
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory/api"
)

func TestMemberListChecksSessionsOutsideSessionLock(t *testing.T) {
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	h := &Handler{sessions: &accessSessions{ids: map[string]accessSession{
		"one": {profile: &api.Profile{Handle: "sam"}, expires: now.Add(time.Hour), created: now},
	}}}
	checks := 0
	h.sessions.now = func() time.Time {
		checks++
		if !h.sessions.mu.TryLock() {
			t.Error("member session check holds the global session lock")
		} else {
			h.sessions.mu.Unlock()
		}
		return now
	}
	members := h.memberList()
	if len(members) != 1 || members[0].Handle != "sam" || members[0].Sessions != 1 {
		t.Fatalf("members = %+v", members)
	}
	if checks == 0 {
		t.Fatal("did not check session expiry")
	}
}
