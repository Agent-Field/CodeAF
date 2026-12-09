package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/appwire"
	"github.com/Agent-Field/codeaf/internal/factory"
)

// PERSONAL'S MARKS ARE THIS ENGINE'S, KEPT ACROSS A RESTART: a read of a fresh
// home makes no file and starts the next read where it did, a write is stamped
// with the engine's clock and told to every window as inbox_marks.changed
// {at}, and a backend made again over the same file reads what the last one
// wrote, answering at just past the newest mark.
func TestAppPersonalInboxMarksAreKeptAndToldToEveryWindow(t *testing.T) {
	path := filepath.Join(t.TempDir(), "v3", "inbox_marks.db")
	now := time.Date(2026, 12, 7, 9, 0, 0, 0, time.UTC)
	backend := func() (*appBackend, *appRecorder) {
		rec := newAppRecorder()
		return &appBackend{emit: rec, now: func() time.Time { return now }, inboxMarksPath: path}, rec
	}
	b, rec := backend()
	out, err := appwire.Call(b, "factory.inbox_marks", json.RawMessage(`{}`))
	if err != nil {
		t.Fatal(err)
	}
	if got := *out.(*factory.InboxMarks); got.Marks == nil || len(got.Marks) != 0 || got.At != 0 {
		t.Fatalf("a fresh read: %+v", got)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("a read made the file: %v", err)
	}
	out, err = appwire.Call(b, "factory.inbox_marks_set", json.RawMessage(`{"marks":[{"key":"task/t1","read":"3","done":"3"}]}`))
	if err != nil {
		t.Fatal(err)
	}
	want := []factory.InboxMark{{Key: "task/t1", Read: "3", Done: "3", At: now.UnixMilli()}}
	if got := *out.(*factory.InboxMarks); !reflect.DeepEqual(got.Marks, want) || got.At != now.UnixMilli() {
		t.Fatalf("the write answered %+v", got)
	}
	rec.mu.Lock()
	events, data := append([]string(nil), rec.events...), append([]any(nil), rec.data...)
	rec.mu.Unlock()
	if len(events) != 1 || events[0] != appwire.EventInboxMarksChanged || data[0] != (appwire.InboxMarksChanged{At: now.UnixMilli()}) {
		t.Fatalf("the windows heard %v %+v", events, data)
	}
	b.closeInboxMarks()
	if _, err := appwire.Call(b, "factory.inbox_marks", json.RawMessage(`{}`)); err == nil {
		t.Fatal("a closed backend answered")
	}

	now = now.Add(time.Minute)
	again, _ := backend()
	defer again.closeInboxMarks()
	if _, err := appwire.Call(again, "factory.inbox_marks_set", json.RawMessage(`{"marks":[{"key":"task/t1","done":""}]}`)); err != nil {
		t.Fatal(err)
	}
	out, err = appwire.Call(again, "factory.inbox_marks", json.RawMessage(`{}`))
	want = []factory.InboxMark{{Key: "task/t1", Read: "3", At: now.UnixMilli()}}
	if err != nil || !reflect.DeepEqual(out.(*factory.InboxMarks).Marks, want) || out.(*factory.InboxMarks).At != now.UnixMilli()+1 {
		t.Fatalf("after a restart: %+v %v", out, err)
	}
	if _, err := appwire.Call(again, "factory.inbox_marks_set", json.RawMessage(`{"marks":[{"key":""}]}`)); err == nil {
		t.Fatal("an empty key was kept")
	}
}
