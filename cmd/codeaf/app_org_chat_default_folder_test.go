package main

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/Agent-Field/codeaf/internal/appwire"
	"github.com/Agent-Field/codeaf/internal/home"
)

// THE FOLDER IS THE ONE THE DESK PROPOSES, TO THE CHARACTER. The want values
// were computed by the desk's own code: the window's homeKeyOf and
// JSON.stringify (state/homeStorage.ts, state/projectFolder.ts) run under node,
// and the serde_json and sha256 of crates/core's project_folder.rs run under
// cargo for the first and last rows, quotes, control characters, line
// separators and characters outside the basic plane included.
func TestARunnerChatsDefaultFolderIsTheOneTheDeskProposes(t *testing.T) {
	for _, c := range []struct {
		engineHome, id, connection, signer, project, key, want string
	}{
		{"/Users/someone/.codeaf", "12345678-1700000000123456789", "org-conn", "sam", "ws_42", "project#1pgk9ty", "Project-1ee74fc9bccf1c6f"},
		{"/Users/someone/.codeaf", "", "org-conn", "sam", "ws_42", "project", "Project-8ead2e60b6a77932"},
		{"/data/codeaf-home", "", "org-conn", "sam", "ws_42", "project#r7vb27", "Project-f9fbb43960603ec8"},
		{"/Users/Zoë/.codeaf 🚀", "99-0", "a\"b\\c\nd\te\u0001f\u007f<&> ", "zoë 🙂", "ws/\"x\"", "project#2t25uc", "Project-f91d706152a23580"},
	} {
		if key := orgLocalHomeKey("project", c.engineHome, c.id); key != c.key {
			t.Errorf("home key for %q/%q = %q, want the window's %q", c.engineHome, c.id, key, c.key)
		}
		if got := orgLocalProjectPart(c.engineHome, c.id, c.connection, c.signer, c.project); got != c.want {
			t.Errorf("folder for %q = %q, want the desk's %q", c.project, got, c.want)
		}
	}
	// A project it cannot name is never given a shared folder.
	for _, missing := range [][4]string{{"", "org", "sam", "ws"}, {"/h/.codeaf", "", "sam", "ws"}, {"/h/.codeaf", "org", "", "ws"}, {"/h/.codeaf", "org", "sam", ""}} {
		if got := orgLocalProjectPart(missing[0], "1-2", missing[1], missing[2], missing[3]); got != "" {
			t.Errorf("an unnamed project got the folder %q", got)
		}
	}
}

// THE ENGINE HOME'S IDENTITY IS READ AS THE DESK READS IT: inode, a dash, the
// birth time in nanoseconds (0 where the file system keeps none).
func TestTheEngineHomesIdentityIsTheDesks(t *testing.T) {
	if runtime.GOOS != "darwin" && runtime.GOOS != "linux" {
		t.Skip("the desk reads an inode only on unix")
	}
	dir := t.TempDir()
	id := orgLocalHomeIdentity(dir)
	ino, born, ok := strings.Cut(id, "-")
	if !ok || ino == "" || born == "" || strings.Trim(ino+born, "0123456789") != "" {
		t.Fatalf("identity %q is not inode-birth", id)
	}
	if orgLocalHomeIdentity(dir) != id {
		t.Fatal("the same folder read twice is two identities")
	}
	if err := os.Remove(dir); err != nil {
		t.Fatal(err)
	}
	if got := orgLocalHomeIdentity(dir); got != "" {
		t.Fatalf("a missing folder has the identity %q", got)
	}
}

// AN OLDER DESK'S NEW RUNNER CHAT, WHICH NAMES NO FOLDER, RUNS IN ITS PROJECT'S
// FOLDER: made private, never the home folder, and the same folder for the
// quote and its approval. It used to be refused ("choose a local project folder
// before sending") on every send, so such a desk could start no runner chat at
// all.
func TestAnOlderDesksRunnerChatWithNoFolderRunsInItsProjectsFolder(t *testing.T) {
	root := t.TempDir()
	user := filepath.Join(root, "me")
	if err := os.Mkdir(user, 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", user)
	t.Setenv("USERPROFILE", user)
	t.Setenv(home.EnvVar, filepath.Join(root, "state"))
	if err := os.MkdirAll(home.Dir(), 0o700); err != nil {
		t.Fatal(err)
	}
	b := newFakeBackend(newAppRecorder(), nil)
	defer b.Close()
	turn := appwire.OrgChatLocalTurn{
		Connection: "org-conn", ID: "ws_42", Chat: "chat-1", Model: "openrouter/some-model", Text: "plan the launch",
		Signer: "sam", CheckSigner: func() error { return nil },
	}
	want := filepath.Join(user, "WorkAF", "Projects",
		orgLocalProjectPart(strings.TrimSpace(home.Dir()), orgLocalHomeIdentity(home.Dir()), "org-conn", "sam", "ws_42"))

	_, err := b.RunOrgChatLocal(turn)
	// This engine has no priced model, so the quote stops at the price: past
	// the folder, which is what was refused.
	var wire *appwire.Error
	if !errors.As(err, &wire) || wire.Code != appwire.CodeBadParams || !strings.Contains(wire.Message, "choose a model") {
		t.Fatalf("a new chat with no folder answered %v, want it past the folder and stopped at the price", err)
	}
	info, err := os.Lstat(want)
	if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		t.Fatalf("the project's folder %s was not made: %v", want, err)
	}
	if runtime.GOOS != "windows" && info.Mode().Perm() != 0o700 {
		t.Errorf("the project's folder is %v, want it private", info.Mode().Perm())
	}
	named, err := orgLocalTurnFolder(turn, false)
	if err != nil || named != want {
		t.Fatalf("the turn's folder = %q (%v), want %q", named, err, want)
	}
	folder, isHome, err := orgLocalFolder(named, false)
	if err != nil || isHome || folder != want {
		t.Fatalf("the folder the turn runs in = %q home %v (%v)", folder, isHome, err)
	}
	if again, err := orgLocalTurnFolder(turn, false); err != nil || again != want {
		t.Fatalf("the approval's folder = %q (%v), want the quote's %q", again, err, want)
	}
	// A desk that names a folder keeps today's rules: the home folder is refused.
	chosen := turn
	chosen.Workspace = user
	if _, err := b.RunOrgChatLocal(chosen); !errors.As(err, &wire) || wire.Code != appwire.CodeConflict {
		t.Fatalf("a new chat naming the home folder answered %v", err)
	}
}

// A LINK ON THE WAY IS NEVER FOLLOWED: a projects folder that is a link to the
// home folder refuses the new chat rather than run it there.
func TestARunnerChatsDefaultFolderFollowsNoLink(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("links need privileges on windows")
	}
	root := t.TempDir()
	user := filepath.Join(root, "me")
	if err := os.MkdirAll(filepath.Join(user, "WorkAF"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(user, filepath.Join(user, "WorkAF", "Projects")); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", user)
	t.Setenv("USERPROFILE", user)
	turn := appwire.OrgChatLocalTurn{Connection: "org-conn", ID: "ws_42", Chat: "chat-1", Signer: "sam"}
	folder, err := orgLocalTurnFolder(turn, false)
	var wire *appwire.Error
	if err == nil || !errors.As(err, &wire) || wire.Code != appwire.CodeConflict {
		t.Fatalf("a linked projects folder gave the chat %q (%v)", folder, err)
	}
}
