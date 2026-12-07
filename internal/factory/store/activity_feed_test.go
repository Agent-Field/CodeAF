package store

import (
	"database/sql"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
)

// A NOTICE PAST ITS KEEP IS FORGOTTEN FOR EVERYONE, READ OR NOT, and a store
// with nothing that old is not written to: asking leaves no database behind
// on a server that never kept one.
func TestPruneActivityForgetsOldNoticesAndWritesNothingOtherwise(t *testing.T) {
	st := open(t)
	now := time.Date(2026, 11, 20, 9, 0, 0, 0, time.UTC)
	if n, err := st.PruneActivity(now); err != nil || n != 0 {
		t.Fatalf("an empty store forgot %d: %v", n, err)
	}
	if _, err := os.Stat(filepath.Join(st.Root(), WorkstreamsDB)); !os.IsNotExist(err) {
		t.Fatalf("asking what to forget made a database: %v", err)
	}
	notice := func(id string, age time.Duration) factory.ActivityNotice {
		return factory.ActivityNotice{ID: id, At: now.Add(-age).UnixMilli(), Title: id}
	}
	day := 24 * time.Hour
	for _, person := range []string{"kai", "mia"} {
		if err := st.ActivityUpdate(person, factory.ActivityUpdate{Notices: []factory.ActivityNotice{
			notice("old", ActivityKeepFor+day), notice("older", 2*ActivityKeepFor), notice("recent", ActivityKeepFor-day), notice("new", 0),
		}}); err != nil {
			t.Fatal(err)
		}
	}
	if err := st.ActivityUpdate("kai", factory.ActivityUpdate{Read: "old"}); err != nil {
		t.Fatal(err)
	}
	floor := now.Add(-ActivityKeepFor)
	if n, err := st.PruneActivity(floor); err != nil || n != 4 {
		t.Fatalf("forgot %d notices, want the two old ones of both people: %v", n, err)
	}
	if n, err := st.PruneActivity(floor); err != nil || n != 0 {
		t.Fatalf("a second pass forgot %d: %v", n, err)
	}
	for _, person := range []string{"kai", "mia"} {
		kept, err := st.ActivityKept(person)
		if err != nil || !reflect.DeepEqual(kept, map[string]bool{"recent": true, "new": true}) {
			t.Fatalf("%s keeps %v: %v", person, kept, err)
		}
		feed, err := st.ActivityFeed(person, 0, "")
		if err != nil || len(feed.Notices) != 2 || feed.Notices[0].ID != "new" || feed.Notices[1].ID != "recent" {
			t.Fatalf("%s reads %+v: %v", person, feed, err)
		}
	}
	if kept, err := st.ActivityKept("nobody"); err != nil || len(kept) != 0 {
		t.Fatalf("a person with no history keeps %v: %v", kept, err)
	}
}

// THE NEWS OF A WORKSTREAM'S THREADS IS ONE READ: the events of the kinds
// asked for, by task and oldest first, and no other workstream's.
func TestWorkstreamTaskEventsOfKindReadsEveryThreadAtOnce(t *testing.T) {
	st := open(t)
	event := func(id, task, kind string) factory.WorkstreamTaskEvent {
		return factory.WorkstreamTaskEvent{ID: id, Task: task, Kind: kind, Text: id, At: "2026-11-20T09:00:00Z"}
	}
	if err := st.EditWorkstreamTasks(func(w TaskWrite) error {
		if err := w.Append("ws_a",
			event("e1", "t1", factory.TaskEventComment), event("e2", "t2", factory.TaskEventMade),
			event("e3", "t1", factory.TaskEventState), event("e4", "t1", factory.TaskEventPosted), event("e5", "job:7", factory.TaskEventComment),
		); err != nil {
			return err
		}
		return w.Append("ws_b", event("e6", "t1", factory.TaskEventComment))
	}); err != nil {
		t.Fatal(err)
	}
	got, err := st.WorkstreamTaskEventsOfKind("ws_a", time.Time{}, factory.TaskEventComment, factory.TaskEventPosted, factory.TaskEventMade)
	if err != nil {
		t.Fatal(err)
	}
	ids := map[string][]string{}
	for task, events := range got {
		for _, e := range events {
			ids[task] = append(ids[task], e.ID)
		}
	}
	if want := map[string][]string{"t1": {"e1", "e4"}, "t2": {"e2"}, "job:7": {"e5"}}; !reflect.DeepEqual(ids, want) {
		t.Fatalf("read %v, want %v", ids, want)
	}
	if got, err := st.WorkstreamTaskEventsOfKind("ws_a", time.Time{}); err != nil || len(got) != 0 {
		t.Fatalf("no kinds asked for read %v: %v", got, err)
	}
}

