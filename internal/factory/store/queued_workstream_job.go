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
CREATE TABLE IF NOT EXISTS queued_workstream_publications (
	job INTEGER PRIMARY KEY,
	doc BLOB NOT NULL
);
INSERT OR IGNORE INTO queued_workstream_publications (job, doc)
 SELECT json_extract(doc, '$.item.id'), doc FROM pending_workstream_job;
DELETE FROM pending_workstream_job;
CREATE TRIGGER IF NOT EXISTS keep_pending_workstream_job_on_update
BEFORE UPDATE OF doc ON workstreams
WHEN EXISTS (
 SELECT 1 FROM queued_workstream_publications p, json_each(OLD.doc, '$.jobs') j
 WHERE p.job = j.value AND NOT EXISTS (SELECT 1 FROM json_each(NEW.doc, '$.jobs') n WHERE n.value = p.job)
)
BEGIN
 SELECT RAISE(ABORT, 'a queued handoff in this workstream is awaiting publication');
END;
CREATE TRIGGER IF NOT EXISTS keep_pending_workstream_job_on_delete
BEFORE DELETE ON workstreams
WHEN EXISTS (
 SELECT 1 FROM queued_workstream_publications p, json_each(OLD.doc, '$.jobs') j WHERE p.job = j.value
)
BEGIN
 SELECT RAISE(ABORT, 'a queued handoff in this workstream is awaiting publication');
