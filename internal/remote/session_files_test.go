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
