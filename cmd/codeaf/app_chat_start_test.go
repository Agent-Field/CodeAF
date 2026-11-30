package main

import (
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/appwire"
)

func TestRemoteChatStartRechecksTypeAndBindsApprovalToTheOrigin(t *testing.T) {
	p := appwire.ChatStartParams{Destination: "dev_host", Text: "Say hello", Model: "test/model"}
	now := time.Now()
	b := &appBackend{now: func() time.Time { return now }, chatStartQuotes: map[string]appChatQuote{
		"approval": {digest: chatStartDigest("dev_origin", p), expires: now.Add(time.Minute), used: true, cell: "chat"},
	}}
	p.Approval = "approval"
	allow := func() bool { return true }
	result, err := b.acceptChatStart(t.Context(), "dev_origin", p, allow)
	if err != nil || result.Cell != "chat" {
		t.Fatalf("replay = %+v, %v", result, err)
	}
	if _, err := b.acceptChatStart(t.Context(), "dev_other", p, allow); err == nil {
		t.Fatal("another paired device used the approval")
	}
	if _, err := b.acceptChatStart(t.Context(), "dev_origin", p, func() bool { return false }); err == nil {
		t.Fatal("a revoked Type grant still allowed the request")
	}
}
