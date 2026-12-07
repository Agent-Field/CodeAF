package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/appwire"
)

// A conversation list draws how many messages each conversation holds without
// paging its whole history, so the newest page carries the whole transcript's
// totals and an older page carries the same totals.
func TestAppEntriesCountTheWholeTranscriptsMessages(t *testing.T) {
	appDayProfile(t)
	const id = "afi-conversation"
	file := filepath.Join(t.TempDir(), "transcript.jsonl")
	lines := []string{
		`{"type":"message","role":"user","content":"What is waiting on me?"}`,
		`{"type":"message","role":"assistant","content":"Two reviews."}`,
		`{"type":"message","role":"user","content":"Which is older?"}`,
		`{"type":"message","role":"assistant","content":"The billing one."}`,
		`{"type":"message","role":"user","content":"Thanks"}`,
	}
	if err := os.WriteFile(file, []byte(strings.Join(lines, "\n")+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	a := &appAgent{transcript: file, view: appwire.Agent{ID: id}}
	b := &appBackend{agents: map[string]*appAgent{id: a}, now: time.Now, state: &appState{}, emit: newAppRecorder()}
	want := appwire.EntryTotals{User: 3, Answer: 2}

	newest, err := b.EntriesWithFallback(id, "", 1)
	if err != nil || newest.Messages == nil || *newest.Messages != want {
		t.Fatalf("newest page totals = %+v, %v; want %+v", newest.Messages, err, want)
	}
	if len(newest.Entries) == 0 || !newest.More {
		t.Fatalf("the newest page of one is the whole transcript: %+v", newest)
	}
	older, err := b.EntriesWithFallback(id, newest.Entries[0].ID, 1)
	if err != nil || older.Messages == nil || *older.Messages != want {
		t.Fatalf("older page totals = %+v, %v; want %+v", older.Messages, err, want)
	}
	if !b.CountsEntries() {
		t.Fatal("the engine counts transcript messages but does not say so in hello")
	}
}

// A message is what a person typed or a final answer; an interim update
// between tool calls, a tool row and a notice are not messages.
func TestAppEntryTotalsCountOnlyUserAndAnswerEntries(t *testing.T) {
	entries := []appwire.Entry{
		{Kind: appwire.EntryUser}, {Kind: appwire.EntryAnswer}, {Kind: appwire.EntryTool},
		{Kind: appwire.EntryUpdate}, {Kind: appwire.EntryNotice}, {Kind: appwire.EntryAnswer},
	}
	if got := appEntryTotalsOf(entries); got != (appwire.EntryTotals{User: 1, Answer: 2}) {
		t.Fatalf("totals = %+v", got)
	}
}
