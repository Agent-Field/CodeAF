package connect

import (
	"testing"
	"time"
)

// Use counts distinct chats, keeps the latest folder first, and is nil for a
// connector nothing used.
func TestNoteUseCountsChatsAndFolders(t *testing.T) {
	m, err := NewManager(t.TempDir(), nil)
	if err != nil {
		t.Fatal(err)
	}
	at := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	for _, c := range []struct{ chat, folder string }{{"c1", "/w/a"}, {"c2", "/w/b"}, {"c1", "/w/a"}} {
		if err := m.NoteUse("github", c.chat, c.folder, at); err != nil {
			t.Fatal(err)
		}
	}
	use := m.Use("github")
	if use == nil || use.Chats != 2 || len(use.Folders) != 2 || use.Folders[0] != "/w/a" || !use.LastUsedAt.Equal(at) {
		t.Fatalf("use = %+v", use)
	}
	if m.Use("gmail") != nil {
		t.Fatal("an unused connector has use")
	}
}
