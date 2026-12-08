package serve

import (
	"encoding/json"
	"slices"
	"strings"
)

// ── ONE COMMENT VOCABULARY ON A CANVAS ─────────────────────────────────────
//
// A comment on a canvas is a canvas-core mark with words, and its shape says
// what part of a thread it is, in the words the desk's canvas and the
// `canvas doc-reply` command write:
//
//	a thread's first comment  {"doc":"thread", …} on a block, a row or a
//	                          section, or a pin, whose shape is its spot
//	                          ({"x","y"}) and names no doc
//	a reply                   {"doc":"reply","thread":"<first comment's id>"}
//	a thread resolved         {"doc":"resolved","thread":"<first comment's id>"};
//	                          its words are the outcome, or none
//	a request to write        {"doc":"pending"}: an ask to an agent, never a
//	                          comment
//
// Everything here that reads a comment (the activity notices, a hosted
// session's reading of a frame) reads it through canvasCommentOf, so there is
// one reading of a shape. The server adds no rule of its own to a thread:
// whoever may add a mark may reply, and canvas-core decides who may resolve
// (whoever can change the canvas resolves any thread; someone who may only
// comment resolves the threads they started), which it can only do because
// the server tells it when the caller may only comment (canvasMarkRequest in
// canvases.go). A resolved thread takes no more replies: that refusal is
// canvas-core's too, and every door a reply comes by (the marks route, a mark
// op, the agent's doc-reply) answers it in canvas-core's words and tells
// nobody of a reply that was not kept. Who wrote each mark is kept by
// canvas-core and said to it by this server from the caller it authenticated,
// never read from the request (ownCanvasMarkAuthor in canvases.go).

// The part of a thread a mark is.
const (
	canvasCommentFirst = iota
	canvasCommentReply
	canvasCommentResolved
	canvasCommentPending
)

// canvasMark is a canvas-core mark as far as a comment's reader needs it.
type canvasMark struct {
	ID    string          `json:"id"`
	Frame string          `json:"frame"`
	Node  string          `json:"node"`
	By    string          `json:"by"`
	At    string          `json:"at"`
	Text  string          `json:"text"`
	Shape json.RawMessage `json:"shape"`
}

// canvasCommentOf reads a mark's shape: the part of a thread it is, the
// thread a reply or a resolution names, and the writer canvas-core stamped
// into the shape. A reply that names no thread is read as a comment of its
// own, and a shape that is not an object as a plain mark.
func canvasCommentOf(shape json.RawMessage) (part int, thread, by string) {
	var said struct {
		Doc    string `json:"doc"`
		Thread string `json:"thread"`
		By     string `json:"by"`
	}
	_ = json.Unmarshal(shape, &said)
	thread = strings.TrimSpace(said.Thread)
	switch said.Doc {
	case "pending":
		return canvasCommentPending, "", ""
	case "resolved":
		return canvasCommentResolved, thread, ""
	case "reply":
		if thread != "" {
			return canvasCommentReply, thread, said.By
		}
		return canvasCommentFirst, "", said.By
	case "thread":
		return canvasCommentFirst, "", said.By
	}
	// A pin's shape is the person's own: canvas-core stamps no writer into
	// it, so a "by" found there is not believed.
	return canvasCommentFirst, "", ""
}

// author is who wrote the mark: the writer canvas-core answers with it, else
// the one it stamped into a thread's or a reply's shape.
func (m canvasMark) author() string {
	if m.By != "" {
		return m.By
	}
	_, _, by := canvasCommentOf(m.Shape)
	return by
}

// canvasThread is one comment thread as a reader is told it: the first
// comment, its replies oldest first, and whether it was resolved.
type canvasThread struct {
	ID    string `json:"id"`
	Frame string `json:"frame,omitempty"`
	Node  string `json:"node,omitempty"`
	By    string `json:"by,omitempty"`
	At    string `json:"at,omitempty"`
	Text  string `json:"text"`
	// Resolved says the thread was closed; Resolution is the outcome's words
	// when the person who closed it wrote any.
	Resolved   bool                `json:"resolved,omitempty"`
	Resolution string              `json:"resolution,omitempty"`
	Replies    []canvasThreadReply `json:"replies,omitempty"`
}

// canvasThreadReply is one reply in a thread.
type canvasThreadReply struct {
	ID   string `json:"id"`
	By   string `json:"by,omitempty"`
	At   string `json:"at,omitempty"`
	Text string `json:"text"`
}

// canvasThreads folds marks, in canvas-core's order, into comment threads. A
// first comment needs words. A reply or a resolution whose first comment is
// not among the marks is left out: a reader who is not shown a comment is not
// shown what was said under it either.
func canvasThreads(marks []canvasMark) []canvasThread {
	var threads []canvasThread
	index := map[string]int{}
	for _, m := range marks {
		if part, _, _ := canvasCommentOf(m.Shape); part != canvasCommentFirst || m.ID == "" || strings.TrimSpace(m.Text) == "" {
			continue
		}
		index[m.ID] = len(threads)
		threads = append(threads, canvasThread{ID: m.ID, Frame: m.Frame, Node: m.Node, By: m.author(), At: m.At, Text: m.Text})
	}
	for _, m := range marks {
		part, thread, _ := canvasCommentOf(m.Shape)
		i, known := index[thread]
		if !known {
			continue
		}
		switch part {
		case canvasCommentReply:
			if strings.TrimSpace(m.Text) != "" {
				threads[i].Replies = append(threads[i].Replies, canvasThreadReply{ID: m.ID, By: m.author(), At: m.At, Text: m.Text})
			}
		case canvasCommentResolved:
			threads[i].Resolved = true
			// "Resolved" is the word the desk writes when the person wrote none.
			if words := strings.TrimSpace(m.Text); words != "" && words != "Resolved" {
				threads[i].Resolution = words
			}
		}
	}
	for i := range threads {
		slices.SortStableFunc(threads[i].Replies, func(a, b canvasThreadReply) int { return strings.Compare(a.At, b.At) })
	}
	return threads
}
