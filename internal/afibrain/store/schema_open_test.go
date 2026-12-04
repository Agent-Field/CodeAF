package store

import (
	"context"
	"database/sql"
	"encoding/binary"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// These tests pin what opening the brain does to its file, in terms a person
// could observe: what a fresh file holds, how many times it is committed to
// disk to hold it, and that a second start leaves a finished file alone. The
// number matters because the desktop engine waits for this store before it
// says hello, and every commit is a disk flush (synchronous(FULL)).

// walCommits is how many transactions the open database's write-ahead log
// holds: the frames whose header names the database's size after the commit.
// The log stays on disk while a connection is open, so the caller must keep
// the store open when it asks.
func walCommits(t *testing.T, dir string) int {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(dir, DatabaseName+"-wal"))
	if err != nil {
		if os.IsNotExist(err) {
			return 0
		}
		t.Fatal(err)
	}
	if len(raw) < 32 {
		return 0
	}
	frame := 24 + int(binary.BigEndian.Uint32(raw[8:12]))
	commits := 0
	for at := 32; at+24 <= len(raw) && at+frame <= len(raw); at += frame {
		if binary.BigEndian.Uint32(raw[at+4:at+8]) != 0 {
			commits++
		}
	}
	return commits
}

// shape is every table and index the file declares, the way SQLite keeps the
// words, plus the two numbers the header carries.
func shape(t *testing.T, db *sql.DB) string {
	t.Helper()
	rows, err := db.Query(`SELECT type, name, tbl_name, COALESCE(sql, '') FROM sqlite_master WHERE name NOT LIKE 'sqlite_%' ORDER BY type, name`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out strings.Builder
	for rows.Next() {
		var kind, name, table, ddl string
		if err := rows.Scan(&kind, &name, &table, &ddl); err != nil {
			t.Fatal(err)
		}
		fmt.Fprintf(&out, "%s %s on %s: %s\n", kind, name, table, ddl)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	var app, version int64
	if err := db.QueryRow(`PRAGMA application_id`).Scan(&app); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(`PRAGMA user_version`).Scan(&version); err != nil {
		t.Fatal(err)
	}
	fmt.Fprintf(&out, "application_id=%d user_version=%d\n", app, version)
	return out.String()
}

// CONTRACT: a fresh brain holds exactly what it always held: every table and
// index of the schema, the application id that marks the file as Afi's, and
// the schema version. The reference here is the schema run statement by
// statement into an empty file, which is how it was made before it was made
// in one commit.
func TestFreshBrainHoldsTheSameSchemaAsBefore(t *testing.T) {
	dir := t.TempDir()
	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	got := shape(t, s.db)

	reference, err := sql.Open("sqlite", "file:"+filepath.Join(t.TempDir(), "reference.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer reference.Close()
	reference.SetMaxOpenConns(1)
	if _, err := reference.Exec(schema); err != nil {
		t.Fatal(err)
	}
	if _, err := reference.Exec(fmt.Sprintf(`PRAGMA application_id = %d`, applicationID)); err != nil {
		t.Fatal(err)
	}
	if _, err := reference.Exec(fmt.Sprintf(`PRAGMA user_version = %d`, schemaVersion)); err != nil {
		t.Fatal(err)
	}
	if want := shape(t, reference); got != want {
		t.Fatalf("a fresh brain differs from the schema run statement by statement\n got:\n%s\nwant:\n%s", got, want)
	}
	if !strings.Contains(got, fmt.Sprintf("application_id=%d user_version=%d", applicationID, schemaVersion)) {
		t.Fatalf("header ids missing from %q", got)
	}
}

// CONTRACT: making a fresh brain is one commit to disk, not one per statement.
// (Before, the thirty-odd statements of the schema and the two header numbers
// were each their own commit, which is what a first start of the desktop
// engine spent its time on.)
func TestFreshBrainIsMadeInOneCommit(t *testing.T) {
	dir := t.TempDir()
	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if commits := walCommits(t, dir); commits != 1 {
		t.Fatalf("a fresh brain took %d commits to make, want one", commits)
	}
}

// CONTRACT: several processes opening the same fresh file at once all open, see
// the same finished brain, and commit ONCE between them. (This is a smoke test
// of the whole race; which schedule it hits is up to the scheduler. The schedule
// that matters, an opener that waited for the write lock, is pinned in
// TestAnOpenerThatWaitedForTheWriteLockFindsTheBrainFinished.)
func TestTwoOpenersOfAFreshBrainCommitOnce(t *testing.T) {
	dir := t.TempDir()
	const openers = 6
	start := make(chan struct{})
	opened := make(chan *Store, openers)
	failed := make(chan error, openers)
	for i := 0; i < openers; i++ {
		go func() {
			<-start
			// A fresh file opened by several at once can be refused with
			// SQLITE_BUSY while the first of them switches its journal to WAL.
			// That is the connection option of Open, as it always was, so an
			// opener told so tries again; what this test pins is the commits.
			var s *Store
			var err error
			for attempt := 0; attempt < 50; attempt++ {
				if s, err = Open(dir); err == nil || !strings.Contains(err.Error(), "locked") {
					break
				}
				time.Sleep(5 * time.Millisecond)
			}
			if err != nil {
				failed <- err
				return
			}
			opened <- s
		}()
	}
	close(start)
	var stores []*Store
	for i := 0; i < openers; i++ {
		select {
		case s := <-opened:
			stores = append(stores, s)
			t.Cleanup(func() { _ = s.Close() })
		case err := <-failed:
			t.Fatalf("an opener failed: %v", err)
		}
	}
	if commits := walCommits(t, dir); commits != 1 {
		t.Fatalf("%d openers of one fresh brain committed %d times, want once", openers, commits)
	}
	first := shape(t, stores[0].db)
	for _, s := range stores[1:] {
		if got := shape(t, s.db); got != first {
			t.Fatalf("two openers see different brains:\n%s\nvs:\n%s", got, first)
		}
	}
}

// CONTRACT: an opener that found the file fresh and then had to wait for the
// write lock, because another process was finishing the brain, writes nothing
// of its own when it gets the lock: the file is finished, and the numbers it
// would set are already there. The other process is held in the schedule on
// purpose, by a write transaction this test keeps open, so the order does not
// depend on the scheduler.
func TestAnOpenerThatWaitedForTheWriteLockFindsTheBrainFinished(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, DatabaseName)
	// The file the opener will find: empty, and already in WAL mode, so that
	// the opener's own journal-mode request has nothing to change and cannot
	// be the thing that fails.
	other, err := sql.Open("sqlite", "file:"+path+"?_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)&_txlock=immediate")
	if err != nil {
		t.Fatal(err)
	}
	other.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = other.Close() })
	tx, err := other.BeginTx(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback() }()

	type opened struct {
		store *Store
		err   error
	}
	result := make(chan opened, 1)
	go func() {
		s, err := Open(dir)
		result <- opened{s, err}
	}()
	// Long enough for the opener to read the fresh header and queue for the
	// write lock. If it is slower than this it reads a finished file instead,
	// and the test passes without having tested anything, never the reverse.
	time.Sleep(400 * time.Millisecond)

	for _, statement := range []string{schema, fmt.Sprintf(`PRAGMA application_id = %d`, applicationID), fmt.Sprintf(`PRAGMA user_version = %d`, schemaVersion)} {
		if _, err := tx.Exec(statement); err != nil {
			t.Fatal(err)
		}
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}

	var got opened
	select {
	case got = <-result:
	case <-time.After(15 * time.Second):
		t.Fatal("the opener never got the write lock")
	}
	if got.err != nil {
		t.Fatalf("open: %v", got.err)
	}
	t.Cleanup(func() { _ = got.store.Close() })
	if commits := walCommits(t, dir); commits != 1 {
		t.Fatalf("the brain was committed %d times, want once (the other process's)", commits)
	}
	if !strings.Contains(shape(t, got.store.db), fmt.Sprintf("application_id=%d user_version=%d", applicationID, schemaVersion)) {
		t.Fatal("the opened brain does not carry the two header numbers")
	}
}

// CONTRACT: opening a brain that is already finished writes nothing to it. A
// second start of the engine used to rewrite the two header numbers with the
// values already there, two more disk flushes for nothing.
func TestOpeningAFinishedBrainWritesNothing(t *testing.T) {
	dir := t.TempDir()
	first, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer first.Close()
	before := walCommits(t, dir)
	second, err := Open(dir)
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	defer second.Close()
	if after := walCommits(t, dir); after != before {
		t.Fatalf("reopening a finished brain committed %d more transaction(s)", after-before)
	}
	if got, want := shape(t, second.db), shape(t, first.db); got != want {
		t.Fatalf("reopened brain differs:\n%s\nwant:\n%s", got, want)
	}
}

// CONTRACT: a table a newer build added to the schema without raising its
// version still appears on the next start, which is what running the schema on
// every open is for.
func TestOpeningAFinishedBrainStillCreatesAMissingTable(t *testing.T) {
	dir := t.TempDir()
	first, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer first.Close()
	want := shape(t, first.db)
	if _, err := first.db.Exec(`DROP TABLE cursors`); err != nil {
		t.Fatal(err)
	}
	second, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer second.Close()
	if got := shape(t, second.db); got != want {
		t.Fatalf("the missing table did not come back:\n%s\nwant:\n%s", got, want)
	}
}

// CONTRACT: a file that is not Afi's brain is refused, with the same words, and
// its own tables and application id are left as they were. (Opening still
// switches such a file's journal to WAL before the refusal, because that is a
// connection option of Open and it was so before this file's header was made in
// one commit; this test does not pretend otherwise.)
func TestAnotherApplicationsFileIsRefusedAndLeftAlone(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, DatabaseName)
	other, err := sql.Open("sqlite", "file:"+path)
	if err != nil {
		t.Fatal(err)
	}
	other.SetMaxOpenConns(1)
	if _, err := other.Exec(`PRAGMA application_id = 12345`); err != nil {
		t.Fatal(err)
	}
	if _, err := other.Exec(`CREATE TABLE mine (x INTEGER)`); err != nil {
		t.Fatal(err)
	}
	_ = other.Close()

	_, err = Open(dir)
	if err == nil {
		t.Fatal("a file with another application id was opened as the brain")
	}
	if want := "afibrain: " + DatabaseName + " is not Afi's brain"; err.Error() != want {
		t.Fatalf("error %q, want %q", err, want)
	}
	check, err := sql.Open("sqlite", "file:"+path+"?mode=ro")
	if err != nil {
		t.Fatal(err)
	}
	defer check.Close()
	var tables int
	if err := check.QueryRowContext(context.Background(), `SELECT count(*) FROM sqlite_master WHERE name NOT LIKE 'sqlite_%'`).Scan(&tables); err != nil {
		t.Fatal(err)
	}
	if tables != 1 {
		t.Fatalf("the refused file now holds %d tables, want its own one", tables)
	}
	var app int64
	if err := check.QueryRowContext(context.Background(), `PRAGMA application_id`).Scan(&app); err != nil {
		t.Fatal(err)
	}
	if app != 12345 {
		t.Fatalf("the refused file's application id is now %d, want 12345", app)
	}
}