// A READ OF RECENT NEWS LEAVES THE OLD IN THE DATABASE. A workstream keeps
// every comment it ever held; a reader that wants what is news since a day
// asks for that, and an event dated more than a day before it is not read.
// The cut is by the day, so an event within the day before still comes back
// for the reader to judge by its own time.
func TestWorkstreamTaskEventsOfKindReadsOnlyWhatIsRecent(t *testing.T) {
	st := open(t)
	at := func(id, when string) factory.WorkstreamTaskEvent {
		return factory.WorkstreamTaskEvent{ID: id, Task: "t1", Kind: factory.TaskEventComment, Text: id, At: when}
	}
	if err := st.EditWorkstreamTasks(func(w TaskWrite) error {
		return w.Append("ws_a",
			at("long-ago", "2025-01-05T09:00:00Z"), at("two-days-before", "2026-11-18T23:59:59.5Z"),
			at("the-day-before", "2026-11-19T00:00:00Z"), at("just-before", "2026-11-20T08:59:59.999Z"),
			at("after", "2026-11-20T09:00:01Z"), at("undated", ""),
		)
	}); err != nil {
		t.Fatal(err)
	}
	since := time.Date(2026, time.November, 20, 9, 0, 0, 0, time.UTC)
	got, err := st.WorkstreamTaskEventsOfKind("ws_a", since, factory.TaskEventComment)
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, e := range got["t1"] {
		ids = append(ids, e.ID)
	}
	if want := []string{"the-day-before", "just-before", "after"}; !reflect.DeepEqual(ids, want) {
		t.Fatalf("a read since %s answered %v, want %v", since.Format(time.RFC3339), ids, want)
	}
}

