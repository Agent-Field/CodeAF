package identity_test

import (
	"database/sql"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/identity"
	"github.com/Agent-Field/codeaf/internal/sqliteuri"
)

// A HOME THAT IS STILL STARTING IS NOT A HOME WITH WORK. These tests follow the
// contract of codeaf #3007, one behaviour each; none reads the code they test.

// TestJoinableIgnoresTheTemporaryFilesOfAStartUpWrite is the contract's first
// line: a person who types a pairing code at any moment of a start is not told
// "local work of its own" because a write was in flight. Every name below is one
// a real start makes next to a file it is about to rename into place (read off
// the reopened app, which pairs the moment its pairing sheet opens).
func TestJoinableIgnoresTheTemporaryFilesOfAStartUpWrite(t *testing.T) {
	for _, name := range []string{
		".tmp-2577547909",                       // identity.json and device.json
		".config-1186540203.json",               // config.json
		"device-name.new",                       // device-name
		"app/state.json.new",                    // the app's saved state
		"services/.services-2107872308",         // services.json
		"v3/automations/.salt-3664110594",       // environment.salt
		"v3/afibrain/afi-brain.db-journal",      // a database being made
		"v3/automations/automations.db-journal", // another one
		"knowledge/knowledge.sqlite-journal",    // and the knowledge store
		"graph.db-journal",                      // and the memory graph
	} {
		t.Run(name, func(t *testing.T) {
			home := firstStart(t)
			startupFile(t, home, name, "")
			if ok, err := identity.Joinable(home); err != nil || !ok {
				t.Fatalf("a start-up write in flight (%s) was called local work: %v %v", name, ok, err)
			}
		})
	}
}

// TestJoinableStillRefusesWhatOnlyLooksLikeATemporaryFile pins the other side:
// only a regular file of those names is a start's own leftover. A folder, a
// link, or any other name is something a person put there, and keeps refusing.
func TestJoinableStillRefusesWhatOnlyLooksLikeATemporaryFile(t *testing.T) {
	for _, tc := range []struct {
		name   string
		change func(*testing.T, string)
	}{
		{"a folder named like a temporary file", func(t *testing.T, h string) {
			if err := os.MkdirAll(filepath.Join(h, ".tmp-notes"), 0o700); err != nil {
				t.Fatal(err)
			}
		}},
		{"a link named like a temporary file", func(t *testing.T, h string) {
			if err := os.Symlink(filepath.Join(h, "identity.json"), filepath.Join(h, ".tmp-link")); err != nil {
				t.Skipf("no links here: %v", err)
			}
		}},
		{"a hidden file that is not a temporary file's name", func(t *testing.T, h string) { startupFile(t, h, ".tmp", "my notes") }},
		// A start's random part is digits. A name a person chose, in a place where
		// temporary files go, is theirs.
		{"a note named like a temporary identity file", func(t *testing.T, h string) { startupFile(t, h, ".tmp-notes", "my notes") }},
		{"a note named like a temporary settings file", func(t *testing.T, h string) { startupFile(t, h, ".config-mine.json", "my notes") }},
		{"a note named like a temporary services file", func(t *testing.T, h string) { startupFile(t, h, "services/.services-mine", "my notes") }},
		{"a note named like a temporary salt file", func(t *testing.T, h string) { startupFile(t, h, "v3/automations/.salt-mine", "my notes") }},
		// The app's saved state is judged by what it holds, so a copy of it that is
		// waiting to be renamed (or was left by a crash) is judged the same way.
		{"saved settings that were never renamed into place", func(t *testing.T, h string) {
			startupFile(t, h, "app/state.json.new", `{"setup_steps": 9}`)
		}},
		{"a temporary-looking name where only the start's files belong", func(t *testing.T, h string) { startupFile(t, h, "v3/.tmp-notes", "my notes") }},
		{"a journal with no database it belongs to", func(t *testing.T, h string) { startupFile(t, h, "v3/projects.db-journal", "x") }},
		// A journal a crash left behind is a database that must be recovered by a
		// writer before it can be read: not a start in flight, and not joinable.
		{"a hot journal a crash left beside the memory graph", func(t *testing.T, h string) { startupFile(t, h, "graph.db-journal", "not empty") }},
		{"a different state file beside the app's", func(t *testing.T, h string) { startupFile(t, h, "app/state.json.bak", "my settings") }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			home := firstStart(t)
			tc.change(t, home)
			if ok, _ := identity.Joinable(home); ok {
				t.Fatal("a person's own entry was called a start's leftover")
			}
		})
	}
}

