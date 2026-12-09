package appwire

import (
	"context"
	"encoding/json"
	"net/http"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/Agent-Field/codeaf/internal/factory"
)

// inboxMarksEngine carries organization requests, keeps Personal's marks in
// memory and records every inbox_marks.changed it is told.
type inboxMarksEngine struct {
	orgAccessEngine
	answer  factory.InboxMarks
	since   []int64
	wrote   [][]factory.InboxMarkWrite
	changed []InboxMarksChanged
}

func (e *inboxMarksEngine) FactoryOrgCall(ctx context.Context, conn string, req OrgRequest, out any) error {
	_ = e.orgAccessEngine.FactoryOrgCall(ctx, conn, req, out)
	*out.(*factory.InboxMarks) = e.answer
	return nil
}

func (e *inboxMarksEngine) InboxMarks(since int64) (factory.InboxMarks, error) {
	e.since = append(e.since, since)
	return e.answer, nil
}

func (e *inboxMarksEngine) SetInboxMarks(marks []factory.InboxMarkWrite) (factory.InboxMarks, error) {
	e.wrote = append(e.wrote, marks)
	return e.answer, nil
}

func (e *inboxMarksEngine) InboxMarksChanged(ev InboxMarksChanged) { e.changed = append(e.changed, ev) }

// THE ORGANIZATION'S MARKS ARE ONE FIXED REQUEST EACH: since rides the query
// only when it is set, a write carries its marks as they came (an omitted
// part stays omitted, an empty one is sent empty), and a write that succeeded
// is told to every window with its connection and the server's at.
func TestOrgInboxMarksBuildOneFixedRequestEachAndTellTheWindows(t *testing.T) {
	read := func(s string) *string { return &s }
	e := &inboxMarksEngine{answer: factory.InboxMarks{At: 42}}
	for _, c := range []struct {
		params string
		want   string
	}{
		{`{"connection":"c1"}`, "/v1/profile/inbox-marks"},
		{`{"connection":"c1","since":0}`, "/v1/profile/inbox-marks"},
		{`{"connection":"c1","since":1765000000000}`, "/v1/profile/inbox-marks?since=1765000000000"},
	} {
		e.got = nil
		out, err := methods["factory.org_inbox_marks"].call(e, json.RawMessage(c.params))
		if err != nil {
			t.Fatal(err)
		}
		if len(e.got) != 1 || e.got[0].Method != http.MethodGet || e.got[0].Path != c.want {
			t.Errorf("%s built %+v, want GET %s", c.params, e.got, c.want)
		}
		if m := out.(*factory.InboxMarks); m.Marks == nil || m.At != 42 {
			t.Errorf("answer %+v", m)
		}
	}
	if len(e.changed) != 0 {
		t.Fatalf("a read told the windows: %+v", e.changed)
	}

	e.got = nil
	e.answer = factory.InboxMarks{Marks: []factory.InboxMark{{Key: "task/t1", Read: "3", At: 43}}, At: 43}
	out, err := methods["factory.org_inbox_marks_set"].call(e, json.RawMessage(`{"connection":"c1","marks":[{"key":"task/t1","read":"3"},{"key":"ask/a1","done":""}]}`))
	if err != nil {
		t.Fatal(err)
	}
	want := OrgRequest{Method: http.MethodPost, Path: "/v1/profile/inbox-marks", MaxAnswer: 4 << 20,
		Body: factory.InboxMarksWrite{Marks: []factory.InboxMarkWrite{{Key: "task/t1", Read: read("3")}, {Key: "ask/a1", Done: read("")}}}}
	if len(e.got) != 1 || !reflect.DeepEqual(e.got[0], want) {
		t.Fatalf("built %+v, want %+v", e.got, want)
	}
	body, _ := json.Marshal(e.got[0].Body)
	if string(body) != `{"marks":[{"key":"task/t1","read":"3"},{"key":"ask/a1","done":""}]}` {
		t.Fatalf("the body sent is %s", body)
	}
	if m := out.(*factory.InboxMarks); !reflect.DeepEqual(*m, e.answer) {
		t.Fatalf("answer %+v", m)
	}
	if !reflect.DeepEqual(e.changed, []InboxMarksChanged{{Connection: "c1", At: 43}}) {
		t.Fatalf("the windows were told %+v", e.changed)
	}
}

