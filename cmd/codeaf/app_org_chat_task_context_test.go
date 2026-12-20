package main

import (
	"context"
	"crypto/sha256"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/appwire"
	"github.com/Agent-Field/codeaf/internal/factory/api"
)

func TestOrgLocalTaskApprovalReplaysTheStartedAgentAfterEvidenceChanges(t *testing.T) {
	now := time.Now()
	b := &appBackend{now: func() time.Time { return now }}
	turn := appwire.OrgChatLocalTurn{Connection: "org", ID: "ws", Chat: "chat", Signer: "first-signer", Text: "My draft"}
	message := orgLocalDigest(turn, "model")
	priced := sha256.Sum256([]byte("initial evidence"))
	changed := sha256.Sum256([]byte("no evidence"))
	quote, err := b.keepChatQuoteWithEvidence(message, priced, 0.01)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := b.takeChatQuote(quote.Approval, message, changed); err == nil {
		t.Fatal("unstarted turn accepted changed evidence")
	}
	if _, err := b.takeChatQuote(quote.Approval, message, priced); err != nil {
		t.Fatal(err)
	}
	b.finishChatStartQuote(quote.Approval, "started-agent")
	if receipt, err := b.takeChatQuote(quote.Approval, message, changed); err != nil || receipt.cell != "started-agent" {
		t.Fatalf("receipt = %+v (%v)", receipt, err)
	}
	turn.Signer = "second-signer"
	if _, err := b.takeChatQuote(quote.Approval, orgLocalDigest(turn, "model"), priced); err == nil {
		t.Fatal("another signer replayed an earlier approval")
	}
}

func TestOrgLocalTaskReaderKeepsOnlyStillApprovedPages(t *testing.T) {
	original := []api.TaskContextPage{
		{ID: "overview", Title: "Overview", Markdown: "Keep this."},
		{ID: "reference", Title: "Reference", Markdown: "First evidence."},
	}
	current := append([]api.TaskContextPage(nil), original...)
	var denied error
	turn := appwire.OrgChatLocalTurn{
		TaskPages:     original,
		ReadTaskPages: func(context.Context) ([]api.TaskContextPage, error) { return current, denied },
	}
	read := orgLocalEvidenceReader(turn)
	if got := read(t.Context()); !strings.Contains(got, "First evidence.") {
		t.Fatalf("missing initially approved page: %q", got)
	}
	current = []api.TaskContextPage{
		original[0],
		{ID: "reference", Title: "Reference", Markdown: "A newer edit."},
		{ID: "new", Title: "New", Markdown: "New sharing."},
	}
	if got := read(t.Context()); !strings.Contains(got, "Keep this.") || strings.Contains(got, "First evidence.") ||
		strings.Contains(got, "A newer edit.") || strings.Contains(got, "New sharing.") {
		t.Fatalf("evidence after sharing changed: %q", got)
	}
	denied = errors.New("the signer changed")
	if got := read(t.Context()); got != "" {
		t.Fatalf("evidence after a refused read: %q", got)
	}
}

func TestOrgLocalTaskReaderCannotPromoteContentOutsideTheQuote(t *testing.T) {
	original := []api.TaskContextPage{
		{ID: "long", Title: "Long", Markdown: strings.Repeat("a", 49<<10)},
		{ID: "late", Title: "Late", Markdown: "Outside the initial budget."},
	}
	if strings.Contains(privateProjectEvidence(original), "Outside the initial budget.") {
		t.Fatal("fixture did not fill the quote")
	}
	read := orgLocalEvidenceReader(appwire.OrgChatLocalTurn{
		TaskPages:     original,
		ReadTaskPages: func(context.Context) ([]api.TaskContextPage, error) { return original[1:], nil },
	})
	if evidence := read(t.Context()); evidence != "" {
		t.Fatalf("a later page entered the request after the earlier one was withdrawn: %q", evidence)
	}
}

func TestOrgLocalKeepsNamedPersonaWithoutProjectPages(t *testing.T) {
	turn := appwire.OrgChatLocalTurn{Persona: "You are Tester."}
	read := orgLocalEvidenceReader(turn)
	if read == nil || read(context.Background()) != turn.Persona {
		t.Fatal("a named agent lost its role outside a project")
	}
}
