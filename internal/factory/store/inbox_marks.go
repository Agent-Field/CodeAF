package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/sqlitefile"
)

// ── FOR YOU'S MARKS ([factory.InboxMark]) ──────────────────────────────────
//
// One row per person per key, kept beside the activity history on an
// organization's server, and in a file of its own on one computer for
// Personal ([InboxMarksFile]). Both are the same table and the same SQL. A
// mark whose parts were all emptied is kept, not deleted, so a reader asking
// what changed since its last read hears of it. A mark nobody wrote for
// [ActivityKeepFor] is forgotten with the notices of that age, EXCEPT A DONE
// MARK: Done is kept until the person takes it off their Done list (cleared
// is then done's revision), so an item that never changes again never comes
// back while it is listed done; once taken off, the mark ages like any other.
// A reminder still ahead keeps its mark too.
//
// A PERSON'S MARKS ARE BOUNDED: at most [factory.InboxMarksPersonMost] rows
// each (a write over it forgets the least useful, [capInboxMarks]), and a
// read answers at most [factory.InboxMarksAnswerMost] bytes of them and says
// More, so any member's full read always fits what an engine reads.
const inboxMarksSchema = `
CREATE TABLE IF NOT EXISTS inbox_marks (
	person TEXT NOT NULL,
	key TEXT NOT NULL,
	read TEXT NOT NULL DEFAULT '',
	done TEXT NOT NULL DEFAULT '',
	cleared TEXT NOT NULL DEFAULT '',
	snooze_until INTEGER NOT NULL DEFAULT 0,
	at INTEGER NOT NULL,
	PRIMARY KEY (person, key)
);
CREATE INDEX IF NOT EXISTS inbox_marks_since ON inbox_marks (person, at);
CREATE INDEX IF NOT EXISTS inbox_marks_age ON inbox_marks (at);`

// addInboxMarksCleared gives a table made before Cleared its column.
func addInboxMarksCleared(db *sql.DB) error {
	var n int
	if err := db.QueryRow(`SELECT COUNT(*) FROM pragma_table_info('inbox_marks') WHERE name='cleared'`).Scan(&n); err != nil {
		return err
	}
	if n != 0 {
		return nil
	}
	_, err := db.Exec(`ALTER TABLE inbox_marks ADD COLUMN cleared TEXT NOT NULL DEFAULT ''`)
	return err
}

type inboxQueryer interface {
	Query(query string, args ...any) (*sql.Rows, error)
	QueryRow(query string, args ...any) *sql.Row
}

// readInboxMarks is person's marks written at or after since (ms), every one
// for 0, and where the next read starts.
//
// THE NEXT READ STARTS JUST PAST THE LAST MARK THIS READ SAW, never at a
// clock. A write's stamp is taken inside its transaction and is later than
// every mark the person already had ([writeInboxMarks]), and writes commit one
// at a time, so the one query here sees every write up to some point and
// none after it, and every write it did not see is stamped later than all it
// did. A clock would skip a write stamped before the read answered but kept
// just after. A read that sees nothing new answers since again.
//
// AT OR AFTER, not after: a reader that asks a little before (the desk asks a
// few seconds early) hears those marks again, and a mark heard twice is the
// same state.
func readInboxMarks(db inboxQueryer, person string, since int64) (factory.InboxMarks, error) {
	empty := factory.InboxMarks{Marks: []factory.InboxMark{}, At: since}
	rows, err := db.Query(`SELECT key, read, done, cleared, snooze_until, at FROM inbox_marks WHERE person = ? AND at >= ? ORDER BY at, key`, person, since)
	if err != nil {
		return empty, err
	}
	defer rows.Close()
	all := []factory.InboxMark{}
	for rows.Next() {
		var m factory.InboxMark
		if err := rows.Scan(&m.Key, &m.Read, &m.Done, &m.Cleared, &m.SnoozeUntil, &m.At); err != nil {
			return empty, err
		}
		all = append(all, m)
	}
	if err := rows.Err(); err != nil {
		return empty, err
	}
	return pageInboxMarks(all, since), nil
}

// pageInboxMarks answers the marks read (in stamp order) up to
// [factory.InboxMarksAnswerMost] bytes of JSON, and where the next read
// starts. A page ends only between two stamps: since asks for every mark at
// or after a stamp, so one write's marks (one stamp) are answered together,
// and the next page starts at the first stamp left out. One write's marks fit
// a page, so every page answers at least one write.
func pageInboxMarks(all []factory.InboxMark, since int64) factory.InboxMarks {
	size, write := 0, 0
	for i, m := range all {
		if i > 0 && m.At != all[i-1].At {
			write = i
		}
		raw, _ := json.Marshal(m)
		size += len(raw) + 1
		if size > factory.InboxMarksAnswerMost && write > 0 {
			return factory.InboxMarks{Marks: all[:write], At: all[write].At, More: true}
		}
	}
	if len(all) == 0 {
		return factory.InboxMarks{Marks: all, At: since}
	}
	return factory.InboxMarks{Marks: all, At: all[len(all)-1].At + 1}
}

