package main

import (
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/appwire"
	"github.com/Agent-Field/codeaf/internal/remote"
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

func TestRemoteChatStartApprovalBindsFolderAndUploadedBytes(t *testing.T) {
	folder := appCanonical(t.TempDir())
	p := appwire.ChatStartParams{
		Destination: "dev_host", Text: "Read the note", Model: "test/model", Folder: folder,
		Attachments: []appwire.AttachSource{{Kind: "file", Path: "note.txt"}},
	}
	original := remote.WireFile{Name: "note.txt", Bytes: []byte("approved note")}
	now := time.Now()
	b := &appBackend{now: func() time.Time { return now }, chatStartQuotes: map[string]appChatQuote{
		"approval": {digest: chatStartDigest("dev_origin", p, original), expires: now.Add(time.Minute), used: true, cell: "chat"},
	}}
	p.Approval = "approval"
	allow := func() bool { return true }
	changed := remote.WireFile{Name: original.Name, Bytes: []byte("different note")}
	if _, err := b.acceptChatStart(t.Context(), "dev_origin", p, allow, changed); wireCode(err) != appwire.CodeConflict {
		t.Fatalf("changed file accepted: %v", err)
	}
	p.Folder = t.TempDir()
	if _, err := b.acceptChatStart(t.Context(), "dev_origin", p, allow, original); wireCode(err) != appwire.CodeConflict {
		t.Fatalf("changed folder accepted: %v", err)
	}
	p.Folder = folder
	if _, err := b.acceptChatStart(t.Context(), "dev_origin", p, allow); wireCode(err) != appwire.CodeBadParams {
		t.Fatalf("file name without a matching upload accepted: %v", err)
	}
	got, err := b.acceptChatStart(t.Context(), "dev_origin", p, allow, original)
	if err != nil || got.Cell != "chat" {
		t.Fatalf("replay = %+v, %v", got, err)
	}
}
