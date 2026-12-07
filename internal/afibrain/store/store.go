// Package store keeps Afi's brain in one private SQLite file: the signal log
// (episodic memory), Topics with their members and history, temporal facts,
// the commitments ledger, procedural policies, Asks, source cursors and the
// attention budget. Every row carries a scope; reads filter on it.
//
// Files: schema.go (tables, owned by the core), signals.go, topics.go,
// asks.go, memory.go, budget.go (one area each).
package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/Agent-Field/codeaf/internal/sqlitefile"
	_ "modernc.org/sqlite"
)

// DatabaseName is the brain's file inside its folder.
const DatabaseName = "afi-brain.db"

const busyTimeout = 5 * time.Second

// ErrStale refuses a write made against an old revision.
var ErrStale = errors.New("afibrain: that changed; read it again before saving")

// ErrNotFound is a missing row (or one outside the caller's scope).
var ErrNotFound = errors.New("afibrain: not found")

// Store is the brain's database.
type Store struct {
	db   *sql.DB
	root string
	now  func() time.Time
}

// Open opens (creating if needed) the brain database in root. The file is
// made private before SQLite opens it.
func Open(root string) (*Store, error) {
	root = strings.TrimSpace(root)
	if root == "" {
		return nil, errors.New("afibrain: no folder")
	}
	abs, err := filepath.Abs(root)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(abs, 0o700); err != nil {
		return nil, fmt.Errorf("afibrain: %w", err)
	}
	path := filepath.Join(abs, DatabaseName)
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, fmt.Errorf("afibrain: %w", err)
	}
	if err := f.Close(); err != nil {
		return nil, fmt.Errorf("afibrain: %w", err)
	}
	q := make(url.Values)
	q.Set("mode", "rw")
	q.Add("_pragma", fmt.Sprintf("busy_timeout(%d)", busyTimeout.Milliseconds()))
	q.Add("_pragma", "journal_mode(WAL)")
	q.Add("_pragma", "synchronous(FULL)")
	q.Add("_pragma", "foreign_keys(ON)")
	q.Set("_txlock", "immediate")
	db, err := sql.Open("sqlite", sqlitefile.URI(path, q.Encode()))
	if err != nil {
		return nil, fmt.Errorf("afibrain: %w", err)
	}
	db.SetMaxOpenConns(1)
	s := &Store{db: db, root: abs, now: time.Now}
	if err := s.ensureSchema(context.Background()); err != nil {
		_ = db.Close()
		return nil, err
	}
	return s, nil
}

// SetClock sets the store's clock (the replay harness runs a virtual one).
// Not safe while another goroutine uses the store.
func (s *Store) SetClock(now func() time.Time) {
	if now == nil {
		now = time.Now
	}
	s.now = now
}

// Now is the store's clock.
func (s *Store) Now() time.Time { return s.now() }

// Close releases the database.
func (s *Store) Close() error {
	if s == nil || s.db == nil {
		return nil
	}
	return s.db.Close()
}

// write runs fn in one immediate transaction.
func (s *Store) write(ctx context.Context, fn func(tx *sql.Tx) error) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	if err := fn(tx); err != nil {
		_ = tx.Rollback()
		return err
	}
	return tx.Commit()
}

// ms and fromMS store times as unix milliseconds (0 = unset).
func ms(t time.Time) int64 {
	if t.IsZero() {
		return 0
	}
	return t.UnixMilli()
}

func msp(t *time.Time) int64 {
	if t == nil {
		return 0
	}
	return ms(*t)
}

func fromMS(v int64) time.Time {
	if v == 0 {
		return time.Time{}
	}
	return time.UnixMilli(v).UTC()
}

func fromMSP(v int64) *time.Time {
	if v == 0 {
		return nil
	}
	t := time.UnixMilli(v).UTC()
	return &t
}
