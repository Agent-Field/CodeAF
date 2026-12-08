package serve

import (
	"encoding/json"
	"reflect"
	"testing"
)

// THE SHAPES A COMMENT IS READ FROM are the desk's: a pin or a "thread" is a
// first comment, "reply" and "resolved" name their thread, "pending" is no
// comment. The older reply_to and resolve_mark words are not read: a mark that
// carries only them is a plain comment.
func TestCanvasCommentShapesAreTheDesksWords(t *testing.T) {
	for _, tc := range []struct {
		shape  string
		part   int
		thread string
		by     string
	}{
		{`{"x":8,"y":10}`, canvasCommentFirst, "", ""},
		{`{"x":8,"y":10,"by":"person:forged"}`, canvasCommentFirst, "", ""},
		{`{"doc":"thread","by":"person:mia"}`, canvasCommentFirst, "", "person:mia"},
		{`{"doc":"thread","section":"hero"}`, canvasCommentFirst, "", ""},
		{`{"doc":"reply","thread":"m_1","by":"agent:helper"}`, canvasCommentReply, "m_1", "agent:helper"},
		{`{"doc":"reply"}`, canvasCommentFirst, "", ""},
		{`{"doc":"resolved","thread":"m_1"}`, canvasCommentResolved, "m_1", ""},
		{`{"doc":"pending"}`, canvasCommentPending, "", ""},
		{`{"reply_to":"m_1"}`, canvasCommentFirst, "", ""},
		{`{"resolve_mark":"m_1"}`, canvasCommentFirst, "", ""},
		{`null`, canvasCommentFirst, "", ""},
		{``, canvasCommentFirst, "", ""},
		{`[1,2]`, canvasCommentFirst, "", ""},
	} {
		part, thread, by := canvasCommentOf(json.RawMessage(tc.shape))
		if part != tc.part || thread != tc.thread || by != tc.by {
			t.Errorf("%s read as part %d thread %q by %q, want %d %q %q", tc.shape, part, thread, by, tc.part, tc.thread, tc.by)
		}
	}
}

// A THREAD IS ITS FIRST COMMENT, ITS REPLIES OLDEST FIRST AND WHETHER IT WAS
// RESOLVED, each with who wrote it. What hangs under a comment the reader was
// not given is left out with it.
func TestCanvasThreadsKeepAuthorsRepliesAndResolution(t *testing.T) {
	mark := func(id, node, by, at, text, shape string) canvasMark {
		return canvasMark{ID: id, Frame: "f_1", Node: node, By: by, At: at, Text: text, Shape: json.RawMessage(shape)}
	}
	got := canvasThreads([]canvasMark{
		mark("m_pin", "", "person:mia", "2026-11-19T09:00:00Z", "Too dark?", `{"x":1,"y":2}`),
		mark("m_late", "", "person:kai", "2026-11-19T09:20:00Z", "Agreed.", `{"doc":"reply","thread":"m_pin","by":"person:kai"}`),
		mark("m_early", "", "", "2026-11-19T09:10:00Z", "Lightened it.", `{"doc":"reply","thread":"m_pin","by":"agent:helper"}`),
		mark("m_done", "", "person:mia", "2026-11-19T09:30:00Z", "Resolved", `{"doc":"resolved","thread":"m_pin"}`),
		mark("m_row", "n_row", "", "2026-11-19T10:00:00Z", "Is this figure final?", `{"doc":"thread","by":"person:sam"}`),
		mark("m_outcome", "n_row", "person:mia", "2026-11-19T10:05:00Z", "Approved as is", `{"doc":"resolved","thread":"m_row"}`),
		mark("m_ask", "n_text", "person:mia", "2026-11-19T10:10:00Z", "Write the summary", `{"doc":"pending"}`),
		mark("m_orphan", "", "person:kai", "2026-11-19T10:20:00Z", "Under a comment not shown", `{"doc":"reply","thread":"m_hidden"}`),
		mark("m_gone", "", "person:kai", "2026-11-19T10:30:00Z", "Resolved", `{"doc":"resolved","thread":"m_hidden"}`),
		mark("m_blank", "", "person:kai", "2026-11-19T10:40:00Z", "  ", `{"x":3,"y":4}`),
	})
	want := []canvasThread{
		{ID: "m_pin", Frame: "f_1", By: "person:mia", At: "2026-11-19T09:00:00Z", Text: "Too dark?", Resolved: true, Replies: []canvasThreadReply{
			{ID: "m_early", By: "agent:helper", At: "2026-11-19T09:10:00Z", Text: "Lightened it."},
			{ID: "m_late", By: "person:kai", At: "2026-11-19T09:20:00Z", Text: "Agreed."},
		}},
		{ID: "m_row", Frame: "f_1", Node: "n_row", By: "person:sam", At: "2026-11-19T10:00:00Z", Text: "Is this figure final?", Resolved: true, Resolution: "Approved as is"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("threads:\n got %+v\nwant %+v", got, want)
	}
}
