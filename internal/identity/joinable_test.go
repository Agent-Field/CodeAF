package identity

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/sqliteuri"
	"github.com/Agent-Field/codeaf/internal/store"
)

func joinableHome(t *testing.T, change func(home string)) string {
	t.Helper()
	home := t.TempDir()
	if _, err := EnsureSolo(home); err != nil {
		t.Fatal(err)
	}
	g, err := store.Open(filepath.Join(home, "graph.db"))
	if err != nil {
		t.Fatal(err)
	}
	if err := g.Close(); err != nil {
		t.Fatal(err)
	}
	if change != nil {
		change(home)
	}
	return home
}

// TestC30ExactStateNamesOutrankWildcards proves C30.4: classifying a startup
// file is deterministic and cannot depend on randomized Go map iteration.
func TestC30ExactStateNamesOutrankWildcards(t *testing.T) {
	table := rules{"*": unknown, "sweep.stamp": never}
	for i := 0; i < 100; i++ {
		if used, err := table.of("sweep.stamp")("unused"); used || err != nil {
			t.Fatal("wildcard hid the exact startup file")
		}
	}
}

func withFastStartupSettle(t *testing.T, timeout, poll time.Duration) {
	t.Helper()
	prevTimeout, prevPoll := startupSettleTimeout, startupSettlePoll
	startupSettleTimeout, startupSettlePoll = timeout, poll
	t.Cleanup(func() {
		startupSettleTimeout, startupSettlePoll = prevTimeout, prevPoll
	})
}

func TestJoinableWaitsForTransientStartupWrites(t *testing.T) {
	for _, rel := range []string{
		".tmp-123456",
		".config-123456.json",
		"services/.services-123456",
		"app/state.json.new",
		"v3/automations/.salt-123456",
		"v3/automations/automations.db-journal",
		"v3/afibrain/afi-brain.db-journal",
		"knowledge/knowledge.sqlite-journal",
		"graph.db-journal",
	} {
		t.Run("settles "+rel, func(t *testing.T) {
			withFastStartupSettle(t, 500*time.Millisecond, 5*time.Millisecond)
			home := joinableHome(t, func(home string) {
				put(t, filepath.Join(home, rel), "in-flight startup write")
			})
			target := filepath.Join(home, rel)
			done := make(chan struct{})
			go func() {
				defer close(done)
				time.Sleep(30 * time.Millisecond)
				_ = os.Remove(target)
			}()
			ok, err := JoinableContext(context.Background(), home)
			<-done
			if err != nil || !ok {
				t.Fatalf("JoinableContext(%s) = (%v, %v), want (true, nil)", rel, ok, err)
			}
		})
	}

	t.Run("persistent transient-named file still refuses", func(t *testing.T) {
		withFastStartupSettle(t, 40*time.Millisecond, 5*time.Millisecond)
		home := joinableHome(t, func(home string) {
			put(t, filepath.Join(home, ".tmp-leftover"), "keep this")
		})
		ok, err := JoinableContext(context.Background(), home)
		if err != nil || ok {
			t.Fatalf("persistent temp file must refuse, got (%v, %v)", ok, err)
		}
		if ok, err := Pristine(home); err != nil || ok {
			t.Fatalf("Pristine must refuse temp file immediately, got (%v, %v)", ok, err)
		}
	})

	t.Run("directory with transient name refuses immediately", func(t *testing.T) {
		withFastStartupSettle(t, 5*time.Second, 10*time.Millisecond)
		home := joinableHome(t, func(home string) {
			if err := os.MkdirAll(filepath.Join(home, ".tmp-folder"), 0o700); err != nil {
				t.Fatal(err)
			}
		})
		start := time.Now()
		ok, err := JoinableContext(context.Background(), home)
		if err != nil || ok {
			t.Fatalf("directory with transient name must refuse, got (%v, %v)", ok, err)
		}
		if time.Since(start) > time.Second {
			t.Fatalf("directory refusal waited %v instead of failing immediately", time.Since(start))
		}
	})

	t.Run("real work alongside transient file refuses immediately", func(t *testing.T) {
		withFastStartupSettle(t, 5*time.Second, 10*time.Millisecond)
		home := joinableHome(t, func(home string) {
			put(t, filepath.Join(home, ".tmp-inflight"), "in-flight")
			put(t, filepath.Join(home, "z-my-work.txt"), "real work")
		})
		start := time.Now()
		ok, err := JoinableContext(context.Background(), home)
		if err != nil || ok {
			t.Fatalf("real work must refuse, got (%v, %v)", ok, err)
		}
		if time.Since(start) > time.Second {
			t.Fatalf("real work refusal waited %v instead of failing immediately", time.Since(start))
		}
	})

	t.Run("honors context cancellation while waiting", func(t *testing.T) {
		withFastStartupSettle(t, 5*time.Second, 10*time.Millisecond)
		home := joinableHome(t, func(home string) {
			put(t, filepath.Join(home, ".tmp-inflight"), "in-flight")
		})
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
		defer cancel()
		ok, err := JoinableContext(ctx, home)
		if ok || !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("JoinableContext on cancelled ctx = (%v, %v), want (false, DeadlineExceeded)", ok, err)
		}
	})
}

