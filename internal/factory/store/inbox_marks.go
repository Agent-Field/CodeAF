package store

import (
	"database/sql"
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
// cleared mark is kept, not deleted, so a reader asking what changed since
// its last read hears of the clear. A mark nobody wrote for
// [ActivityKeepFor] is forgotten with the notices of that age, EXCEPT A DONE
// MARK: Done is kept until the person clears it, so an item that never
// changes again never comes back. A reminder still ahead keeps its mark too.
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
// for 0. AT OR AFTER, not after: a write in the same millisecond as the read
// that answered since is heard again rather than missed.
func readInboxMarks(db inboxQueryer, person string, since int64) ([]factory.InboxMark, error) {
	rows, err := db.Query(`SELECT key, read, done, cleared, snooze_until, at FROM inbox_marks WHERE person = ? AND at >= ? ORDER BY at, key`, person, since)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	marks := []factory.InboxMark{}
	for rows.Next() {
		var m factory.InboxMark
		if err := rows.Scan(&m.Key, &m.Read, &m.Done, &m.Cleared, &m.SnoozeUntil, &m.At); err != nil {
			return nil, err
		}
		marks = append(marks, m)
	}
	return marks, rows.Err()
}

// writeInboxMarks applies the batch in order, every row stamped at, and
// answers each mark as kept after its change. An omitted field keeps what the
// row holds; a new row starts with every part clear.
func writeInboxMarks(tx *sql.Tx, person string, marks []factory.InboxMarkWrite, at int64) ([]factory.InboxMark, error) {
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
			return nil, err
		}
		out = append(out, m)
	}
	return out, nil
}

// pruneInboxMarks forgets every mark last written before before, whoever's,
// that is not Done and whose reminder (if any) is also before it, and answers
// how many. A reminder still ahead keeps its mark however long ago it was
// written. Nothing to forget costs one read and no write.
func pruneInboxMarks(db *sql.DB, tx func(func(*sql.Tx) error) error, before int64) (int64, error) {
	var one int
	err := db.QueryRow(`SELECT 1 FROM inbox_marks WHERE at < ?1 AND snooze_until < ?1 AND done = '' LIMIT 1`, before).Scan(&one)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	var forgotten int64
	err = tx(func(tx *sql.Tx) error {
		res, err := tx.Exec(`DELETE FROM inbox_marks WHERE at < ?1 AND snooze_until < ?1 AND done = ''`, before)
		if err != nil {
			return err
		}
		forgotten, err = res.RowsAffected()
		return err
	})
	return forgotten, err
}

// InboxMarks is person's marks written at or after since (ms; 0 is every
// one). A store that never kept a mark answers none and makes no database.
func (st *Store) InboxMarks(person string, since int64) ([]factory.InboxMark, error) {
	db, err := st.wsDB(false)
	if err != nil || db == nil {
		return []factory.InboxMark{}, err
	}
	return readInboxMarks(db, person, since)
}

// WriteInboxMarks applies one checked batch to person's marks at the given
// moment (the caller's clock) and answers each mark as kept.
func (st *Store) WriteInboxMarks(person string, marks []factory.InboxMarkWrite, at time.Time) ([]factory.InboxMark, error) {
	if err := factory.CheckInboxMarks(marks); err != nil {
		return nil, err
	}
	var out []factory.InboxMark
	err := st.wsTx(func(tx *sql.Tx) error {
		var err error
		out, err = writeInboxMarks(tx, person, marks, at.UnixMilli())
		return err
	})
	return out, err
}

// PruneInboxMarks forgets every mark nobody wrote since before, whoever's,
// the way [Store.PruneActivity] forgets old notices. Done marks are kept.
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

// Marks is the marks written at or after since (ms; 0 is every one).
func (f *InboxMarksFile) Marks(since int64) ([]factory.InboxMark, error) {
	db, err := f.open(false)
	if err != nil || db == nil {
		return []factory.InboxMark{}, err
	}
	return readInboxMarks(db, inboxMarksPerson, since)
}

// Write applies one checked batch at the given moment and answers each mark
// as kept.
func (f *InboxMarksFile) Write(marks []factory.InboxMarkWrite, at time.Time) ([]factory.InboxMark, error) {
	if err := factory.CheckInboxMarks(marks); err != nil {
		return nil, err
	}
	db, err := f.open(true)
	if err != nil {
		return nil, err
	}
	var out []factory.InboxMark
	err = f.tx(db)(func(tx *sql.Tx) error {
		var err error
		out, err = writeInboxMarks(tx, inboxMarksPerson, marks, at.UnixMilli())
		return err
	})
	return out, err
}

// Prune forgets every mark nobody wrote since before. Done marks are kept.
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
