package main

import (
	"errors"
	"os"
	"path/filepath"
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

// A NEW CHAT'S FOLDER IS ONE PROJECT'S (review of PR 3170): only the home
// folder itself was refused, so the disk's root or the folder home folders are
// in (and a link to either) could hold a new chat, and a file got a raw error.
// A chat whose kept folder is gone says that in a word the desk can act on,
// instead of a raw error on every send.
func TestOrgLocalFolderRefusesBroadFoldersAndSaysAMissingOne(t *testing.T) {
	parent := t.TempDir()
	home := filepath.Join(parent, "me")
	if err := os.Mkdir(home, 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	code := func(err error) string {
		var wire *appwire.Error
		if errors.As(err, &wire) {
			return wire.Code
		}
		return ""
	}
	link := filepath.Join(t.TempDir(), "root")
	if err := os.Symlink("/", link); err != nil {
		t.Fatal(err)
	}
	for _, broad := range []string{"/", parent, link} {
		for _, resumed := range []bool{false, true} {
			if _, _, err := orgLocalFolder(broad, resumed); err == nil || code(err) != appwire.CodeConflict {
				t.Fatalf("%s (resumed %v) is a project folder: %v", broad, resumed, err)
			}
		}
	}
	file := filepath.Join(t.TempDir(), "notes.md")
	if err := os.WriteFile(file, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := orgLocalFolder(file, false); code(err) != appwire.CodeBadParams {
		t.Fatalf("a file as a new chat's folder: %v", err)
	}
	gone := filepath.Join(t.TempDir(), "gone")
	if _, _, err := orgLocalFolder(gone, false); code(err) != appwire.CodeBadParams {
		t.Fatalf("a new chat in a folder that does not exist: %v", err)
	}
	for _, kept := range []string{gone, file} {
		if _, _, err := orgLocalFolder(kept, true); code(err) != appwire.CodeFolderMissing || !strings.Contains(err.Error(), kept) {
			t.Fatalf("a chat whose kept folder %s is gone: %v", kept, err)
		}
	}
	if dir, warning, err := orgLocalFolder("", true); err != nil || !warning || dir != home {
		t.Fatalf("an agent kept before folders were chosen: %s %t %v", dir, warning, err)
	}
	project := filepath.Join(home, "project")
	if err := os.Mkdir(project, 0o700); err != nil {
		t.Fatal(err)
	}
	if dir, warning, err := orgLocalFolder(project, false); err != nil || warning || dir != project {
		t.Fatalf("a project folder in the home folder: %s %t %v", dir, warning, err)
	}
}
