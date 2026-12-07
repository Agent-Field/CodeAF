package serve

import (
	"net/http"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/acl"
	"github.com/Agent-Field/codeaf/internal/factory/api"
	"github.com/Agent-Field/codeaf/internal/factory/store"
)

func TestActivityHistoryIsPersonalAndReadStatusPersists(t *testing.T) {
	org := newWSOrg(t)
	notes := []factory.ActivityNotice{{
		ID: "task/example/question", At: org.now.UnixMilli(), Title: "Review the result", Source: "Example",
		Target: factory.ActivityTarget{Kind: "task", WS: "gone", Object: "example"},
	}}
	if err := org.st.ActivityUpdate("abir", factory.ActivityUpdate{Notices: notes}); err != nil {
		t.Fatal(err)
	}
	var feed factory.ActivityFeed
	org.do(t, "abir", http.MethodGet, "/v1/profile/activity", -1, nil, 200, &feed)
	if len(feed.Notices) != 1 || feed.Notices[0].Read || feed.Notices[0].Title != "Source unavailable" {
		t.Fatalf("initial notification: %+v", feed)
	}
	org.do(t, "mia", http.MethodPost, "/v1/profile/activity", -1, factory.ActivityUpdate{Read: notes[0].ID}, 204, nil)
	org.do(t, "abir", http.MethodGet, "/v1/profile/activity", -1, nil, 200, &feed)
	if feed.Notices[0].Read {
		t.Fatal("another person's acknowledgement changed my feed")
	}
	org.do(t, "abir", http.MethodPost, "/v1/profile/activity", -1, factory.ActivityUpdate{Read: notes[0].ID}, 204, nil)
	org.do(t, "abir", http.MethodGet, "/v1/profile/activity", -1, nil, 200, &feed)
	if len(feed.Notices) != 1 || !feed.Notices[0].Read {
		t.Fatalf("acknowledging should preserve the read row: %+v", feed)
	}
	org.do(t, "mia", http.MethodGet, "/v1/profile/activity", -1, nil, 200, &feed)
	if len(feed.Notices) != 0 {
		t.Fatalf("another account saw the notification: %+v", feed)
	}

	// A notice a window posts is dated by that window. One dated past tomorrow
	// would never age out of the history, so it is refused; today's is kept.
	ws := org.create(t, "abir", api.WorkstreamNew{Name: "Launch"})
	posted := func(at time.Time) factory.ActivityUpdate {
		return factory.ActivityUpdate{Notices: []factory.ActivityNotice{{ID: "client/" + at.Format(time.RFC3339), At: at.UnixMilli(), Title: "From a window",
			Target: factory.ActivityTarget{Kind: "workstream", WS: ws.ID}}}}
	}
	org.do(t, "abir", http.MethodPost, "/v1/profile/activity", -1, posted(org.h.clock().AddDate(1, 0, 0)), 422, nil)
	org.do(t, "abir", http.MethodPost, "/v1/profile/activity", -1, posted(org.h.clock()), 204, nil)
	org.do(t, "abir", http.MethodGet, "/v1/profile/activity", -1, nil, 200, &feed)
	if len(feed.Notices) != 2 {
		t.Fatalf("after one refused and one kept notice the history holds %d: %+v", len(feed.Notices), feed.Notices)
	}
}

// THE FIRST PAGE BRINGS THE HISTORY UP TO DATE WITHOUT WRITING IT AGAIN. News
// on a kept task is written when it happens; news on a Factory job's task is
// found by the read, once. Reading again changes nothing: the same notices,
// and a read mark stays.
func TestActivityFirstPageFindsNewsOnceAndKeepsReadMarks(t *testing.T) {
	o, path := taskOrg(t, "edit")
	ws := strings.TrimPrefix(path, "/v1/workstreams/")
	made := o.task(t, "santosh", path, api.TaskCreate{Title: "Draft notes", DoneBy: factory.TaskDoneBy{Kind: factory.TaskByAfi}})
	var said, onJob api.WorkstreamTaskEvent
	o.do(t, "abir", "POST", path+"/tasks/"+made.ID+"/comment", -1, map[string]string{"text": "Is the date final?"}, 201, &said)
	it, err := o.st.Create(factory.Item{Repo: "acme/api", Title: "Fix import", State: factory.StateRunning, Assignee: "santosh"})
	if err != nil {
		t.Fatal(err)
	}
	job := "job:" + strconv.Itoa(it.ID)
	o.do(t, "santosh", "PUT", path+"/jobs/"+strconv.Itoa(it.ID), -1, nil, 200, nil)
	o.do(t, "abir", "POST", path+"/tasks/"+job+"/comment", -1, map[string]string{"text": "The import still drops photos."}, 201, &onJob)
	if kept, err := o.st.ActivityKept("santosh"); err != nil || !kept["task/"+made.ID+"/event/"+said.ID] || kept["task/"+job+"/event/"+onJob.ID] {
		t.Fatalf("before a read the history holds the kept task's comment alone: %v %v", kept, err)
	}

	read := func() map[string]factory.ActivityNotice {
		t.Helper()
		var feed factory.ActivityFeed
		o.do(t, "santosh", http.MethodGet, "/v1/profile/activity", -1, nil, 200, &feed)
		out := map[string]factory.ActivityNotice{}
		for _, n := range feed.Notices {
			if _, twice := out[n.ID]; twice {
				t.Fatalf("notice %s is listed twice", n.ID)
			}
			out[n.ID] = n
		}
		return out
	}
	first := read()
	onTask, onJobTask := first["task/"+made.ID+"/event/"+said.ID], first["task/"+job+"/event/"+onJob.ID]
	if onTask.Title != "New comment on Draft notes" || onTask.Preview != "Is the date final?" || onTask.Target != (factory.ActivityTarget{Kind: "task", WS: ws, Object: made.ID, Sub: said.ID}) {
		t.Fatalf("the comment on a kept task: %+v in %+v", onTask, first)
	}
	if onJobTask.Title != "New comment on Fix import" || onJobTask.Preview != "The import still drops photos." || onJobTask.Target.Object != job {
		t.Fatalf("the comment on a job's task: %+v in %+v", onJobTask, first)
	}
	o.do(t, "santosh", http.MethodPost, "/v1/profile/activity", -1, factory.ActivityUpdate{Read: onJobTask.ID}, 204, nil)
	again := read()
	if len(again) != len(first) || !again[onJobTask.ID].Read || again[onTask.ID].Read {
		t.Fatalf("a second read changed the history: %+v then %+v", first, again)
	}
}

