package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/acl"
)

// CanvasesFile is the legacy organization canvas index, read until the first
// write. Canvas-core keeps the actual canvas data in CanvasRoot.
const CanvasesFile = "factory-canvases.json"

const canvasesSchema = `CREATE TABLE IF NOT EXISTS canvas_index (
	singleton INTEGER PRIMARY KEY CHECK (singleton = 1), doc TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS canvas_marks_handed (
	canvas_id TEXT NOT NULL, mark_id TEXT NOT NULL,
	PRIMARY KEY (canvas_id, mark_id)
);`

func (st *Store) CanvasRoot() string {
	return filepath.Join(st.root, "canvases")
}

// Canvases returns the index. A file or row that cannot be read is an
// error, so an edit can never replace a damaged index with an empty one.
func (st *Store) Canvases() (factory.OrgCanvases, error) {
	note("Canvases")
	db, err := st.wsDB(false)
	if err != nil {
		return nil, err
	}
	if db == nil {
		return st.legacyCanvases()
	}
	return st.readCanvases(db)
}

func (st *Store) readCanvases(q interface{ QueryRow(string, ...any) *sql.Row }) (factory.OrgCanvases, error) {
	var raw []byte
	err := q.QueryRow("SELECT doc FROM canvas_index WHERE singleton=1").Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return st.legacyCanvases()
	}
	if err != nil {
		return nil, err
	}
	return decodeCanvases(raw)
}

func (st *Store) legacyCanvases() (factory.OrgCanvases, error) {
	raw, err := os.ReadFile(filepath.Join(st.root, CanvasesFile))
	if errors.Is(err, os.ErrNotExist) {
		return factory.OrgCanvases{}, nil
	}
	if err != nil {
		return nil, err
	}
	return decodeCanvases(raw)
}

func decodeCanvases(raw []byte) (factory.OrgCanvases, error) {
	out := factory.OrgCanvases{}
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, errors.New("the organization's canvases cannot be read")
	}
	if out == nil {
		out = factory.OrgCanvases{}
	}
	return out, nil
}

func putCanvases(tx *sql.Tx, all factory.OrgCanvases) error {
	raw, err := json.Marshal(all)
	if err != nil {
		return err
	}
	_, err = tx.Exec(`INSERT INTO canvas_index (singleton,doc) VALUES (1,?)
		ON CONFLICT(singleton) DO UPDATE SET doc=excluded.doc`, string(raw))
	return err
}

func (st *Store) Canvas(id string) (factory.OrgCanvas, bool, error) {
	all, err := st.Canvases()
	c, ok := all[id]
	return c, ok, err
}

// EditCanvases changes the index and removed registrations in one transaction.
func (st *Store) EditCanvases(edit func(factory.OrgCanvases) (bool, error)) (factory.OrgCanvases, error) {
	var out factory.OrgCanvases
	err := st.wsTx(func(tx *sql.Tx) error {
		var err error
		out, err = st.editCanvases(tx, edit)
		return err
	})
	return out, err
}

// EditCanvasesExpecting is EditCanvases held to the expectations of b, a batch
// that writes nothing itself: at b.PolicyRev, every grant in b.Present still
// stored on b.Resource and live, each subject in b.Exactly holding exactly
// those live grants there, and each share in b.CanvasShares what the canvas
// holds. They are checked in the edit's own transaction, before it runs, so
// one that no longer holds is ErrAccessChanged (or ErrPolicyStale) and nothing
// of the edit is written. A canvas's shares route saves this way when its
// change depends on grants on the canvas (api.FeatureOrgSharesExpect), as a
// workstream's does through WriteAccessBatch.
func (st *Store) EditCanvasesExpecting(b AccessBatch, edit func(factory.OrgCanvases) (bool, error)) (factory.OrgCanvases, error) {
	if len(b.Add) > 0 || len(b.Remove) > 0 || len(b.CanvasSets) > 0 {
		return nil, errors.New("a canvas edit is held to a batch's expectations only, never to its writes")
	}
	var out factory.OrgCanvases
	err := st.wsTx(func(tx *sql.Tx) error {
		if err := st.applyAccessBatch(tx, b, nil); err != nil {
			return err
		}
		var err error
		out, err = st.editCanvases(tx, edit)
		return err
	})
	return out, err
}