// PERSONAL'S MARKS ARE THIS ENGINE'S: the methods reach its keeper and never
// an organization, and a write is told to every window without a connection.
func TestPersonalInboxMarksAreKeptByTheEngine(t *testing.T) {
	e := &inboxMarksEngine{answer: factory.InboxMarks{At: 7}}
	out, err := methods["factory.inbox_marks"].call(e, json.RawMessage(`{"since":5}`))
	if err != nil || !slices.Equal(e.since, []int64{5}) || out.(*factory.InboxMarks).Marks == nil {
		t.Fatalf("read: %v %v %+v", err, e.since, out)
	}
	if _, err := methods["factory.inbox_marks"].call(e, json.RawMessage(`{}`)); err != nil || !slices.Equal(e.since, []int64{5, 0}) {
		t.Fatalf("read of every mark: %v %v", err, e.since)
	}
	if _, err := methods["factory.inbox_marks_set"].call(e, json.RawMessage(`{"marks":[{"key":"k","snooze_until":9}]}`)); err != nil {
		t.Fatal(err)
	}
	if len(e.wrote) != 1 || len(e.wrote[0]) != 1 || e.wrote[0][0].Key != "k" || *e.wrote[0][0].SnoozeUntil != 9 || e.wrote[0][0].Read != nil {
		t.Fatalf("wrote %+v", e.wrote)
	}
	if !reflect.DeepEqual(e.changed, []InboxMarksChanged{{At: 7}}) || len(e.got) != 0 {
		t.Fatalf("told %+v, sent %+v", e.changed, e.got)
	}
	ev, _ := json.Marshal(e.changed[0])
	if string(ev) != `{"at":7}` {
		t.Fatalf("the Personal event is %s", ev)
	}
}

// A WRITE OUTSIDE THE BOUNDS NEVER LEAVES THE ENGINE, and nobody is told.
func TestInboxMarksRefuseWhatIsOutOfBounds(t *testing.T) {
	many := `{"key":"k"}` + strings.Repeat(`,{"key":"k"}`, factory.InboxMarksWriteMax)
	for _, method := range []string{"factory.org_inbox_marks_set", "factory.inbox_marks_set"} {
		for _, marks := range []string{
			`[` + many + `]`,
			`[{"key":""}]`,
			`[{"key":"` + strings.Repeat("k", factory.InboxMarkKeyMax+1) + `"}]`,
			`[{"key":"k","read":"` + strings.Repeat("r", factory.InboxMarkRevMax+1) + `"}]`,
			`[{"key":"k","done":"` + strings.Repeat("d", factory.InboxMarkRevMax+1) + `"}]`,
			`[{"key":"k","snooze_until":-1}]`,
		} {
			e := &inboxMarksEngine{}
			_, err := methods[method].call(e, json.RawMessage(`{"connection":"c1","marks":`+marks+`}`))
			if wireCode(t, err) != CodeBadParams || len(e.got) != 0 || len(e.wrote) != 0 || len(e.changed) != 0 {
				t.Errorf("%s took %.60s: %v", method, marks, err)
			}
		}
	}
	for _, method := range []string{"factory.org_inbox_marks", "factory.inbox_marks"} {
		e := &inboxMarksEngine{}
		if _, err := methods[method].call(e, json.RawMessage(`{"connection":"c1","since":-1}`)); wireCode(t, err) != CodeBadParams || len(e.got) != 0 || len(e.since) != 0 {
			t.Errorf("%s took a negative since: %v", method, err)
		}
	}
}

// THE WORD IS SAID BY AN ENGINE THAT SERVES ALL FOUR METHODS AND BY NO OTHER,
// and its event has a shape the schema describes.
func TestInboxMarksWordAndEvent(t *testing.T) {
	if FeatureInboxMarks != "inbox_marks" || EventInboxMarksChanged != "inbox_marks.changed" {
		t.Fatalf("the words changed spelling: %q %q", FeatureInboxMarks, EventInboxMarksChanged)
	}
	if !slices.Contains(withInboxMarksFeature(Hello{}, &inboxMarksEngine{}).Features, FeatureInboxMarks) {
		t.Fatal("an engine that serves the marks did not say so")
	}
	for _, e := range []Engine{&fakeEngine{}, &factoryEngine{}, &orgAccessEngine{}} {
		if slices.Contains(withInboxMarksFeature(Hello{}, e).Features, FeatureInboxMarks) {
			t.Errorf("%T said %q", e, FeatureInboxMarks)
		}
	}
	if _, err := methods["factory.inbox_marks"].call(&orgAccessEngine{}, json.RawMessage(`{}`)); wireCode(t, err) != CodeUnknownMethod {
		t.Errorf("an engine without a keeper answered factory.inbox_marks: %v", err)
	}
	if _, err := methods["factory.org_inbox_marks"].call(&fakeEngine{}, json.RawMessage(`{"connection":"c1"}`)); wireCode(t, err) != CodeUnknownMethod {
		t.Errorf("an engine without organizations answered factory.org_inbox_marks: %v", err)
	}
	if eventShapes[EventInboxMarksChanged] != reflect.TypeFor[InboxMarksChanged]() {
		t.Fatal("inbox_marks.changed has no shape")
	}
}
