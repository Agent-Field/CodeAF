package store

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
)

func markText(s string) *string  { return &s }
func markMoment(ms int64) *int64 { return &ms }

// inboxKeeper is the one shape an organization's store and one computer's
// file share, so the same round trip is held against both.
type inboxKeeper struct {
	read  func(since int64) ([]factory.InboxMark, error)
	write func(marks []factory.InboxMarkWrite, at time.Time) ([]factory.InboxMark, error)
	prune func(before time.Time) (int64, error)
	file  string
}

func inboxKeepers(t *testing.T) map[string]inboxKeeper {
	st := open(t)
	path := filepath.Join(t.TempDir(), "v3", "inbox_marks.db")
	local := OpenInboxMarksFile(path)
	t.Cleanup(func() { _ = local.Close() })
	return map[string]inboxKeeper{
		"organization": {
			read: func(since int64) ([]factory.InboxMark, error) { return st.InboxMarks("kai", since) },
			write: func(m []factory.InboxMarkWrite, at time.Time) ([]factory.InboxMark, error) {
				return st.WriteInboxMarks("kai", m, at)
			},
			prune: st.PruneInboxMarks,
			file:  filepath.Join(st.Root(), WorkstreamsDB),
		},
		"personal": {read: local.Marks, write: local.Write, prune: local.Prune, file: path},
	}
}

// A MARK IS ONE STATE PER ITEM, LAST WRITE WINS: an omitted part is kept, an
// empty one is cleared and the cleared mark is still heard by a reader asking
// since, every write is stamped with the keeper's clock, and a mark nobody
// wrote for the activity keep is forgotten, unless it is Done (kept until the
// person takes Done off). A read before any write makes no
// database.
func TestInboxMarksRoundTripPartialClearSinceAndPrune(t *testing.T) {
	for name, k := range inboxKeepers(t) {
		t.Run(name, func(t *testing.T) {
			now := time.Date(2026, 12, 7, 9, 0, 0, 0, time.UTC)
			if marks, err := k.read(0); err != nil || marks == nil || len(marks) != 0 {
				t.Fatalf("an empty keeper reads %#v: %v", marks, err)
			}
			if n, err := k.prune(now); err != nil || n != 0 {
				t.Fatalf("an empty keeper forgot %d: %v", n, err)
			}
			if _, err := os.Stat(k.file); !os.IsNotExist(err) {
				t.Fatalf("reading made a database: %v", err)
			}
			wrote, err := k.write([]factory.InboxMarkWrite{
				{Key: "task/a", Read: markText("r1")},
				{Key: "task/b", Read: markText("r1"), Done: markText("r1"), SnoozeUntil: markMoment(now.Add(time.Hour).UnixMilli())},
			}, now)
			want := []factory.InboxMark{
				{Key: "task/a", Read: "r1", At: now.UnixMilli()},
				{Key: "task/b", Read: "r1", Done: "r1", SnoozeUntil: now.Add(time.Hour).UnixMilli(), At: now.UnixMilli()},
			}
			if err != nil || !reflect.DeepEqual(wrote, want) {
				t.Fatalf("first write answered %+v: %v", wrote, err)
			}

			later := now.Add(time.Minute)
			wrote, err = k.write([]factory.InboxMarkWrite{
				{Key: "task/a", Done: markText("r2"), Cleared: markText("r2")},  // read kept
				{Key: "task/b", Done: markText(""), SnoozeUntil: markMoment(0)}, // both cleared, read kept
			}, later)
			want = []factory.InboxMark{
				{Key: "task/a", Read: "r1", Done: "r2", Cleared: "r2", At: later.UnixMilli()},
				{Key: "task/b", Read: "r1", At: later.UnixMilli()},
			}
			if err != nil || !reflect.DeepEqual(wrote, want) {
				t.Fatalf("partial write answered %+v: %v", wrote, err)
			}
			if all, err := k.read(0); err != nil || !reflect.DeepEqual(all, want) {
				t.Fatalf("every mark reads %+v: %v", all, err)
			}

			last := later.Add(time.Minute)
			if _, err := k.write([]factory.InboxMarkWrite{{Key: "task/c", Read: markText("r9")}}, last); err != nil {
				t.Fatal(err)
			}
			since, err := k.read(last.UnixMilli())
			if err != nil || len(since) != 1 || since[0].Key != "task/c" {
				t.Fatalf("since the last write reads %+v: %v", since, err)
			}
			if since, err := k.read(later.UnixMilli()); err != nil || len(since) != 3 {
				t.Fatalf("a mark written in the millisecond asked for is heard: %+v %v", since, err)
			}

			if _, err := k.write([]factory.InboxMarkWrite{{Key: strings.Repeat("k", factory.InboxMarkKeyMax+1)}}, last); !errors.Is(err, factory.ErrInboxMarks) {
				t.Fatalf("a long key was kept: %v", err)
			}

			floor := last.Add(time.Second)
			if n, err := k.prune(later.Add(time.Second)); err != nil || n != 1 {
				t.Fatalf("forgot %d marks, want the one not Done written before the floor: %v", n, err)
			}
			if n, err := k.prune(later.Add(time.Second)); err != nil || n != 0 {
				t.Fatalf("a second pass forgot %d: %v", n, err)
			}
			if all, err := k.read(0); err != nil || len(all) != 2 || all[0].Key != "task/a" || all[1].Key != "task/c" {
				t.Fatalf("after the prune, the Done mark and the new one stay: %+v %v", all, err)
			}
			if n, err := k.prune(floor); err != nil || n != 1 {
				t.Fatalf("forgot %d: %v", n, err)
			}
			// Done taken off: the mark is an ordinary one again, forgotten with its age.
			if _, err := k.write([]factory.InboxMarkWrite{{Key: "task/a", Done: markText("")}}, floor); err != nil {
				t.Fatal(err)
			}
			if n, err := k.prune(floor.Add(time.Second)); err != nil || n != 1 {
				t.Fatalf("a mark no longer Done was kept: forgot %d: %v", n, err)
			}
		})
	}
}