// writeInboxMarks applies the batch in order and answers each mark as kept
// after its change, with the stamp every row of it carries. An omitted field
// keeps what the row holds; a new row starts with every part clear.
//
// THE STAMP IS TAKEN HERE, inside the transaction that keeps it: now (the
// keeper's clock), or one past the person's newest mark when that is later,
// so a person's stamps rise in the order their writes are kept even when the
// clock steps back or two writes share a millisecond. [readInboxMarks]
// depends on it.
func writeInboxMarks(tx *sql.Tx, person string, marks []factory.InboxMarkWrite, now int64) ([]factory.InboxMark, int64, error) {
	var newest int64
	if err := tx.QueryRow(`SELECT COALESCE(MAX(at), 0) FROM inbox_marks WHERE person = ?`, person).Scan(&newest); err != nil {
		return nil, 0, err
	}
	at := max(now, newest+1)
	out := make([]factory.InboxMark, 0, len(marks))
	for _, w := range marks {
		m := factory.InboxMark{Key: w.Key}
		err := tx.QueryRow(`INSERT INTO inbox_marks (person, key, read, done, cleared, snooze_until, at)
			VALUES (?1, ?2, COALESCE(?3, ''), COALESCE(?4, ''), COALESCE(?5, ''), COALESCE(?6, 0), ?7)
			ON CONFLICT (person, key) DO UPDATE SET
				read = COALESCE(?3, read), done = COALESCE(?4, done), cleared = COALESCE(?5, cleared),
				snooze_until = COALESCE(?6, snooze_until), at = ?7
			RETURNING read, done, cleared, snooze_until, at`,
			person, w.Key, w.Read, w.Done, w.Cleared, w.SnoozeUntil, at).Scan(&m.Read, &m.Done, &m.Cleared, &m.SnoozeUntil, &m.At)
		if err != nil {
			return nil, 0, err
		}
		out = append(out, m)
	}
	if err := capInboxMarks(tx, person, at, now); err != nil {
		return nil, 0, err
	}
	return out, at, nil
}

// capInboxMarks forgets person's marks past [factory.InboxMarksPersonMost],
// never the write stamped at, the least useful first and the oldest first
// within each: a Done taken off the Done list (cleared is done's revision),
// then a mark that is neither Done nor reminding later than now, then the
// rest. Within the bound it costs one count.
func capInboxMarks(tx *sql.Tx, person string, at, now int64) error {
	var n int
	if err := tx.QueryRow(`SELECT COUNT(*) FROM inbox_marks WHERE person = ?`, person).Scan(&n); err != nil {
		return err
	}
	if n <= factory.InboxMarksPersonMost {
		return nil
	}
	_, err := tx.Exec(`DELETE FROM inbox_marks WHERE person = ?1 AND key IN (
		SELECT key FROM inbox_marks WHERE person = ?1 AND at <> ?2
		ORDER BY CASE WHEN done <> '' AND cleared = done THEN 0 WHEN done = '' AND snooze_until <= ?3 THEN 1 ELSE 2 END, at, key
		LIMIT ?4)`, person, at, now, n-factory.InboxMarksPersonMost)
	return err
}

// inboxMarkKept is the SQL condition of a mark the keep never forgets
// however old: a Done still on the Done list (not taken off, which sets
// cleared to done's revision).
const inboxMarkKept = `(done <> '' AND cleared <> done)`

// pruneInboxMarks forgets every mark last written before before, whoever's,
// that is not a Done still listed and whose reminder (if any) is also before
// it, and answers how many. A reminder still ahead keeps its mark however
// long ago it was written. Nothing to forget costs one read and no write.
func pruneInboxMarks(db *sql.DB, tx func(func(*sql.Tx) error) error, before int64) (int64, error) {
	var one int
	err := db.QueryRow(`SELECT 1 FROM inbox_marks WHERE at < ?1 AND snooze_until < ?1 AND NOT `+inboxMarkKept+` LIMIT 1`, before).Scan(&one)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	var forgotten int64
	err = tx(func(tx *sql.Tx) error {
		res, err := tx.Exec(`DELETE FROM inbox_marks WHERE at < ?1 AND snooze_until < ?1 AND NOT `+inboxMarkKept, before)
		if err != nil {
			return err
		}
		forgotten, err = res.RowsAffected()
		return err
	})
	return forgotten, err
}

// InboxMarks is person's marks written at or after since (ms; 0 is every
// one), and where the next read starts. A store that never kept a mark
// answers none and makes no database.
func (st *Store) InboxMarks(person string, since int64) (factory.InboxMarks, error) {
	db, err := st.wsDB(false)
	if err != nil || db == nil {
		return factory.InboxMarks{Marks: []factory.InboxMark{}, At: since}, err
	}
	return readInboxMarks(db, person, since)
}

