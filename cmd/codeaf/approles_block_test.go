package main

import (
	"encoding/json"
	"sync"
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/appwire"
	"github.com/Agent-Field/codeaf/internal/session"
)

// A role saved as Block starts a chat whose gate refuses every call the
// rules do not name, before its first turn runs.
func TestRoleSavedAsBlockStartsAChatThatBlocks(t *testing.T) {
	rec := newAppRecorder()
	conv := &postureConversation{fakeConversation: fakeConversation{script: []session.Event{{Kind: session.EventTurnDone}}}}
	var mu sync.Mutex
	var opens, releases int
	open := fakeOpener(&conv.fakeConversation, &opens, &releases, &mu)
	b := newFakeBackend(rec, func(ask appOpenAsk) (*appConn, error) {
		c, err := open(ask)
		if c != nil {
			c.Conv = conv
		}
		return c, err
	})
	b.profileDir = t.TempDir()
	defer b.Close()
	raw, _ := json.Marshal(map[string]any{"name": "Reader", "instructions": "Read only.", "posture": "Deny"})
	value, err := appwire.Call(b, "roles.create", raw)
	if err != nil {
		t.Fatal(err)
	}
	role := value.(*appwire.RoleResult).Role
	if role.Posture != session.PostureDeny {
		t.Fatalf("saved posture %q", role.Posture)
	}
	ask, _ := json.Marshal(map[string]any{"id": role.ID, "ask": map[string]any{"text": "Look around"}})
	if _, err := appwire.Call(b, "roles.start", ask); err != nil {
		t.Fatal(err)
	}
	rec.waitFor(t, 5*time.Second, appTurnDone)
	conv.mu.Lock()
	defer conv.mu.Unlock()
	if conv.posture != session.PostureDeny {
		t.Fatalf("started chat posture %q", conv.posture)
	}
	// The chat's own dial still refuses Block: it stays a role's saved setup.
	set, _ := json.Marshal(map[string]any{"id": "x", "posture": "deny"})
	if _, err := appwire.Call(b, "agents.set_approval_posture", set); err == nil {
		t.Fatal("agents.set_approval_posture took deny")
	}
}