// A REMINDER STILL AHEAD IS NOT FORGOTTEN: Remind me later set months ahead
// keeps its mark past the keep, and the mark goes only once both its last
// write and its reminder are older than the floor.
func TestInboxMarksPruneKeepsAReminderStillAhead(t *testing.T) {
	for name, k := range inboxKeepers(t) {
		t.Run(name, func(t *testing.T) {
			wrote := time.Date(2026, 6, 1, 9, 0, 0, 0, time.UTC)
			remind := wrote.Add(200 * 24 * time.Hour)
			if _, err := k.write([]factory.InboxMarkWrite{{Key: "task/far", SnoozeUntil: markMoment(remind.UnixMilli())}}, wrote); err != nil {
				t.Fatal(err)
			}
			floor := wrote.Add(100 * 24 * time.Hour)
			if n, err := k.prune(floor); err != nil || n != 0 {
				t.Fatalf("forgot %d marks whose reminder is still ahead of the floor: %v", n, err)
			}
			if n, err := k.prune(remind.Add(time.Second)); err != nil || n != 1 {
				t.Fatalf("forgot %d once the reminder passed the floor too: %v", n, err)
			}
		})
	}
}

// A PERSON'S MARKS ARE THEIR OWN on an organization's store.
func TestInboxMarksArePerPerson(t *testing.T) {
	st := open(t)
	now := time.Now()
	if _, err := st.WriteInboxMarks("kai", []factory.InboxMarkWrite{{Key: "x", Read: markText("1")}}, now); err != nil {
		t.Fatal(err)
	}
	if _, err := st.WriteInboxMarks("mia", []factory.InboxMarkWrite{{Key: "x", Done: markText("2")}}, now); err != nil {
		t.Fatal(err)
	}
	kai, _ := st.InboxMarks("kai", 0)
	mia, _ := st.InboxMarks("mia", 0)
	if len(kai) != 1 || kai[0].Read != "1" || kai[0].Done != "" || len(mia) != 1 || mia[0].Done != "2" || mia[0].Read != "" {
		t.Fatalf("kai %+v, mia %+v", kai, mia)
	}
}

// ONE COMPUTER'S MARKS OUTLIVE ITS ENGINE: a file opened again reads what the
// last one wrote, and a closed file refuses.
func TestInboxMarksFileSurvivesReopen(t *testing.T) {
	path := filepath.Join(t.TempDir(), "inbox_marks.db")
	first := OpenInboxMarksFile(path)
	if _, err := first.Write([]factory.InboxMarkWrite{{Key: "x", Read: markText("1")}}, time.Now()); err != nil {
		t.Fatal(err)
	}
	if err := first.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := first.Marks(0); err == nil {
		t.Fatal("a closed file answered a read")
	}
	again := OpenInboxMarksFile(path)
	defer again.Close()
	if marks, err := again.Marks(0); err != nil || len(marks) != 1 || marks[0].Read != "1" {
		t.Fatalf("reopened: %+v %v", marks, err)
	}
}

// A TABLE MADE BEFORE CLEARED gets the column when it is opened again.
func TestInboxMarksFileAddsClearedToAnOlderTable(t *testing.T) {
	path := filepath.Join(t.TempDir(), "v3", "inbox_marks.db")
	old := OpenInboxMarksFile(path)
	db, err := old.open(true)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`DROP TABLE inbox_marks; CREATE TABLE inbox_marks (person TEXT NOT NULL, key TEXT NOT NULL,
		read TEXT NOT NULL DEFAULT '', done TEXT NOT NULL DEFAULT '', snooze_until INTEGER NOT NULL DEFAULT 0,
		at INTEGER NOT NULL, PRIMARY KEY (person, key));
		INSERT INTO inbox_marks (person, key, done, at) VALUES ('personal', 'task/a', 'r1', 1)`); err != nil {
		t.Fatal(err)
	}
	_ = old.Close()
	f := OpenInboxMarksFile(path)
	t.Cleanup(func() { _ = f.Close() })
	at := time.UnixMilli(5)
	wrote, err := f.Write([]factory.InboxMarkWrite{{Key: "task/a", Cleared: markText("r1")}}, at)
	if err != nil || len(wrote) != 1 || wrote[0].Done != "r1" || wrote[0].Cleared != "r1" {
		t.Fatalf("cleared on an older table: %+v %v", wrote, err)
	}
}
