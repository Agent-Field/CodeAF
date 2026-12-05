package identity

import (
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/sqliteuri"
)

// holdLocked makes path a database that its creator holds locked until the test
// ends, as the creator of a start's database does for the first moments of it.
func holdLocked(t *testing.T, path string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	uri := sqliteuri.File(path)
	query := uri.Query()
	query.Set("_txlock", "exclusive")
	uri.RawQuery = query.Encode()
	db, err := sql.Open("sqlite", uri.String())
	if err != nil {
		t.Fatal(err)
	}
	tx, err := db.Begin()
	if err != nil {
		db.Close()
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = tx.Rollback(); _ = db.Close() })
}

// TestJoinableGivesUpWhenAWriterNeverLetsGo: the wait for a start's writes is
// bounded. A database locked for longer than any start takes is a fault, and the
// home is refused (with the reason, which names the lock) instead of being waited
// on for good. Nothing is joined on a doubt.
func TestJoinableGivesUpWhenAWriterNeverLetsGo(t *testing.T) {
	defer func(wait, every time.Duration) { joinableWait, joinableEvery = wait, every }(joinableWait, joinableEvery)
	joinableWait, joinableEvery = 200*time.Millisecond, 10*time.Millisecond
	home := t.TempDir()
	holdLocked(t, filepath.Join(home, "v3", "automations", "automations.db"))
	started := time.Now()
	ok, err := Joinable(home)
	waited := time.Since(started)
	if ok || !errors.Is(err, errUnsettled) {
		t.Fatalf("a home whose database stays locked answered %v, %v", ok, err)
	}
	if waited < joinableWait || waited > 5*time.Second {
		t.Fatalf("gave up after %v, want about %v", waited, joinableWait)
	}
}

// TestWithinReportsWorkFoundBesideAnUnsettledEntry: an entry that cannot be read
// yet never hides work found in the entries after it, and work is never reported
// as "not yet".
func TestWithinReportsWorkFoundBesideAnUnsettledEntry(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{"a-locked", "b-work"} {
		if err := os.WriteFile(filepath.Join(dir, name), nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	locked := func(string) (bool, error) { return true, errUnsettled }
	work := func(string) (bool, error) { return true, nil }
	used, err := within(rules{"a-locked": locked, "b-work": work})(dir)
	if !used || err != nil {
		t.Fatalf("work beside an unsettled entry answered %v, %v", used, err)
	}
	used, err = within(rules{"a-locked": locked, "b-work": never})(dir)
	if !used || !errors.Is(err, errUnsettled) {
		t.Fatalf("an unsettled entry with nothing else answered %v, %v", used, err)
	}
	used, err = within(rules{"a-locked": never, "b-work": never})(dir)
	if used || err != nil {
		t.Fatalf("settled entries answered %v, %v", used, err)
	}
}

// TestWithinAnEntryThatVanishedIsNotUse: a name listed a moment ago and renamed
// away before it was read (an atomic write finishing) is gone, which is no work.
// A name that is still there but cannot be read is not gone, and stays use: a
// link to a folder that is not mounted may be somebody's whole library.
func TestWithinAnEntryThatVanishedIsNotUse(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "settling")
	if err := os.WriteFile(path, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	vanishes := func(p string) (bool, error) {
		if err := os.Remove(p); err != nil {
			t.Error(err)
		}
		_, err := os.ReadFile(p)
		return true, err
	}
	used, err := within(rules{"settling": vanishes})(dir)
	if used && !errors.Is(err, errUnsettled) {
		t.Fatalf("an entry that vanished answered %v, %v", used, err)
	}

	link := filepath.Join(dir, "library")
	if err := os.Symlink(filepath.Join(dir, "not-mounted"), link); err != nil {
		t.Skipf("no links here: %v", err)
	}
	reads := func(p string) (bool, error) { _, err := os.ReadFile(p); return true, err }
	used, err = within(rules{"settling": never, "library": reads})(dir)
	if !used || errors.Is(err, errUnsettled) {
		t.Fatalf("a link whose target is missing answered %v, %v; it is use, not a write in flight", used, err)
	}
}

// TestAFileSQLiteCannotOpenBecauseItIsGoneIsNotUse: a database renamed away
// between the check of its first bytes and the open reports "unable to open"
// instead of "no such file". It is gone, which is no work, as long as nothing is
// left at the path; a link at the path (whose target may be a whole library) is
// still something there, and stays use.
func TestAFileSQLiteCannotOpenBecauseItIsGoneIsNotUse(t *testing.T) {
	dir := t.TempDir()
	gone := filepath.Join(dir, "gone.db")
	uri, err := sqliteuri.FromPath(gone)
	if err != nil {
		t.Fatal(err)
	}
	uri.RawQuery = "mode=ro"
	db, err := sql.Open("sqlite", uri.String())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	_, cannotOpen := db.Query(`SELECT name FROM sqlite_master`)
	if !databaseCannotOpen(cannotOpen) {
		t.Fatalf("want SQLite's unable-to-open error for a missing file, got %v", cannotOpen)
	}
	if err := settle(gone, cannotOpen); !errors.Is(err, errUnsettled) {
		t.Fatalf("a database that is gone answered %v, want an unsettled entry", err)
	}
	link := filepath.Join(dir, "linked.db")
	if err := os.Symlink(filepath.Join(dir, "not-mounted.db"), link); err != nil {
		t.Skipf("no links here: %v", err)
	}
	if err := settle(link, cannotOpen); errors.Is(err, errUnsettled) {
		t.Fatalf("a link at the path answered %v; it is something there, not a write in flight", err)
	}
}

// TestJoinableRefusesEverythingItAlwaysRefused is the table of what a home
// holds that is NOT a start's own, each beside a locked database so the
// refusal has to come from the entry and not from the lock. They end the same
// moment they always did, with no error.
func TestJoinableRefusesEverythingItAlwaysRefused(t *testing.T) {
	for _, tc := range []struct{ name, file, body string }{
		{"a chat with a turn", "v3/projects/p/c/.cell/transcript.jsonl", "{\"type\":\"message\",\"role\":\"user\",\"content\":\"hello\"}\n"},
		{"a file nobody declared", "my-work", "keep"},
		{"a key vault", "vault.enc", "secret"},
		{"a person's history line", "v3/history.jsonl", "{\"text\":\"fix the build\"}\n"},
		{"a model catalogue named like a person's notes", "model-catalog-my-notes.json", "keep"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			home := t.TempDir()
			holdLocked(t, filepath.Join(home, "v3", "automations", "automations.db"))
			path := filepath.Join(home, tc.file)
			if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, []byte(tc.body), 0o600); err != nil {
				t.Fatal(err)
			}
			started := time.Now()
			ok, err := Joinable(home)
			if ok || err != nil {
				t.Fatalf("answered %v, %v", ok, err)
			}
			if waited := time.Since(started); waited > 3*time.Second {
				t.Fatalf("a certain refusal took %v", waited)
			}
		})
	}
}
