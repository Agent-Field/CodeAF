package main

import (
	"strings"
	"testing"

	"github.com/Agent-Field/codeaf/internal/session"
)

func TestRoleChatTextKeepsOnlyThePersonAndTheAgent(t *testing.T) {
	text := roleChatText([]session.DisplayEntry{
		{Role: "user", Text: "Review my Go diff strictly"},
		{Role: "tool", Text: "git diff output"},
		{Role: "user", Text: "wake up", ForModel: true},
		{Role: "assistant", Text: "Found two races"},
	})
	if text != "Person: Review my Go diff strictly\n\nAgent: Found two races" {
		t.Fatalf("excerpt = %q", text)
	}
	long := roleChatText([]session.DisplayEntry{{Role: "user", Text: strings.Repeat("a", roleChatMost)}, {Role: "assistant", Text: "newest"}})
	if !strings.HasSuffix(long, "Agent: newest") || len(long) > roleChatMost {
		t.Fatalf("long chat kept %d bytes", len(long))
	}
	if brief := roleBriefFromChat("", "Person: hi"); !strings.Contains(brief, "Person: hi") || strings.HasPrefix(brief, "\n") {
		t.Fatalf("brief = %q", brief)
	}
}
