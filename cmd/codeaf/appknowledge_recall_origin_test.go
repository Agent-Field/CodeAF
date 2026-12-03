package main

import (
	"testing"

	"github.com/Agent-Field/codeaf/internal/appwire"
	"github.com/Agent-Field/codeaf/internal/knowledge"
)

// A RECALL CITATION FROM A CHAT IS NAMED BY THE CHAT'S TITLE, as this engine
// knows it; a file keeps the name its source recorded.
func TestRecallCitationNamesItsChatByTitle(t *testing.T) {
	b := newFakeBackend(newAppRecorder(), nil)
	t.Cleanup(func() { _ = b.Close() })
	b.locked(func() { b.agentLocked("chat-a").view.Title = "Refund thread" })
	page := knowledge.PageDetail{
		Page: knowledge.Page{ID: "refunds", Sections: []knowledge.Section{{Heading: "Timing", Paragraphs: []knowledge.Paragraph{
			{Text: "Refunds take 72 hours.", Evidence: []knowledge.Evidence{{Source: "a"}}},
			{Text: "Receipts are kept.", Evidence: []knowledge.Evidence{{Source: "f"}}},
		}}}},
		Sources: map[string]knowledge.SourceLocation{
			"a": {Session: "chat-a", ID: "a", Role: "user", Kind: "chat"},
			"f": {Session: "workstream:ws", ID: "f", Role: "user", Kind: "file", Title: "Policy.md"},
		},
	}
	out := appwire.RecallResult{Citations: []appwire.RecallCitation{
		{Page: "refunds", SectionID: "s1", Quote: "72 hours"},
		{Page: "refunds", SectionID: "s1", Quote: "Receipts are kept"},
	}}
	b.citeOrigins(&out, map[string]knowledge.PageDetail{"refunds": page})
	if c := out.Citations[0]; c.OriginKind != "chat" || c.Origin != "chat-a" || c.OriginTitle != "Refund thread" || c.Role != "user" {
		t.Fatalf("chat citation = %+v", c)
	}
	if c := out.Citations[1]; c.OriginKind != "file" || c.OriginTitle != "Policy.md" || c.Origin != "" {
		t.Fatalf("file citation = %+v", c)
	}
}