END;
CREATE TABLE IF NOT EXISTS workstream_job_admissions (
	marker TEXT PRIMARY KEY,
	job INTEGER NOT NULL
);
CREATE TABLE IF NOT EXISTS workstream_job_effects (
	job INTEGER PRIMARY KEY,
	ws TEXT NOT NULL,
	rev INTEGER NOT NULL,
 actor TEXT NOT NULL,
	admitted TEXT NOT NULL DEFAULT ''
);
`

// WorkstreamJobAdmission is how a queued handoff entered its workstream.
// IT IS KEPT AT ADMISSION, NOT READ FROM THE JOB LATER: a job admitted held
// can be started, and one admitted queued can be held, before the
// admission's effects are recovered.
type WorkstreamJobAdmission string

const (
	// AdmittedUnknown is an admission kept before its status was, whose job
	// has changed since: nothing says how it was admitted.
	AdmittedUnknown WorkstreamJobAdmission = ""
	// AdmittedStarted is a job admitted queued for a worker, started
	// without asking.
	AdmittedStarted WorkstreamJobAdmission = "started"
	// AdmittedHeld is a job admitted held for its person
	// ([factory.ReadOnlyHeld]), not started.
	AdmittedHeld WorkstreamJobAdmission = "held"
)

func admissionOf(it factory.Item) WorkstreamJobAdmission {
	if factory.ReadOnlyHeld(it) {
		return AdmittedHeld
	}
	return AdmittedStarted
}

// addWorkstreamJobEffectsAdmitted gives a workstream_job_effects table made
// before admitted existed that column, once. Its rows keep it empty.
func addWorkstreamJobEffectsAdmitted(db *sql.DB) error {
	var n int
	if err := db.QueryRow(`SELECT COUNT(*) FROM pragma_table_info('workstream_job_effects') WHERE name='admitted'`).Scan(&n); err != nil {
		return err
	}
	if n != 0 {
		return nil
	}
	_, err := db.Exec(`ALTER TABLE workstream_job_effects ADD COLUMN admitted TEXT NOT NULL DEFAULT ''`)
	return err
}

func (st *Store) pendingWorkstreamJobPath() string {
	return filepath.Join(st.root, pendingWorkstreamJobFlag)
}

// RecoverQueuedWorkstreamJobs makes a best-effort pass before listing or pulling.
// A failed publication leaves that job hidden and the other jobs available.
func (st *Store) RecoverQueuedWorkstreamJobs() {
	_ = st.recoverQueuedWorkstreamJob(0)
}

func (st *Store) recoverQueuedWorkstreamJob(job int) error {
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
		return st.publishQueuedWorkstreamJobs(db, job)
	})
}

// QueuedWorkstreamJobReceipt resolves a tracked create under its client-id lock.
func (st *Store) QueuedWorkstreamJobReceipt(marker string) (int, error) {
	db, err := st.wsDB(false)
	if err != nil || db == nil {
		return 0, err
	}
	var id int
	err = db.QueryRow(`SELECT job FROM workstream_job_admissions WHERE marker = ?`, marker).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	return id, st.recoverQueuedWorkstreamJob(id)
}

// FinishQueuedWorkstreamJob keeps the original workstream, revision and
// admission until the handler completes the effects of publication. Effects
// may be retried.
func (st *Store) FinishQueuedWorkstreamJob(job int, finish func(ws string, rev int, actor string, admitted WorkstreamJobAdmission) error) error {
	db, err := st.wsDB(false)
	if err != nil || db == nil {
		return err
	}
	var ws, actor string
	var rev int
	var admitted WorkstreamJobAdmission
	read := func() error {
		return db.QueryRow(`SELECT ws, rev, actor, admitted FROM workstream_job_effects WHERE job = ?`, job).Scan(&ws, &rev, &actor, &admitted)
	}
	if err := read(); errors.Is(err, sql.ErrNoRows) {
		return nil
	} else if err != nil {
		return err
	}
	return st.underLock(filepath.Join(st.root, strconv.Itoa(job)+".workstream-effects.lock"), func() error {
		if err := read(); errors.Is(err, sql.ErrNoRows) {
			return nil
		} else if err != nil {
			return err
		}
		if admitted == AdmittedUnknown {
			if admitted, err = st.keptAdmissionOf(job); err != nil {
				return err
			}
			// Keep what was proven, so a retry does not lose it to a
			// change made in between.
			if _, err := db.Exec(`UPDATE workstream_job_effects SET admitted = ? WHERE job = ?`, admitted, job); err != nil {
				return err
			}
		}
		if err := finish(ws, rev, actor, admitted); err != nil {
			return err
		}
		_, err := db.Exec(`DELETE FROM workstream_job_effects WHERE job = ?`, job)
		return err
	})
}

// keptAdmissionOf answers an admission kept before its status was. ONLY A
// JOB STILL AT ITS FIRST REVISION IS AS IT WAS ADMITTED: its state now is its
// state then. A job changed since may have been started or held after it was
// admitted, so its admission is unknown and is never guessed from its state.
func (st *Store) keptAdmissionOf(job int) (WorkstreamJobAdmission, error) {
	it, revision, err := st.GetWithRevision(job)
	if err != nil || revision != 1 {
		return AdmittedUnknown, err
	}
	return admissionOf(it), nil
}

// CreateQueuedWorkstreamJob checks the current workstream under the writer lock
// and commits its membership and the initial queued document in one
// transaction. A job held for its person because its ask says to change
// nothing ([factory.ReadOnlyHeld]) is admitted the same way: it joins the
// workstream and waits there, unstarted.
// admitted is true once commit has been attempted and the outcome must be
// recovered through the durable create marker.
func (st *Store) CreateQueuedWorkstreamJob(it factory.Item, id string, check func(factory.OrgWorkstream) error) (made factory.Item, admitted bool, err error) {
	if it.ID != 0 || (it.State != factory.StateQueued && !factory.ReadOnlyHeld(it)) || it.CreateMarker == "" || it.Ask == nil || it.Ask.By == "" {
		return made, false, errors.New("factory store: workstream admission requires a new tracked queued job")
	}
	if err = st.normalizeRepository(&it); err != nil {
		return
	}
	db, err := st.wsDB(true)
	if err != nil {
		return made, false, err
	}
	err = st.underLock(filepath.Join(st.root, workstreamsLock), func() error {
		if err := st.underLock(st.mintLockPath(), func() error {
			// Validate inside the workstream lock. Keep mint locked through
			// the durability of the ID reservation and SQLite commit.
			return workstreamTx(db, func(tx *sql.Tx) error {
				ws, _, err := readWorkstream(tx, id)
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
				if _, err := tx.Exec(`INSERT INTO workstream_job_effects (job, ws, rev, actor, admitted) VALUES (?, ?, ?, ?, ?)`, it.ID, ws.ID, ws.Rev, it.Ask.By, admissionOf(it)); err != nil {
					return err
				}
				_, err = tx.Exec(`INSERT INTO queued_workstream_publications (job, doc) VALUES (?, ?)`, it.ID, data)
				if err == nil {
					admitted = true
				}
				return err
			})
		}); err != nil {
			return err
		}
		made = it
		return st.publishQueuedWorkstreamJobs(db, it.ID)
	})
	return
}

// publishQueuedWorkstreamJobs runs under the workstream writer lock. An
// unavailable file for one committed job does not fence unrelated jobs.
func (st *Store) publishQueuedWorkstreamJobs(db *sql.DB, job int) error {
	rows, err := db.Query(`SELECT job, doc FROM queued_workstream_publications WHERE ? = 0 OR job = ?`, job, job)
	if err != nil {
		return err
	}
	type pendingJob struct {
		id   int
		data []byte
	}
	var jobs []pendingJob
	for rows.Next() {
		var p pendingJob
		if err := rows.Scan(&p.id, &p.data); err != nil {
			_ = rows.Close()
			return err
		}
		jobs = append(jobs, p)
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return err
	}
	var publishErr error
	for _, p := range jobs {
		if err := st.publishQueuedWorkstreamJob(db, p.id, p.data); err != nil {
			publishErr = errors.Join(publishErr, err)
		}
	}
	if publishErr != nil {
		return publishErr
	}
	var pending bool
	if err := db.QueryRow(`SELECT EXISTS (SELECT 1 FROM queued_workstream_publications)`).Scan(&pending); err != nil {
		return err
	}
	if !pending {
		if err := os.Remove(st.pendingWorkstreamJobPath()); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	return nil
}

func (st *Store) publishQueuedWorkstreamJob(db *sql.DB, job int, data []byte) error {
	var d doc
	if err := json.Unmarshal(data, &d); err != nil {
		return err
	}
	if d.Item.ID != job || job <= 0 {
		return errors.New("factory store: invalid queued workstream job")
	}
	path := st.ItemPath(job)
	if _, err := os.Stat(path); errors.Is(err, os.ErrNotExist) {
		if err := st.tryItemLock(job, func() error {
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
	_, err := db.Exec(`DELETE FROM queued_workstream_publications WHERE job = ?`, job)
	return err
}
