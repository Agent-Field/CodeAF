package main

import (
	"strings"
	"testing"

	"github.com/Agent-Field/codeaf/internal/appwire"
	"github.com/Agent-Field/codeaf/internal/factory/api"
)

func TestOrgLocalTaskQuoteBindsSharedContextSeparatelyFromDraft(t *testing.T) {
	turn := appwire.OrgChatLocalTurn{Connection: "org", ID: "ws", Chat: "chat", Text: "My draft"}
	before := orgLocalDigest(turn, "model", turn.Text+orgLocalProjectContext(turn.TaskPages))
	turn.TaskPages = []api.TaskContextPage{{ID: "overview", Title: "Overview", Markdown: "No installations."}}
	prompt := turn.Text + orgLocalProjectContext(turn.TaskPages)
	if !strings.Contains(prompt, "Overview") || !strings.Contains(prompt, "No installations.") || turn.Text != "My draft" {
		t.Fatalf("prompt = %q, draft = %q", prompt, turn.Text)
	}
	approved := orgLocalDigest(turn, "model", prompt)
	if approved == before {
		t.Fatal("the same approval would allow document context to change")
	}
	turn.TaskPages = nil
	if got := orgLocalDigest(turn, "model", turn.Text+orgLocalProjectContext(turn.TaskPages)); got != before || got == approved {
		t.Fatal("the approval with the document survived its removal")
	}
}
