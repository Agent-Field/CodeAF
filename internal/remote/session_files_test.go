package remote

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestSessionFilesStayInTheirWorkspace(t *testing.T) {
	dir := t.TempDir()
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	if _, err := addSessionFile(root, WireFile{Name: "notes.txt", Bytes: []byte("notes")}); err != nil {
		t.Fatal(err)
	}
	if _, err := addSessionFile(root, WireFile{Name: "notes.txt", Bytes: []byte("overwrite")}); err == nil {
		t.Fatal("upload silently overwrote a file")
	}
	raw, err := readSessionFile(root, "Uploads/notes.txt")
	var file FetchedFile
	if err != nil || json.Unmarshal(raw, &file) != nil || string(file.Bytes) != "notes" {
		t.Fatalf("download: %s, %v", raw, err)
	}
	outside := filepath.Join(t.TempDir(), "private.txt")
	if err := os.WriteFile(outside, []byte("not a session file"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := readSessionFile(root, outside); err == nil {
		t.Fatal("a session read a path outside the workspace")
	}
	if err := os.Symlink(outside, filepath.Join(dir, "outside")); err == nil {
		if _, err := readSessionFile(root, "outside"); err == nil {
			t.Fatal("a session read outside the workspace through a symlink")
		}
	}
}

// ADDING A FILE IS THE DRIVER'S, AS EVERY OTHER WRITE INTO A SESSION IS. A
// window that was attached and not typing could write 16 MB files into the
// session's Uploads folder without limit, where the same window's SubmitFiles
// was refused. Reading stays open to it. An organization's chat has no one
// keyboard, so its people add files beside each other, as they queue messages.
func TestOnlyTheDriverAddsASessionFile(t *testing.T) {
	file := WireFile{Name: "notes.txt", Bytes: []byte("notes")}
	e := engineOn(&fakeAgent{})
	e.Workspace = t.TempDir()
	sess := NewSession(e, true)
	driver, other := dialSession(t, sess), dialSession(t, sess)
	driver.hello(Hello{Version: Version, Surface: "driver"})
	if w := decode[Welcome](t, other.hello(Hello{Version: Version, Surface: "other", Back: true}).Payload); w.Driver.Yours {
		t.Fatal("the second window was handed the keyboard")
	}
	if frame := other.call(10, MethodSessionFileAdd, file); frame.Error == "" {
		t.Fatal("a window that is not typing added a file to the session")
	}
	if _, err := os.Stat(filepath.Join(e.Workspace, "Uploads", "notes.txt")); !os.IsNotExist(err) {
		t.Fatalf("the refused upload left a file: %v", err)
	}
	other.ok(11, MethodSessionFiles, ListDirArgs{Path: "."})
	driver.ok(10, MethodSessionFileAdd, file)
	if data, err := os.ReadFile(filepath.Join(e.Workspace, "Uploads", "notes.txt")); err != nil || string(data) != "notes" {
		t.Fatalf("the driver's upload = %q, %v", data, err)
	}

	org := engineOn(&fakeAgent{})
	org.Workspace, org.OrgSession = t.TempDir(), true
	shared := NewSession(org, true)
	bob, ann := dialSession(t, shared), dialSession(t, shared)
	bob.hello(Hello{Version: Version, Surface: "bob", OrgAuthor: "Bob Lee"})
	if w := decode[Welcome](t, ann.hello(Hello{Version: Version, Surface: "ann", OrgAuthor: "Ann Avery", Back: true}).Payload); w.Driver.Yours {
		t.Fatal("the second organization window was handed the keyboard")
	}
	ann.ok(10, MethodSessionFileAdd, file)
}