// editCanvases is EditCanvases inside a transaction its caller holds.
func (st *Store) editCanvases(tx *sql.Tx, edit func(factory.OrgCanvases) (bool, error)) (factory.OrgCanvases, error) {
	all, err := st.readCanvases(tx)
	if err != nil {
		return nil, err
	}
	before := make(map[string]bool, len(all))
	for id, canvas := range all {
		before[id] = canvas.Private
	}
	changed, err := edit(all)
	if err != nil {
		return nil, err
	}
	if !changed {
		return all, nil
	}
	for id, private := range before {
		canvas, kept := all[id]
		if !kept || canvas.Private && !private {
			if err := deleteResource(tx, "canvas", id); err != nil {
				return all, err
			}
		}
		// A canvas that is gone is no session's source any more: a row
		// left here would name something nobody can be given access to.
		if !kept {
			for _, q := range []string{`DELETE FROM session_canvases WHERE canvas_id = ?`, `DELETE FROM canvas_marks_handed WHERE canvas_id = ?`} {
				if _, err := tx.Exec(q, id); err != nil {
					return all, err
				}
			}
		}
	}
	return all, putCanvases(tx, all)
}

// RegisterCanvas keeps the canvas index and its registration in one commit.
func (st *Store) RegisterCanvas(c factory.OrgCanvas, row Resource, grant *acl.Grant, rev int) error {
	return st.wsTx(func(tx *sql.Tx) error {
		all, err := st.readCanvases(tx)
		if err != nil {
			return err
		}
		if err := st.writeRegisteredResource(tx, row, false, grant, &rev); err != nil {
			return err
		}
		all[c.ID] = c
		return putCanvases(tx, all)
	})
}

// ── comments handed to the organization's agent ──
//
// canvas-core keeps one "read" mark per comment, set when `canvas marks ID
// --unread` hands the unread comments over. On an organization's canvas that
// command cannot be run for someone who is not shown every comment: it would
// mark read the ones they were never handed. Those people's agents are handed
// the unread comments they are shown by the server instead, and
// canvas_marks_handed is the server's record of which, so each is handed over
// once here as it is by canvas-core. A row is dropped when canvas-core itself
// hands the comment over (it is read there from then on), and with its canvas.

// TakeCanvasMarks records that the marks of a canvas were handed over, and
// answers the ones that had not been handed over before, in the order given.
// Two callers that take the same mark at once are answered it once between them.
func (st *Store) TakeCanvasMarks(canvas string, marks []string) ([]string, error) {
	var fresh []string
	err := st.wsTx(func(tx *sql.Tx) error {
		fresh = fresh[:0]
		for _, id := range marks {
			res, err := tx.Exec(`INSERT OR IGNORE INTO canvas_marks_handed (canvas_id, mark_id) VALUES (?, ?)`, canvas, id)
			if err != nil {
				return err
			}
			if n, err := res.RowsAffected(); err != nil {
				return err
			} else if n > 0 {
				fresh = append(fresh, id)
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return fresh, nil
}

// ForgetCanvasMarks drops the record of the marks of a canvas, and answers the
// ones that had been handed over.
func (st *Store) ForgetCanvasMarks(canvas string, marks []string) ([]string, error) {
	var handed []string
	err := st.wsTx(func(tx *sql.Tx) error {
		handed = handed[:0]
		for _, id := range marks {
			res, err := tx.Exec(`DELETE FROM canvas_marks_handed WHERE canvas_id = ? AND mark_id = ?`, canvas, id)
			if err != nil {
				return err
			}
			if n, err := res.RowsAffected(); err != nil {
				return err
			} else if n > 0 {
				handed = append(handed, id)
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return handed, nil
}
