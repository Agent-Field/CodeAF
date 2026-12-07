package main

import (
	"slices"
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/appwire"
)

// A role's skills are replaced whole, trimmed and deduplicated, an empty list
// clears them, and the change is kept on the role's history.
func TestRolePatchReplacesSkills(t *testing.T) {
	r := appwire.Role{ID: "role-1", Version: 1}
	was := r
	skills := []string{" review ", "review", "deploy"}
	applyRolePatch(&r, appwire.RolePatch{Skills: &skills})
	if !slices.Equal(r.Skills, []string{"review", "deploy"}) {
		t.Fatalf("skills = %v", r.Skills)
	}
	recordRoleChange(&r, was, "", time.Now())
	if r.Version != 2 || len(r.History) == 0 || !slices.Contains(r.History[len(r.History)-1].Changed, "skills") {
		t.Fatalf("history = %+v", r.History)
	}
	none := []string{}
	applyRolePatch(&r, appwire.RolePatch{Skills: &none})
	if r.Skills != nil {
		t.Fatalf("cleared skills = %v", r.Skills)
	}
	if err := (appwire.RoleSetup{Skills: make([]string, appwire.RoleSkillsMost+1)}).Check(); err == nil {
		t.Fatal("too many skills passed")
	}
}

// A ROLE'S SKILLS ARE CHECKED AGAINST THE CATALOG: a role turns on at most
// RoleSkillsMost skills, each a plain one-line name.
func TestARolesSkillsAreBoundedPlainNames(t *testing.T) {
	many := make([]string, appwire.RoleSkillsMost+1)
	for i := range many {
		many[i] = "s"
	}
	if err := (appwire.RoleSetup{Skills: many}).Check(); err == nil {
		t.Fatal("a role with too many skills was accepted")
	}
	if err := (appwire.RoleSetup{Skills: []string{"web\nsearch"}}).Check(); err == nil {
		t.Fatal("a two-line skill name was accepted")
	}
	if err := (appwire.RoleSetup{Skills: []string{"web-search", "cite"}}).Check(); err != nil {
		t.Fatalf("plain skills refused: %v", err)
	}
}