// EVERY ROW HAS AN ID OF ITS OWN THAT SAYS NOTHING. The history is keyed by
// what each notice is (a canvas comment's canvas and mark), which names its
// source; a row whose source its reader lost is sent under its own id
// instead. A page that ends on such a row leads to the next one from that
// id, as from a notice's, and a read mark by it lands on that row and no
// other person's.
func TestActivityRowsHaveIDsOfTheirOwnThatSayNothing(t *testing.T) {
	st := open(t)
	now := time.Date(2026, 11, 20, 9, 0, 0, 0, time.UTC)
	const secret = "cv_0123456789abcdef01234567"
	var notices []factory.ActivityNotice
	for i := range ActivityPageSize + 3 {
		notices = append(notices, factory.ActivityNotice{ID: "canvas/" + secret + "/mk_" + strconv.Itoa(i), At: now.Add(-time.Duration(i/2) * time.Minute).UnixMilli(), Title: "n" + strconv.Itoa(i)})
	}
	if err := st.ActivityUpdate("kai", factory.ActivityUpdate{Notices: notices}); err != nil {
		t.Fatal(err)
	}
	for _, by := range []string{"own id", "notice id"} {
		seen := map[string]bool{}
		var before int64
		var beforeID string
		var pages [][]factory.ActivityNotice
		for {
			feed, err := st.ActivityFeed("kai", before, beforeID)
			if err != nil {
				t.Fatal(err)
			}
			for _, n := range feed.Notices {
				if !strings.HasPrefix(n.ID, "canvas/"+secret+"/mk_") || !strings.HasPrefix(n.Pub, "n_") || strings.Contains(n.Pub, secret) || seen[n.Pub] {
					t.Fatalf("row %q has its own id %q", n.ID, n.Pub)
				}
				seen[n.Pub] = true
			}
			pages = append(pages, feed.Notices)
			if !feed.More {
				break
			}
			last := feed.Notices[len(feed.Notices)-1]
			before, beforeID = last.At, last.Pub
			if by == "notice id" {
				beforeID = last.ID
			}
		}
		if len(pages) != 2 || len(pages[0]) != ActivityPageSize || len(pages[1]) != 3 || len(seen) != ActivityPageSize+3 {
			t.Fatalf("paged by %s: %d rows over %d pages", by, len(seen), len(pages))
		}
	}
	feed, err := st.ActivityFeed("kai", 0, "")
	if err != nil {
		t.Fatal(err)
	}
	read := feed.Notices[1]
	if err := st.ActivityUpdate("kai", factory.ActivityUpdate{Read: read.Pub}); err != nil {
		t.Fatal(err)
	}
	again, err := st.ActivityFeed("kai", 0, "")
	if err != nil {
		t.Fatal(err)
	}
	for i, n := range again.Notices {
		if n.Read != (n.ID == read.ID) || n.Pub != feed.Notices[i].Pub {
			t.Fatalf("the read mark by a row's own id landed on %+v", n)
		}
	}
	// Another person's history is not reached by kai's row id.
	if err := st.ActivityUpdate("mia", factory.ActivityUpdate{Notices: notices[1:2]}); err != nil {
		t.Fatal(err)
	}
	if err := st.ActivityUpdate("mia", factory.ActivityUpdate{Read: read.Pub}); err != nil {
		t.Fatal(err)
	}
	if mine, err := st.ActivityFeed("mia", 0, ""); err != nil || len(mine.Notices) != 1 || mine.Notices[0].Read || mine.Notices[0].Pub == read.Pub {
		t.Fatalf("mia's history after a read by kai's row id: %+v %v", mine, err)
	}
}

// A HISTORY KEPT BEFORE ROWS HAD THEIR OWN IDS keeps every notice, its id and
// its read mark: each row is given its own id when the database is opened.
func TestActivityKeptBeforeRowIDsKeepsItsReadMarks(t *testing.T) {
	st := open(t)
	old, err := sql.Open("sqlite", filepath.Join(st.Root(), WorkstreamsDB))
	if err != nil {
		t.Fatal(err)
	}
	defer old.Close()
	if _, err := old.Exec(`CREATE TABLE activity_feed (person TEXT NOT NULL, id TEXT NOT NULL, at INTEGER NOT NULL, body BLOB NOT NULL, seen INTEGER NOT NULL DEFAULT 0, PRIMARY KEY (person, id));
		INSERT INTO activity_feed VALUES ('kai', 'share/canvas/cv_1', 2, '{"id":"share/canvas/cv_1","at":2,"title":"read"}', 1);
		INSERT INTO activity_feed VALUES ('kai', 'share/canvas/cv_2', 1, '{"id":"share/canvas/cv_2","at":1,"title":"unread"}', 0);`); err != nil {
		t.Fatal(err)
	}
	feed, err := st.ActivityFeed("kai", 0, "")
	if err != nil || len(feed.Notices) != 2 {
		t.Fatalf("the old history reads %+v: %v", feed, err)
	}
	if n := feed.Notices[0]; n.ID != "share/canvas/cv_1" || !n.Read || !strings.HasPrefix(n.Pub, "n_") {
		t.Fatalf("the read notice became %+v", n)
	}
	if n := feed.Notices[1]; n.ID != "share/canvas/cv_2" || n.Read || !strings.HasPrefix(n.Pub, "n_") || n.Pub == feed.Notices[0].Pub {
		t.Fatalf("the unread notice became %+v", n)
	}
	if err := st.ActivityUpdate("kai", factory.ActivityUpdate{Read: feed.Notices[1].Pub}); err != nil {
		t.Fatal(err)
	}
	if again, err := st.ActivityFeed("kai", 0, ""); err != nil || !again.Notices[1].Read || again.Notices[1].Pub != feed.Notices[1].Pub {
		t.Fatalf("a read mark by the row's own id: %+v %v", again, err)
	}
}