// TestJoinableTheStartUpStateStillBeingRenamedIsJoinable: the app's own first
// state, in the file that is about to be renamed over state.json, is what a start
// writes and nothing of the person's.
func TestJoinableTheStartUpStateStillBeingRenamedIsJoinable(t *testing.T) {
	home := firstStart(t)
	startupFile(t, home, "app/state.json.new", "{}")
	if ok, err := identity.Joinable(home); err != nil || !ok {
		t.Fatalf("the start-up state in flight was called local work: %v %v", ok, err)
	}
}

// lockDatabase makes path a database that something is writing right now: its
// creator holds the exclusive lock SQLite takes while it makes the file, which is
// what a reader (Joinable) meets for the first moments of every start, and for
// seconds on a starved computer. The lock is held until release.
func lockDatabase(t *testing.T, path string) (release func()) {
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
	var once sync.Once
	release = func() {
		once.Do(func() {
			_ = tx.Rollback()
			_ = db.Close()
		})
	}
	t.Cleanup(release)
	return release
}

// TestJoinableWaitsForAHomeWhoseOnlyDatabaseIsBeingMade: the home answers the
// moment the write is done, not before and not as a refusal. The wait is real
// (the answer cannot come before the lock is let go), and it ends with the
// writer: a reader that gave up at once is what turned this into a refusal.
func TestJoinableWaitsForAHomeWhoseOnlyDatabaseIsBeingMade(t *testing.T) {
	home := t.TempDir()
	release := lockDatabase(t, filepath.Join(home, "v3", "automations", "automations.db"))
	const held = 300 * time.Millisecond
	started := time.Now()
	time.AfterFunc(held, release)
	ok, err := identity.Joinable(home)
	if err != nil || !ok {
		t.Fatalf("a home whose database was being made was refused: %v %v", ok, err)
	}
	if waited := time.Since(started); waited < held-50*time.Millisecond {
		t.Fatalf("the answer came after %v, before the writer let go (%v)", waited, held)
	}
}

// TestJoinableDoesNotWaitWhenItHasFoundWork: the wait is for what cannot be
// judged yet, and never delays a refusal that is already certain. A chat of the
// person's own is found past the locked database, and answers at once.
func TestJoinableDoesNotWaitWhenItHasFoundWork(t *testing.T) {
	home := t.TempDir()
	lockDatabase(t, filepath.Join(home, "v3", "automations", "automations.db"))
	startupFile(t, home, startupChat+"/transcript.jsonl", "{\"type\":\"message\",\"role\":\"user\",\"content\":\"hello\"}\n")
	started := time.Now()
	ok, err := identity.Joinable(home)
	if ok {
		t.Fatalf("a home with a chat in it was called joinable (err %v)", err)
	}
	if err != nil {
		t.Fatalf("work was reported as a failure to tell: %v", err)
	}
	if waited := time.Since(started); waited > 3*time.Second {
		t.Fatalf("a refusal that was already certain took %v", waited)
	}
}

// TestJoinableAMissingHomeIsReportedAtOnce: nothing is starting in a folder that
// is not there, so there is nothing to wait for.
func TestJoinableAMissingHomeIsReportedAtOnce(t *testing.T) {
	started := time.Now()
	ok, err := identity.Joinable(filepath.Join(t.TempDir(), "nowhere"))
	if ok || err == nil {
		t.Fatalf("a missing home answered %v, %v", ok, err)
	}
	if waited := time.Since(started); waited > 2*time.Second {
		t.Fatalf("a missing home was waited on for %v", waited)
	}
}
