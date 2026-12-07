package store

import (
	"path/filepath"
	"testing"
)

func TestMessageRefsAreKeptPerSessionOldestFirst(t *testing.T) {
	s := openTestStore(t, filepath.Join(t.TempDir(), "brain.db"))
	for _, ref := range []struct {
		seq     int64
		session string
		key     string
	}{{7, "chat-a", "k2"}, {3, "chat-a", "k1"}, {5, "chat-b", "k1"}} {
		if err := s.NoteMessageRef(ref.seq, ref.session, ref.key); err != nil {
			t.Fatal(err)
		}
	}
	refs, err := s.MessageRefs("chat-a")
	if err != nil {
		t.Fatal(err)
	}
	if len(refs) != 2 || refs[0] != (MessageRef{Seq: 3, Key: "k1"}) || refs[1] != (MessageRef{Seq: 7, Key: "k2"}) {
		t.Fatalf("refs = %+v", refs)
	}
	if err := s.NoteMessageRef(0, "chat-a", "k"); err == nil {
		t.Fatal("seq 0 was accepted")
	}
}
