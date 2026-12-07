package main

import (
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory/api"
)

func TestTheShareLedgerKeepsEachCopyOnceNewestLast(t *testing.T) {
	b := &appBackend{profileDir: t.TempDir()}
	at := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	b.noteLocalShare("acme", "a1", api.ConversationShare{ID: "cs_1", Recipient: "raj", CreatedAt: at})
	b.noteLocalShare("acme", "a2", api.ConversationShare{ID: "cs_2", Recipient: "priya", CreatedAt: at.Add(time.Minute)})
	b.noteLocalShare("acme", "a2", api.ConversationShare{})
	got, err := b.localShares()
	if err != nil || len(got) != 2 || got[0].Agent != "a1" || got[1].Recipient != "priya" {
		t.Fatalf("ledger: %+v %v", got, err)
	}
}
