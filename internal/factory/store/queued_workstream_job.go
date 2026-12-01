package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strconv"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/live"
	"github.com/Agent-Field/codeaf/internal/fsreplace"
)

// The flag is durable before SQLite can commit a pending document. It keeps
// queue readers from opening SQLite on every poll. The SQLite row, written
// with membership, is the authority for whether the job was admitted.
const pendingWorkstreamJobFlag = "factory-workstreams.pending-job"

const pendingWorkstreamJobSchema = `
CREATE TABLE IF NOT EXISTS pending_workstream_job (
	slot INTEGER PRIMARY KEY CHECK (slot = 1),
	doc BLOB NOT NULL
);
CREATE TABLE IF NOT EXISTS workstream_job_admissions (
	marker TEXT PRIMARY KEY,
	job INTEGER NOT NULL
);
`

func (st *Store) pendingWorkstreamJobPath() string {
	return filepath.Join(st.root, pendingWorkstreamJobFlag)
}

// RecoverQueuedWorkstreamJob publishes a committed admission if a writer was
// interrupted. An abandoned flag without a committed row has no job to publish.
func (st *Store) RecoverQueuedWorkstreamJob() error {
	if _, err := os.Stat(st.pendingWorkstreamJobPath()); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	db, err := st.wsDB(false)
	if err != nil {
		return err
	}
	if db == nil {
		return errors.New("factory store: missing workstream admission database")
	}
	return st.underLock(filepath.Join(st.root, workstreamsLock), func() error {
		return st.publishQueuedWorkstreamJob(db)
	})
}

// QueuedWorkstreamJobReceipt resolves a tracked create under its client-id lock.
func (st *Store) QueuedWorkstreamJobReceipt(marker string) (int, error) {
	if err := st.RecoverQueuedWorkstreamJob(); err != nil {
		return 0, err
	}
	db, err := st.wsDB(false)
	if err != nil || db == nil {
		return 0, err
	}
	var id int
	err = db.QueryRow(`SELECT job FROM workstream_job_admissions WHERE marker = ?`, marker).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	return id, err
}

// CreateQueuedWorkstreamJob checks the current workstream under the writer lock
// and commits its membership and the initial queued document in one transaction.
// admitted is true once commit has been attempted and the outcome must be
// recovered through the durable create marker.
func (st *Store) CreateQueuedWorkstreamJob(it factory.Item, id string, check func(factory.OrgWorkstream) error) (made factory.Item, ws factory.OrgWorkstream, admitted bool, err error) {
	if it.ID != 0 || it.State != factory.StateQueued || it.CreateMarker == "" {
		return made, ws, false, errors.New("factory store: workstream admission requires a new tracked queued job")
	}
	if err = st.normalizeRepository(&it); err != nil {
		return
	}
	db, err := st.wsDB(true)
	if err != nil {
		return made, ws, false, err
	}
	err = st.underLock(filepath.Join(st.root, workstreamsLock), func() error {
		if err := st.publishQueuedWorkstreamJob(db); err != nil {
			return err
		}
		if err := st.underLock(st.mintLockPath(), func() error {
			// Validate inside the workstream lock. Keep mint locked through
			// the durability of the ID reservation and SQLite commit.
			return workstreamTx(db, func(tx *sql.Tx) error {
				var err error
				ws, _, err = readWorkstream(tx, id)
				if err != nil {
					return err
				}
				if err := check(ws); err != nil {
					return err
				}
				highest, err := st.highestID()
				if err != nil {
					return err
				}
				it.ID = highest + 1
				now := st.now()
				stampNewItem(&it, now)
				data, err := st.firstJobDocument(&it, now)
				if err != nil {
					return err
				}
				// A creator in another process must skip this ID even if
				// the queued file has not been published yet.
				if err := writeAtomic(filepath.Join(st.root, "mint-high-water"), []byte(strconv.Itoa(it.ID)+"\n")); err != nil {
					return err
				}
				if err := writeAtomic(st.pendingWorkstreamJobPath(), nil); err != nil {
					return err
				}
				if err := fsreplace.SyncDir(st.root); err != nil {
					return err
				}
				ws.Jobs = append(ws.Jobs, it.ID)
				ws.Rev++
				ws.UpdatedAt = it.Created
				if err := putWorkstream(tx, ws); err != nil {
					return err
				}
				if _, err := tx.Exec(`INSERT INTO workstream_job_admissions (marker, job) VALUES (?, ?)`, it.CreateMarker, it.ID); err != nil {
					return err
				}
				_, err = tx.Exec(`INSERT INTO pending_workstream_job (slot, doc) VALUES (1, ?)`, data)
				if err == nil {
					admitted = true
				}
				return err
			})
		}); err != nil {
			return err
		}
		made = it
		return st.publishQueuedWorkstreamJob(db)
	})
	return
}

// publishQueuedWorkstreamJob runs under the workstream writer lock, before
// another workstream write can remove or move the admission's membership.
func (st *Store) publishQueuedWorkstreamJob(db *sql.DB) error {
	flag := st.pendingWorkstreamJobPath()
	if _, err := os.Stat(flag); errors.Is(err, os.ErrNotExist) {
		return nil
	} else if err != nil {
		return err
	}
	var data []byte
	err := db.QueryRow(`SELECT doc FROM pending_workstream_job WHERE slot = 1`).Scan(&data)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	if err == nil {
		var d doc
		if err := json.Unmarshal(data, &d); err != nil {
			return err
		}
		if err := checkID(d.Item.ID); err != nil {
			return err
		}
		path := st.ItemPath(d.Item.ID)
		if _, err := os.Stat(path); errors.Is(err, os.ErrNotExist) {
			if err := st.underItemLock(d.Item.ID, func() error {
				return live.Commit(st.root, live.Changes(factory.Item{}, d.Item, st.now()), func() error {
					return st.writeItem(path, data)
				})
			}); err != nil {
				return err
			}
		} else if err != nil {
			return err
		}
		// Keep an existing file as it is. Its directory entry must survive
		// before recovery can retire the staged document.
		if err := fsreplace.SyncDir(st.root); err != nil {
			return err
		}
		if _, err := db.Exec(`DELETE FROM pending_workstream_job WHERE slot = 1`); err != nil {
			return err
		}
	}
	return os.Remove(flag)
}
