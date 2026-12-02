package main

import (
	"time"

	"github.com/Agent-Field/codeaf/internal/appwire"
	"github.com/Agent-Field/codeaf/internal/session"
	"github.com/Agent-Field/codeaf/internal/store"
)

// appMessageRefs reads the conversation-search rows a chat's journal posted,
// with the fingerprint each was posted under. Nil where this process has no
// conversation store.
var appMessageRefs func(chat string) ([]store.MessageRef, error)

// appStampMessageSeqs writes each entry's search row. The journal posts one
// row per transcript message, in transcript order, under that message's
// fingerprint, so the nth message with a fingerprint is the nth row recorded
// under it. A fingerprint whose count of messages and rows differ (a post
// that failed, a transcript cut short) proves nothing, and its entries carry
// no row.
func appStampMessageSeqs(chat string, entries []appwire.Entry, from []int, items []session.DisplayEntry) {
	if appMessageRefs == nil {
		return
	}
	refs, err := appMessageRefs(chat)
	if err != nil || len(refs) == 0 {
		return
	}
	rows := map[string][]int64{}
	for _, ref := range refs {
		rows[ref.Key] = append(rows[ref.Key], ref.Seq)
	}
	seen := map[string]int{}
	nth := make([]int, len(items))
	for i, item := range items {
		if item.RefKey != "" {
			nth[i] = seen[item.RefKey]
			seen[item.RefKey]++
		}
	}
	for i := range entries {
		if i >= len(from) || from[i] < 0 || from[i] >= len(items) {
			continue
		}
		key := items[from[i]].RefKey
		if key == "" || seen[key] != len(rows[key]) {
			continue
		}
		entries[i].MessageSeq = rows[key][nth[from[i]]]
	}
}

// appEntrySeqs maps each proven search row of a chat to its entry id.
func appEntrySeqs(entries []appwire.Entry) map[int64]string {
	out := map[int64]string{}
	for _, entry := range entries {
		if entry.MessageSeq > 0 {
			out[entry.MessageSeq] = entry.ID
		}
	}
	return out
}

// SaysEntryMessageSeq answers hello's agents.entry_message_seq.
func (b *appBackend) SaysEntryMessageSeq() bool { return true }

// entrySeqIDs maps each proven search row of a chat this computer reads
// locally to its entry id, counted over the whole record exactly as
// agents.entries counts it. A chat held elsewhere, live or hosted answers
// nothing: its rows are not this computer's to prove.
func (b *appBackend) entrySeqIDs(chat string) map[int64]string {
	a, err := b.find(chat)
	if err != nil {
		return nil
	}
	var transcript string
	var at time.Time
	var elsewhere bool
	marks := map[int]appTurnMark{}
	b.locked(func() {
		transcript, at = a.transcript, a.view.UpdatedAt
		elsewhere = a.liveRemote != nil || a.hosted != nil
		for n, mark := range a.marks {
			marks[n] = mark
		}
	})
	if elsewhere || transcript == "" {
		return nil
	}
	var out map[int64]string
	_ = appRecords.WithRecord(transcript, func(record session.Record) error {
		items, _ := appRecordPlaced(record)
		entries, from := appEntryShapes(chat, items, at, marks)
		appStampMessageSeqs(chat, entries, from, items)
		out = appEntrySeqs(entries)
		return nil
	})
	return out
}
