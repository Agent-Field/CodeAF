package serve

import (
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/store"
)

func inboxText(s string) *string { return &s }

// A PERSON READS AND WRITES ONLY THEIR OWN MARKS, every write is stamped with
// the server's clock, and a read since a moment hears only what changed from
// then; at is the clock the next read passes as since.
func TestInboxMarksArePersonalAndStampedByTheServer(t *testing.T) {
	org := newWSOrg(t)
	const path = "/v1/profile/inbox-marks"
	var got factory.InboxMarks
	org.do(t, "abir", http.MethodGet, path, -1, nil, 200, &got)
	if got.Marks == nil || len(got.Marks) != 0 || got.At != org.now.UnixMilli() {
		t.Fatalf("an empty read: %+v", got)
	}
	org.do(t, "abir", http.MethodPost, path, -1, factory.InboxMarksWrite{Marks: []factory.InboxMarkWrite{
		{Key: "task/ws/t1", Read: inboxText("3")}, {Key: "ask/a1", Done: inboxText("1")},
	}}, 200, &got)
	first := org.now.UnixMilli()
	if len(got.Marks) != 2 || got.Marks[0] != (factory.InboxMark{Key: "task/ws/t1", Read: "3", At: first}) || got.At != first {
		t.Fatalf("the write answered %+v", got)
	}

	org.now = org.now.Add(time.Minute)
	org.do(t, "abir", http.MethodPost, path, -1, map[string]any{"marks": []map[string]any{{"key": "task/ws/t1", "done": "3", "snooze_until": 99}}}, 200, &got)
	if got.Marks[0] != (factory.InboxMark{Key: "task/ws/t1", Read: "3", Done: "3", SnoozeUntil: 99, At: org.now.UnixMilli()}) {
		t.Fatalf("a partial write answered %+v", got)
	}
	org.do(t, "abir", http.MethodGet, path+"?since="+strconv.FormatInt(org.now.UnixMilli(), 10), -1, nil, 200, &got)
	if len(got.Marks) != 1 || got.Marks[0].Key != "task/ws/t1" {
		t.Fatalf("since the last write: %+v", got)
	}
	org.do(t, "abir", http.MethodGet, path, -1, nil, 200, &got)
	if len(got.Marks) != 2 {
		t.Fatalf("every mark: %+v", got)
	}

	// Another person's marks are theirs: mia sees none of abir's, and her
	// write to the same key leaves his alone.
	org.do(t, "mia", http.MethodGet, path, -1, nil, 200, &got)
	if len(got.Marks) != 0 {
		t.Fatalf("mia reads abir's marks: %+v", got)
	}
	org.do(t, "mia", http.MethodPost, path, -1, factory.InboxMarksWrite{Marks: []factory.InboxMarkWrite{{Key: "ask/a1", Done: inboxText("")}}}, 200, nil)
	org.do(t, "abir", http.MethodGet, path, -1, nil, 200, &got)
	for _, m := range got.Marks {
		if m.Key == "ask/a1" && m.Done != "1" {
			t.Fatalf("mia's write changed abir's mark: %+v", got)
		}
	}
	if marks, err := org.st.InboxMarks("mia", 0); err != nil || len(marks) != 1 || marks[0].Done != "" {
		t.Fatalf("mia's own mark: %+v %v", marks, err)
	}

	// A full read forgets the marks nobody wrote for the activity keep.
	if _, err := org.st.WriteInboxMarks("abir", []factory.InboxMarkWrite{{Key: "old", Read: inboxText("1")}}, org.now.Add(-store.ActivityKeepFor-time.Second)); err != nil {
		t.Fatal(err)
	}
	org.do(t, "abir", http.MethodGet, path+"?since=1", -1, nil, 200, &got)
	if len(got.Marks) != 3 {
		t.Fatalf("a read since a moment forgets nothing: %+v", got)
	}
	org.do(t, "abir", http.MethodGet, path, -1, nil, 200, &got)
	if len(got.Marks) != 2 {
		t.Fatalf("after the keep: %+v", got)
	}
}

// A WRITE OUTSIDE THE BOUNDS IS REFUSED WHOLE, and nothing of it is kept.
func TestInboxMarksRefuseWhatIsOutOfBounds(t *testing.T) {
	org := newWSOrg(t)
	const path = "/v1/profile/inbox-marks"
	many := make([]factory.InboxMarkWrite, factory.InboxMarksWriteMax+1)
	for i := range many {
		many[i] = factory.InboxMarkWrite{Key: "k" + strconv.Itoa(i)}
	}
	negative := int64(-1)
	for name, body := range map[string]factory.InboxMarksWrite{
		"too many":    {Marks: many},
		"empty key":   {Marks: []factory.InboxMarkWrite{{Key: "ok"}, {Key: ""}}},
		"long key":    {Marks: []factory.InboxMarkWrite{{Key: "ok"}, {Key: strings.Repeat("k", factory.InboxMarkKeyMax+1)}}},
		"long read":   {Marks: []factory.InboxMarkWrite{{Key: "ok"}, {Key: "x", Read: inboxText(strings.Repeat("r", factory.InboxMarkRevMax+1))}}},
		"long done":   {Marks: []factory.InboxMarkWrite{{Key: "ok"}, {Key: "x", Done: inboxText(strings.Repeat("d", factory.InboxMarkRevMax+1))}}},
		"before 1970": {Marks: []factory.InboxMarkWrite{{Key: "ok"}, {Key: "x", SnoozeUntil: &negative}}},
	} {
		t.Run(name, func(t *testing.T) {
			org.do(t, "abir", http.MethodPost, path, -1, body, 400, nil)
		})
	}
	org.do(t, "abir", http.MethodGet, path+"?since=soon", -1, nil, 400, nil)
	org.do(t, "abir", http.MethodGet, path+"?since=-5", -1, nil, 400, nil)
	org.do(t, "abir", http.MethodPost, path, -1, map[string]any{"marks": []map[string]any{{"key": "x", "seen": true}}}, 422, nil)
	if marks, err := org.st.InboxMarks("abir", 0); err != nil || len(marks) != 0 {
		t.Fatalf("a refused write kept %+v: %v", marks, err)
	}
	// The longest of everything is kept.
	full := factory.InboxMarkWrite{Key: strings.Repeat("k", factory.InboxMarkKeyMax), Read: inboxText(strings.Repeat("r", factory.InboxMarkRevMax)), Done: inboxText(strings.Repeat("d", factory.InboxMarkRevMax))}
	org.do(t, "abir", http.MethodPost, path, -1, factory.InboxMarksWrite{Marks: []factory.InboxMarkWrite{full}}, 200, nil)
}
