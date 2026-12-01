package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
)

var ErrTurnDocumentExpired = errors.New("The undo deadline has passed")
var ErrTurnDocumentInUse = errors.New("The document is in use")

func (st *Store) TurnDocumentPage(ws, file string) (string, error) {
	db, err := st.wsDB(false)
	if err != nil || db == nil {
		return "", err
	}
	var page string
	err = db.QueryRow(`SELECT page FROM afi_turn_documents WHERE ws=? AND file=?`, ws, file).Scan(&page)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrFileStale
	}
	return page, err
}

// UndoTurnDocument validates the file, page and saved history in one
// workstream transaction. The caller holds the live journal writer lock.
func (st *Store) UndoTurnDocument(ws, id, page string, rev int, deadline time.Time, now func() time.Time, mayWrite func(factory.OrgWorkstream) bool, apply bool) (factory.OrgWorkstream, error) {
	var result factory.OrgWorkstream
	err := st.wsTx(func(tx *sql.Tx) error {
		all, err := readWorkstreams(tx)
		if err != nil {
			return err
		}
		cur, ok := all[ws]
		if !ok || !mayWrite(cur) {
			return ErrFileGone
		}
		files, err := readFiles(tx, ws)
		if err != nil {
			return err
		}
		f, ok := files[id]
		if !ok || f.DeletedAt != nil {
			return ErrFileGone
		}
		at := slices.IndexFunc(cur.Pages, func(p factory.WorkstreamPage) bool { return p.ID == page })
		if f.Kind != factory.FileDocument || f.PageID != page || f.Rev != rev || at < 0 || cur.Pages[at].Rev != 1 {
			return ErrFileStale
		}
		var original, latest int
		if err := tx.QueryRow(`SELECT version FROM afi_turn_documents WHERE ws=? AND file=? AND page=?`, ws, id, page).Scan(&original); err != nil {
			return err
		}
		if err := tx.QueryRow(`SELECT coalesce(max(version),0) FROM page_versions WHERE ws=? AND page=?`, ws, page).Scan(&latest); err != nil {
			return err
		}
		if latest != original {
			return ErrFileStale
		}
		tasks, err := tasksIn(tx, ws)
		if err != nil {
			return err
		}
		if f.PersonEdited || len(f.UsedBy) != 0 || f.FromTask != "" ||
			slices.ContainsFunc(cur.Pages, func(p factory.WorkstreamPage) bool { return p.Parent == page }) ||
			slices.ContainsFunc(tasks, func(t factory.WorkstreamTask) bool {
				return slices.ContainsFunc(t.Results, func(r factory.TaskResult) bool { return r.FileID == id })
			}) {
			return ErrTurnDocumentInUse
		}
		var discussed bool
		if err := tx.QueryRow(`SELECT EXISTS(SELECT 1 FROM page_comments WHERE ws=? AND page=?)`, ws, page).Scan(&discussed); err != nil {
			return err
		}
		stamp := now()
		if !stamp.Before(deadline) {
			return ErrTurnDocumentExpired
		}
		if discussed {
			return ErrTurnDocumentInUse
		}
		if !apply {
			return nil
		}
		cur.Pages = slices.Delete(cur.Pages, at, at+1)
		cur.UpdatedAt, cur.Rev = stamp, cur.Rev+1
		if err := putWorkstream(tx, cur); err != nil {
			return err
		}
		// Keep the file tombstone so an in-flight Files read with an older
		// workstream snapshot cannot fold the removed page back into Files.
		f.Rev++
		f.DeletedAt, f.ChangedAt = &stamp, stamp
		doc, err := json.Marshal(f)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(`UPDATE workstream_files SET rev=?,doc=? WHERE ws=? AND id=?`, f.Rev, doc, ws, id); err != nil {
			return err
		}
		result = cur
		return nil
	})
	return result, err
}
