package main

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/session"
	teamstore "github.com/Agent-Field/codeaf/internal/teams"
)

// A CREW SAYS WHEN IT LAST DID ANYTHING, on its read and its list: the latest
// of a line on its log and a member's conversation changing, so the person
// can find the crews that have been quiet for a week.
func TestAppCrewSaysWhenItLastDidAnything(t *testing.T) {
	conv := &fakeConversation{script: []session.Event{{Kind: session.EventTurnDone}}}
	backend, _, manager, id := crewBackendOn(t, conv)
	base := time.Now().Add(time.Hour).UTC().Truncate(time.Second)
	read := func(want time.Time) {
		t.Helper()
		got, err := backend.CrewGet(id)
		if err != nil || got.LastActivityAt == nil || !got.LastActivityAt.Equal(want) {
			t.Fatalf("the crew's last activity = %v %v, want %v", got.LastActivityAt, err, want)
		}
		list, err := backend.CrewList(false)
		if err != nil || len(list) != 1 || list[0].LastActivityAt == nil || !list[0].LastActivityAt.Equal(want) {
			t.Fatalf("the list's last activity = %+v %v, want %v", list, err, want)
		}
	}
	backend.locked(func() {
		backend.agentLocked(manager.ID).view.UpdatedAt = base.Add(-time.Hour)
		backend.agentLocked("b0b0b0b0").view.UpdatedAt = base
	})
	read(base)

	logged := base.Add(time.Minute)
	if err := teamstore.AppendTraffic(backend.profileDir, id, teamstore.Entry{Kind: teamstore.KindNote, From: teamstore.FromManager, To: "web", Text: "check it", At: logged}); err != nil {
		t.Fatal(err)
	}
	read(logged)

	later := logged.Add(time.Minute)
	backend.locked(func() { backend.agentLocked("b0b0b0b0").view.UpdatedAt = later })
	read(later)
	got, _ := backend.CrewGet(id)
	if raw, _ := json.Marshal(got); !strings.Contains(string(raw), `"last_activity_at":"`+later.Format(time.RFC3339)+`"`) {
		t.Fatalf("the wire = %s", raw)
	}
}