// WriteInboxMarks applies one checked batch to person's marks, stamped no
// earlier than now (the caller's clock) inside the transaction that keeps it,
// and answers each mark as kept and the stamp.
//
// It keeps the workstreams lock every write to this database takes: the
// database is one pool of two connections whose second one an edit under
// that lock reads with, so a mark write that waited on SQLite's own lock
// outside it would hold that connection and stall the edit.
func (st *Store) WriteInboxMarks(person string, marks []factory.InboxMarkWrite, now time.Time) (factory.InboxMarks, error) {
	if err := factory.CheckInboxMarks(marks); err != nil {
		return factory.InboxMarks{}, err
	}
	var out factory.InboxMarks
	err := st.wsTx(func(tx *sql.Tx) error {
		var err error
		out.Marks, out.At, err = writeInboxMarks(tx, person, marks, now.UnixMilli())
		return err
	})
	return out, err
}

// PruneInboxMarks forgets every mark nobody wrote since before, whoever's,
// the way [Store.PruneActivity] forgets old notices. A Done still on the Done
// list is kept, and so is a reminder still ahead.
func (st *Store) PruneInboxMarks(before time.Time) (int64, error) {
	db, err := st.wsDB(false)
	if err != nil || db == nil {
		return 0, err
	}
	return pruneInboxMarks(db, st.wsTx, before.UnixMilli())
}

// InboxMarksFile is one computer's own marks, for Personal: the same table
// in a file of its own, for the one person who uses this computer's engine.
// A read of a file that does not exist answers no marks and makes no file.
type InboxMarksFile struct {
	path   string
	mu     sync.Mutex
	db     *sql.DB
	closed bool
}

// inboxMarksPerson is the person every row of an [InboxMarksFile] is for.
const inboxMarksPerson = "personal"

// OpenInboxMarksFile answers the marks kept at path. It holds no handle until
// the first read of an existing file or the first write.
func OpenInboxMarksFile(path string) *InboxMarksFile {
	return &InboxMarksFile{path: path}
}

func (f *InboxMarksFile) open(create bool) (*sql.DB, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.closed {
		return nil, errors.New("inbox marks: closed")
	}
	if f.db != nil {
		return f.db, nil
	}
	if _, err := os.Stat(f.path); errors.Is(err, os.ErrNotExist) {
		if !create {
			return nil, nil
		}
		if err := os.MkdirAll(filepath.Dir(f.path), 0o700); err != nil {
			return nil, err
		}
		file, err := os.OpenFile(f.path, os.O_CREATE|os.O_RDWR, 0o600)
		if err != nil {
			return nil, err
		}
		_ = file.Close()
	} else if err != nil {
		return nil, err
	}
	q := make(url.Values)
	q.Set("mode", "rw")
	q.Add("_pragma", "busy_timeout(10000)")
	q.Add("_pragma", "synchronous(FULL)")
	q.Set("_txlock", "immediate")
	db, err := sql.Open("sqlite", sqlitefile.URI(f.path, q.Encode()))
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	if _, err := db.Exec(inboxMarksSchema); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("this computer's inbox marks cannot be opened: %w", err)
	}
	if err := addInboxMarksCleared(db); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("this computer's inbox marks cannot be opened: %w", err)
	}
	f.db = db
	return db, nil
}

func (f *InboxMarksFile) tx(db *sql.DB) func(func(*sql.Tx) error) error {
	return func(write func(*sql.Tx) error) error { return workstreamTx(db, write) }
}

// Marks is the marks written at or after since (ms; 0 is every one), and
// where the next read starts.
func (f *InboxMarksFile) Marks(since int64) (factory.InboxMarks, error) {
	db, err := f.open(false)
	if err != nil || db == nil {
		return factory.InboxMarks{Marks: []factory.InboxMark{}, At: since}, err
	}
	return readInboxMarks(db, inboxMarksPerson, since)
}

// Write applies one checked batch, stamped no earlier than now inside the
// transaction that keeps it, and answers each mark as kept and the stamp.
func (f *InboxMarksFile) Write(marks []factory.InboxMarkWrite, now time.Time) (factory.InboxMarks, error) {
	if err := factory.CheckInboxMarks(marks); err != nil {
		return factory.InboxMarks{}, err
	}
	db, err := f.open(true)
	if err != nil {
		return factory.InboxMarks{}, err
	}
	var out factory.InboxMarks
	err = f.tx(db)(func(tx *sql.Tx) error {
		var err error
		out.Marks, out.At, err = writeInboxMarks(tx, inboxMarksPerson, marks, now.UnixMilli())
		return err
	})
	return out, err
}

// Prune forgets every mark nobody wrote since before. A Done still on the
// Done list is kept, and so is a reminder still ahead.
func (f *InboxMarksFile) Prune(before time.Time) (int64, error) {
	db, err := f.open(false)
	if err != nil || db == nil {
		return 0, err
	}
	return pruneInboxMarks(db, f.tx(db), before.UnixMilli())
}

// Close lets go of the file; every later call is refused.
func (f *InboxMarksFile) Close() error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.closed = true
	if f.db == nil {
		return nil
	}
	err := f.db.Close()
	f.db = nil
	return err
}
