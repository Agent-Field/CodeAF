package main

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/Agent-Field/codeaf/internal/appwire"
	"github.com/Agent-Field/codeaf/internal/automation"
	"github.com/Agent-Field/codeaf/internal/session"
)

// findOrderBrief opens only a finished run receipt from this local store.
// The saved transcript value is a receipt, never an input to a filesystem lookup.
func (b *appBackend) findOrderBrief(id string, runID int64) (session.SessionRow, error) {
	missing := appwire.Errorf(appwire.CodeNotFound, "there is no order conversation with id %s", id)
	store, err := b.ordersOf()
	if err != nil {
		return session.SessionRow{}, missing
	}
	run, err := store.Run(runID)
	if err != nil || run.Phase != automation.PhaseOver || run.Outcome != automation.OutcomeDone ||
		run.ConversationID != id || !orderFolderName(run.AutomationID) {
		return session.SessionRow{}, missing
	}
	rel := filepath.Join("runs", run.AutomationID, strconv.FormatInt(runID, 10), id)
	if filepath.Clean(run.Transcript) != filepath.Join(store.Root(), rel) {
		return session.SessionRow{}, missing
	}
	root, err := filepath.EvalSymlinks(store.Root())
	if err != nil {
		return session.SessionRow{}, missing
	}
	dir := filepath.Join(root, rel)
	if real, err := filepath.EvalSymlinks(dir); err != nil || real != dir {
		return session.SessionRow{}, missing
	}
	transcript := (session.Place{Dir: dir}).Transcript()
	if real, err := filepath.EvalSymlinks(transcript); err != nil || real != transcript {
		return session.SessionRow{}, missing
	}
	info, err := os.Stat(transcript)
	if err != nil || !info.Mode().IsRegular() {
		return session.SessionRow{}, missing
	}
	row, ok := session.ReadRows([]string{transcript})[transcript]
	if !ok || row.ID != id {
		return session.SessionRow{}, missing
	}
	return row, nil
}

func orderFolderName(id string) bool {
	return id != "" && !strings.HasPrefix(id, ".") && !strings.ContainsAny(id, `/\`)
}

// A brief opens as a saved transcript. It never enters the normal agent lookup
// or creates a live agent that can take more turns.
func (b *appBackend) orderBriefEntries(id string, run int64, before string, limit int) (appwire.EntriesResult, error) {
	row, err := b.findOrderBrief(id, run)
	if err != nil {
		return appwire.EntriesResult{}, err
	}
	var page appwire.EntriesResult
	err = appRecords.WithRecord(row.Transcript, func(record session.Record) error {
		var err error
		page.Entries, page.More, err = appEntryPage(id, record, row.At, nil, before, limit, nil)
		return err
	})
	return page, err
}
