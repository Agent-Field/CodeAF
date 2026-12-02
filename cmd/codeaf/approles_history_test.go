package main

import (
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
	keepRoleVersion(&r, before, at)
	if r.Version != 2 || len(r.History) != 1 || r.History[0].Instructions != "write" || r.History[0].Version != 1 || !r.History[0].At.Equal(at) {
		t.Fatalf("after one change: %+v", r)
	}
	same := r
	keepRoleVersion(&r, same, at)
	if r.Version != 2 || len(r.History) != 1 {
		t.Fatalf("a change of nothing kept a version: %+v", r)
	}
}
