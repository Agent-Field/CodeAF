package main

import (
	"testing"

	"github.com/Agent-Field/codeaf/internal/appwire"
	"github.com/Agent-Field/codeaf/internal/session"
	"github.com/Agent-Field/codeaf/internal/store"
)

func TestEntriesCarryTheSearchRowTheirMessageWasPostedAs(t *testing.T) {
	was := appMessageRefs
	t.Cleanup(func() { appMessageRefs = was })
	appMessageRefs = func(string) ([]store.MessageRef, error) {
		return []store.MessageRef{{Seq: 10, Key: "yes"}, {Seq: 11, Key: "ans"}, {Seq: 12, Key: "yes"}, {Seq: 13, Key: "lost"}, {Seq: 14, Key: "lost"}}, nil
	}
	items := []session.DisplayEntry{{DisplayExtras: &session.DisplayExtras{RefKey: "yes"}}, {DisplayExtras: &session.DisplayExtras{RefKey: "ans"}}, {}, {DisplayExtras: &session.DisplayExtras{RefKey: "yes"}}, {DisplayExtras: &session.DisplayExtras{RefKey: "lost"}}}
	entries := []appwire.Entry{{ID: "u0"}, {ID: "a0.0"}, {ID: "t0"}, {ID: "u1"}, {ID: "u2"}}
	appStampMessageSeqs("chat", entries, []int{0, 1, 2, 3, 4}, items)
	want := []int64{10, 11, 0, 12, 0}
	for i, entry := range entries {
		if entry.MessageSeq != want[i] {
			t.Fatalf("%s seq = %d, want %d", entry.ID, entry.MessageSeq, want[i])
		}
	}
	if ids := appEntrySeqs(entries); ids[12] != "u1" || len(ids) != 3 {
		t.Fatalf("ids = %v", ids)
	}
}
