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
		if item.RefKey() != "" {
			nth[i] = seen[item.RefKey()]
			seen[item.RefKey()]++
		}
	}
	for i := range entries {
		if i >= len(from) || from[i] < 0 || from[i] >= len(items) {
			continue
		}
		key := items[from[i]].RefKey()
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
// locally to its entry id. A chat held elsewhere, live or hosted answers
// nothing: its rows are not this computer's to prove.
func (b *appBackend) entrySeqIDs(chat string) map[int64]string {
	entries, err := b.localEntryShapes(chat)
	if err != nil {
		return nil
	}
	return appEntrySeqs(entries)
}

// EntriesAround is the agents.entries page that holds around: up to half the
// limit of the entries after it, and older ones before it, read through the
// same paging as every other page, so it carries what a before page carries
// and nothing a before page would not. It reads chats this computer holds
// locally; around must be an entry id of the transcript.
func (b *appBackend) EntriesAround(chat, around string, limit int) (appwire.EntriesResult, error) {
	ids, err := b.entryIDs(chat)
	if err != nil {
		return appwire.EntriesResult{}, err
	}
	at := -1
	for i, id := range ids {
		if id == around {
			at = i
			break
		}
	}
	if at < 0 {
		return appwire.EntriesResult{}, appwire.Errorf(appwire.CodeNotFound, "this conversation has no entry %s", around)
	}
	cursor, after := "", false
	if next := at + limit/2 + 1; next < len(ids) {
		cursor, after = ids[next], true
	}
	page, err := b.EntriesWithFallback(chat, cursor, limit)
	page.After = after
	return page, err
}

// entryIDs is a local chat's transcript entry ids, oldest first.
func (b *appBackend) entryIDs(chat string) ([]string, error) {
	entries, err := b.localEntryShapes(chat)
	if err != nil {
		return nil, err
	}
	ids := make([]string, len(entries))
	for i, entry := range entries {
		ids[i] = entry.ID
	}
	return ids, nil
}

// localEntryShapes is a chat's transcript entries with their ids and search
// rows, counted over the whole record exactly as agents.entries counts them,
// for a chat this computer holds locally.
func (b *appBackend) localEntryShapes(chat string) ([]appwire.Entry, error) {
	a, err := b.find(chat)
	if err != nil {
		return nil, err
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
		return nil, appwire.Errorf(appwire.CodeBadParams, "this reads a chat this computer holds")
	}
	var entries []appwire.Entry
	err = appRecords.WithRecord(transcript, func(record session.Record) error {
		items, _ := appRecordPlaced(record)
		var from []int
		entries, from = appEntryShapes(chat, items, at, marks)
		appStampMessageSeqs(chat, entries, from, items)
		return nil
	})
	return entries, appEntriesBusy(err)
}
