package main

import (
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/appwire"
)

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