func TestJoinableWaitsForLockedStartupDatabase(t *testing.T) {
	openExclusive := func(t *testing.T, path string) (*sql.DB, *sql.Conn) {
		t.Helper()
		uri, err := sqliteuri.FromPath(path)
		if err != nil {
			t.Fatal(err)
		}
		uri.RawQuery = "mode=rw&_pragma=busy_timeout(5000)"
		db, err := sql.Open("sqlite", uri.String())
		if err != nil {
			t.Fatal(err)
		}
		db.SetMaxOpenConns(1)
		t.Cleanup(func() { _ = db.Close() })
		// Switch back to rollback-journal mode so BEGIN EXCLUSIVE holds the same
		// exclusive lock SQLite acquires while activating WAL on a fresh database.
		if _, err := db.Exec(`PRAGMA journal_mode=DELETE`); err != nil {
			t.Fatal(err)
		}
		conn, err := db.Conn(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = conn.Close() })
		if _, err := conn.ExecContext(context.Background(), `BEGIN EXCLUSIVE`); err != nil {
			t.Fatal(err)
		}
		return db, conn
	}

	t.Run("startup write transaction commits empty", func(t *testing.T) {
		home := joinableHome(t, nil)
		_, conn := openExclusive(t, filepath.Join(home, "graph.db"))
		if _, err := conn.ExecContext(context.Background(), `UPDATE nodes SET id = 'root' WHERE id = 'root'`); err != nil {
			_, _ = conn.ExecContext(context.Background(), `ROLLBACK`)
			t.Fatal(err)
		}
		done := make(chan error, 1)
		go func() {
			time.Sleep(60 * time.Millisecond)
			_, err := conn.ExecContext(context.Background(), `COMMIT`)
			done <- err
		}()
		ok, err := JoinableContext(context.Background(), home)
		if commitErr := <-done; commitErr != nil {
			t.Fatal(commitErr)
		}
		if err != nil || !ok {
			t.Fatalf("JoinableContext during startup DB lock = (%v, %v), want (true, nil)", ok, err)
		}
	})

	t.Run("write transaction commits real work", func(t *testing.T) {
		home := joinableHome(t, nil)
		_, conn := openExclusive(t, filepath.Join(home, "graph.db"))
		if _, err := conn.ExecContext(context.Background(), `INSERT INTO sessions(id,title,created_at,last_active_at) VALUES('sent','My work','now','now')`); err != nil {
			_, _ = conn.ExecContext(context.Background(), `ROLLBACK`)
			t.Fatal(err)
		}
		done := make(chan error, 1)
		go func() {
			time.Sleep(60 * time.Millisecond)
			_, err := conn.ExecContext(context.Background(), `COMMIT`)
			done <- err
		}()
		ok, err := JoinableContext(context.Background(), home)
		if commitErr := <-done; commitErr != nil {
			t.Fatal(commitErr)
		}
		if err != nil || ok {
			t.Fatalf("JoinableContext after work commit = (%v, %v), want (false, nil)", ok, err)
		}
	})
}