// A NOTICE IS KEPT FOR store.ActivityKeepFor AND THEN FORGOTTEN, read or not
// and whoever it was for, when anyone next opens their history. The read that
// walks a person's work does not bring an old notice back.
func TestActivityPastItsKeepIsForgottenAndNotFoundAgain(t *testing.T) {
	o, path := taskOrg(t, "edit")
	made := o.task(t, "santosh", path, api.TaskCreate{Title: "Draft notes", DoneBy: factory.TaskDoneBy{Kind: factory.TaskByAfi}})
	var said api.WorkstreamTaskEvent
	o.do(t, "abir", "POST", path+"/tasks/"+made.ID+"/comment", -1, map[string]string{"text": "Is the date final?"}, 201, &said)
	commented := "task/" + made.ID + "/event/" + said.ID
	seeded := func(id string, age time.Duration) factory.ActivityNotice {
		return factory.ActivityNotice{ID: id, At: o.now.Add(-age).UnixMilli(), Title: "Kept", Target: factory.ActivityTarget{Kind: "task", WS: "gone", Object: "example"}}
	}
	day := 24 * time.Hour
	for _, person := range []string{"santosh", "mia"} {
		if err := o.st.ActivityUpdate(person, factory.ActivityUpdate{Notices: []factory.ActivityNotice{
			seeded("old", store.ActivityKeepFor+day), seeded("recent", store.ActivityKeepFor-day),
		}}); err != nil {
			t.Fatal(err)
		}
	}
	ids := func(who string) []string {
		t.Helper()
		var feed factory.ActivityFeed
		o.do(t, who, http.MethodGet, "/v1/profile/activity", -1, nil, 200, &feed)
		var out []string
		for _, n := range feed.Notices {
			// A seeded notice's source is gone, so it is sent under the row's
			// own id, which says nothing: it is known by being blanked.
			if n.Target.Kind == "" {
				out = append(out, n.Title)
				continue
			}
			out = append(out, n.ID)
		}
		slices.Sort(out)
		return out
	}
	want := []string{"Source unavailable", commented}
	slices.Sort(want)
	if got := ids("santosh"); !slices.Equal(got, want) {
		t.Fatalf("santosh's history is %v, want %v", got, want)
	}
	// One person's read forgot the old notice for everyone.
	if kept, err := o.st.ActivityKept("mia"); err != nil || kept["old"] || !kept["recent"] {
		t.Fatalf("mia's history after santosh read: %v %v", kept, err)
	}

	// A comment older than the keep is still in its task's thread, and the
	// walk over santosh's tasks still finds it there: it is not written back
	// into a history that forgot it.
	ws := strings.TrimPrefix(path, "/v1/workstreams/")
	if _, err := o.st.PruneActivity(o.now.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	said.At = o.now.Add(-store.ActivityKeepFor - day).Format(time.RFC3339Nano)
	if err := o.st.EditWorkstreamTasks(func(w store.TaskWrite) error { return w.Replace(ws, said) }); err != nil {
		t.Fatal(err)
	}
	if got := ids("santosh"); len(got) != 0 {
		t.Fatalf("a comment past the keep was found again: %v", got)
	}
	if kept, err := o.st.ActivityKept("santosh"); err != nil || len(kept) != 0 {
		t.Fatalf("the read wrote an old notice back: %v %v", kept, err)
	}
	// The same comment inside the keep is found, so the walk was looking.
	said.At = o.now.Add(-store.ActivityKeepFor + day).Format(time.RFC3339Nano)
	if err := o.st.EditWorkstreamTasks(func(w store.TaskWrite) error { return w.Replace(ws, said) }); err != nil {
		t.Fatal(err)
	}
	if got := ids("santosh"); !slices.Equal(got, []string{commented}) {
		t.Fatalf("a comment inside the keep was not found by the walk: %v", got)
	}
}

// activityOf is who's history, first page.
func (o *wsOrg) activityOf(t *testing.T, who string) []factory.ActivityNotice {
	t.Helper()
	var feed factory.ActivityFeed
	o.do(t, who, http.MethodGet, "/v1/profile/activity", -1, nil, 200, &feed)
	return feed.Notices
}

// noticesTitled is the notices among all with this title, and how many of
// them are unread.
func noticesTitled(all []factory.ActivityNotice, title string) (out []factory.ActivityNotice, unread int) {
	for _, n := range all {
		if n.Title == title {
			out = append(out, n)
			if !n.Read {
				unread++
			}
		}
	}
	return out, unread
}

// A SHARE GIVEN AGAIN IS NEWS AGAIN. mia reads that Pantry was shared with
// her; it is taken away and shared again, and her history holds a new unread
// notice beside the read one. Reading the history again adds nothing, and a
// grant that gives her nothing she does not already hold (the Share sheet
// lowering a role adds the lower grant first) is not news.
func TestAShareGivenAgainIsANewNotice(t *testing.T) {
	o := newWSOrg(t)
	ws := o.create(t, "santosh", api.WorkstreamNew{Name: "Pantry"})
	grants := accessWorkstreamPath(ws.ID) + "/grants"
	const title = "Pantry shared with you"
	var first acl.Grant
	o.do(t, "santosh", "POST", grants, -1, personGrant("mia", "edit"), 201, &first)
	told, unread := noticesTitled(o.activityOf(t, "mia"), title)
	if len(told) != 1 || unread != 1 {
		t.Fatalf("after the first share mia holds %+v", told)
	}
	o.do(t, "mia", http.MethodPost, "/v1/profile/activity", -1, factory.ActivityUpdate{Read: told[0].ID}, 204, nil)

	// Lowering her to view adds the lower grant first: she gains nothing.
	var lower acl.Grant
	o.do(t, "santosh", "POST", grants, -1, personGrant("mia", "view"), 201, &lower)
	o.do(t, "santosh", "DELETE", grants+"/"+first.ID, -1, nil, 204, nil)
	if told, unread = noticesTitled(o.activityOf(t, "mia"), title); len(told) != 1 || unread != 0 {
		t.Fatalf("a grant that gave mia nothing new was news: %+v", told)
	}

	o.do(t, "santosh", "DELETE", grants+"/"+lower.ID, -1, nil, 204, nil)
	o.do(t, "santosh", "POST", grants, -1, personGrant("mia", "view"), 201, nil)
	for range 2 {
		told, unread = noticesTitled(o.activityOf(t, "mia"), title)
		if len(told) != 2 || unread != 1 || told[0].ID == told[1].ID {
			t.Fatalf("after the share was given again mia holds %+v", told)
		}
	}
}

// A TASK HANDED BACK IS NEWS AGAIN. santosh hands abir a task and abir reads
// it; abir hands it back and santosh hands it to abir once more. abir's
// history holds one new unread notice. Reading the history again and an
// edit to the task that hands nothing add none.
func TestATaskHandedBackIsANewNotice(t *testing.T) {
	o, path := taskOrg(t, "edit")
	task := o.task(t, "santosh", path, api.TaskCreate{Title: "Draft notes", DoneBy: factory.TaskDoneBy{Kind: factory.TaskByAfi}})
	url := path + "/tasks/" + task.ID
	const title = "Task assigned to you"
	o.do(t, "santosh", "POST", url+"/transfer", task.Rev, map[string]string{"owner_id": "abir"}, 200, &task)
	told, unread := noticesTitled(o.activityOf(t, "abir"), title)
	if len(told) != 1 || unread != 1 {
		t.Fatalf("after the first hand abir holds %+v", told)
	}
	o.do(t, "abir", http.MethodPost, "/v1/profile/activity", -1, factory.ActivityUpdate{Read: told[0].ID}, 204, nil)

	o.do(t, "abir", "POST", url+"/transfer", task.Rev, map[string]string{"owner_id": "santosh"}, 200, &task)
	o.now = o.now.Add(time.Minute)
	o.do(t, "santosh", "POST", url+"/transfer", task.Rev, map[string]string{"owner_id": "abir"}, 200, &task)
	check := func(when string) {
		t.Helper()
		told, unread = noticesTitled(o.activityOf(t, "abir"), title)
		if len(told) != 2 || unread != 1 || told[0].ID == told[1].ID {
			t.Fatalf("%s abir holds %+v", when, told)
		}
	}
	check("after the task was handed back")
	check("after a second read")
	o.now = o.now.Add(time.Minute)
	retitled := "Draft the notes"
	o.do(t, "abir", "PATCH", url, task.Rev, map[string]any{"title": retitled}, 200, &task)
	check("after an edit that hands nothing")
}
