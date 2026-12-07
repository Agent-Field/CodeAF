package main

import "testing"

func TestSkillDraftNameFoldsToASkillName(t *testing.T) {
	for in, want := range map[string]string{
		"Release Checklist":   "release-checklist",
		"  webhook__retries ": "webhook-retries",
		"Ünïcode & co!":       "ncode-co",
		"":                    "",
	} {
		if got := skillDraftName(in); got != want {
			t.Errorf("skillDraftName(%q) = %q, want %q", in, got, want)
		}
	}
}
