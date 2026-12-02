package main

import (
	"testing"

	"github.com/Agent-Field/codeaf/internal/appwire"
)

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
