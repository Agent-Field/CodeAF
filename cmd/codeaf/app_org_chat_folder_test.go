package main

import (
	"strings"
	"testing"

	"github.com/Agent-Field/codeaf/internal/appwire"
)

func TestOrgLocalApprovalBoundToTermsAndActualFolder(t *testing.T) {
	turn := appwire.OrgChatLocalTurn{Connection: "org", ID: "project", Chat: "chat", Workspace: "/tmp/project", Signer: "signed-in", Text: "work"}
	key := "secret"
	scope := orgLocalTerms(turn, "model", "runner", key)
	other := turn
	other.Workspace = "/tmp/new"
	if scope == orgLocalTerms(other, "model", "runner", key) || scope == orgLocalTerms(turn, "model", "different", key) ||
		scope == orgLocalTerms(turn, "different", "runner", key) || scope == orgLocalTerms(turn, "model", "runner", "another") ||
		strings.Contains(scope, key) || orgLocalDigest(turn, "model") == orgLocalDigest(other, "model") {
		t.Fatal("changing folder, computer, model or billing credentials must change approval scope")
	}
	other = turn
	other.Signer = "other"
	if scope == orgLocalTerms(other, "model", "runner", key) {
		t.Fatal("another signer inherited consent")
	}
	other = turn
	other.Text = "another send"
	if scope != orgLocalTerms(other, "model", "runner", key) || orgLocalDigest(turn, "model") == orgLocalDigest(other, "model") {
		t.Fatal("consent is per chat, one-shot approval is per message")
	}
}

func TestOrgLocalFolderCannotDefaultToHome(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	if _, _, err := orgLocalFolder("", false); err == nil {
		t.Fatal("empty workspace started in home")
	}
	if _, _, err := orgLocalFolder(home, false); err == nil {
		t.Fatal("new job started in home")
	}
	if dir, warning, err := orgLocalFolder(home, true); err != nil || !warning || dir != home {
		t.Fatalf("old session must disclose home: %s %t %v", dir, warning, err)
	}
	other := t.TempDir()
	if dir, warning, err := orgLocalFolder(other, false); err != nil || warning || dir != other {
		t.Fatalf("new session folder: %s %t %v", dir, warning, err)
	}
}
