package main

import (
	"strings"
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/appwire"
)

// A role keeps one version per save that changed something, naming the fields
// and the person's reason; a save that changed nothing keeps none.
func TestRoleKeepsAVersionPerChange(t *testing.T) {
	r := appwire.Role{Name: "Reviewer", Instructions: "a", Version: 1}
	was := r
	r.Instructions, r.Effort = "b", "high"
	recordRoleChange(&r, was, "ask before logins", time.Unix(10, 0))
	if r.Version != 2 || len(r.History) != 1 || r.History[0].Reason != "ask before logins" || len(r.History[0].Changed) != 2 {
		t.Fatalf("role = %+v", r)
	}
	recordRoleChange(&r, r, "", time.Unix(20, 0))
	if r.Version != 2 || len(r.History) != 1 {
		t.Fatalf("an empty save kept a version: %+v", r)
	}
}

// A change keeps the version it replaced; a change that moves nothing does not.
func TestARoleChangeKeepsTheVersionItReplaced(t *testing.T) {
	r := appwire.Role{Name: "Writer", Instructions: "write", Version: 1}
	before := r
	r.Instructions = "write shorter"
	at := time.Unix(100, 0)
	keepRoleVersion(&r, before, at, "")
	if r.Version != 2 || len(r.History) != 1 || r.History[0].Instructions != "write" || r.History[0].Version != 1 || !r.History[0].At.Equal(at) {
		t.Fatalf("after one change: %+v", r)
	}
	same := r
	keepRoleVersion(&r, same, at, "")
	if r.Version != 2 || len(r.History) != 1 {
		t.Fatalf("a change of nothing kept a version: %+v", r)
	}
}

// roles.update's reason is kept on the version the change replaced, and a
// reason over 200 bytes is refused before anything is saved.
func TestARoleChangeKeepsItsReason(t *testing.T) {
	backend, _, _, _ := crewBackend(t)
	made, err := backend.RoleCreate(appwire.RoleCreate{Name: "Writer", Instructions: "write"})
	if err != nil {
		t.Fatal(err)
	}
	id := made.Role.ID
	long, shorter := strings.Repeat("x", appwire.RoleReasonMost+1), "write shorter"
	if _, err := backend.RolePatch(appwire.RolePatch{ID: id, Instructions: &shorter, Reason: long}); err == nil {
		t.Fatal("a reason over the cap was taken")
	}
	if got := backend.roleNamed(id); got == nil || got.Instructions != "write" || len(got.History) != 0 {
		t.Fatalf("a refused change was saved: %+v", got)
	}
	got, err := backend.RolePatch(appwire.RolePatch{ID: id, Instructions: &shorter, Reason: " too wordy "})
	if err != nil {
		t.Fatal(err)
	}
	if h := got.Role.History; len(h) != 1 || h[0].Reason != "too wordy" || h[0].Instructions != "write" {
		t.Fatalf("history after a change with a reason: %+v", h)
	}
}
