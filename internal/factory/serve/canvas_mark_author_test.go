package serve

import (
	"strings"
	"testing"

	"github.com/Agent-Field/codeaf/internal/factory"
)

// scriptedCanvasOrg is an organization whose canvas program is the scripted
// stand-in, with one canvas santosh owns, mia may comment on and abir may edit.
func scriptedCanvasOrg(t *testing.T, answers map[string]string) (*wsOrg, *scriptedCanvas, string) {
	t.Helper()
	o := newWSOrg(t)
	canvas := newScriptedCanvas(t, o.st.CanvasRoot(), answers)
	o.h.config.Canvas = canvas.side
	o.h.canvasRoutes()
	const id = "cv_abcdefghijkl"
	if _, err := o.st.EditCanvases(func(all factory.OrgCanvases) (bool, error) {
		all[id] = factory.OrgCanvas{ID: id, Owner: factory.WorkstreamOwner{Kind: "person", ID: "santosh"}, CreatedBy: "santosh", CreatedAt: o.h.clock(),
			Shares: []factory.Share{{Kind: "person", ID: "mia", Role: "comment"}, {Kind: "person", ID: "abir", Role: "edit"}}}
		return true, nil
	}); err != nil {
		t.Fatal(err)
	}
	return o, canvas, id
}

// THE SERVER SAYS WHO WROTE A MARK. canvas-core reads a mark's writer from the
// shape's "by", so a "by" the client sent signed a pin, a reply or a
// resolution as anybody, and one that was not text made the canvas's marks
// unreadable for everyone. On both routes that write a mark, the request to
// canvas-core names the authenticated caller as "author", any "by" in the
// shape is written over with the same value, and a "by" that is not text is
// refused before canvas-core is asked.
func TestTheServerSaysWhoWroteACanvasMark(t *testing.T) {
	o, canvas, id := scriptedCanvasOrg(t, map[string]string{"viewer_mark": `{"id":"m_saved","frame":"f_1","text":"x","shape":{}}`})
	path := "/v1/canvases/" + id
	lastAsked := func(cmd string) map[string]any {
		t.Helper()
		asked := canvas.asked(cmd)
		if len(asked) == 0 {
			t.Fatalf("canvas-core was not asked %s", cmd)
		}
		return asked[len(asked)-1]
	}
	shapeOf := func(holder any) map[string]any {
		t.Helper()
		shape, _ := holder.(map[string]any)["shape"].(map[string]any)
		return shape
	}

	// POST /marks: a pin, a thread, a reply and a resolution, each signed as someone else.
	for name, shape := range map[string]map[string]any{
		"pin":      {"x": 1, "y": 2, "by": "person:ann"},
		"thread":   {"doc": "thread", "block": "b1", "by": "person:ann"},
		"reply":    {"doc": "reply", "thread": "m_a", "by": "agent:afi"},
		"resolved": {"doc": "resolved", "thread": "m_a", "by": ""},
	} {
		o.do(t, "mia", "POST", path+"/marks", -1, map[string]any{"frame": "f_1", "shape": shape, "text": "Ship it"}, 201, nil)
		req := lastAsked("viewer_mark")
		if req["author"] != "person:mia" || req["actor"] != "person:mia" {
			t.Fatalf("%s: canvas-core was told author %v, actor %v, want the caller", name, req["author"], req["actor"])
		}
		if got := shapeOf(req["mark"]); got["by"] != "person:mia" {
			t.Fatalf("%s: the shape sent on says by %v, want the caller written over what was sent", name, got["by"])
		}
	}
	// A shape that sent no "by" is given none, and the author still rides the request.
	o.do(t, "mia", "POST", path+"/marks", -1, map[string]any{"frame": "f_1", "shape": map[string]any{"x": 1, "y": 2}, "text": "Plain"}, 201, nil)
	req := lastAsked("viewer_mark")
	if _, has := shapeOf(req["mark"])["by"]; has || req["author"] != "person:mia" {
		t.Fatalf("a pin with no by was sent on as %v with author %v", req["mark"], req["author"])
	}
	// A "by" that is not text is refused, and canvas-core is not asked.
	before := len(canvas.asked("viewer_mark"))
	for _, by := range []any{7, true, map[string]any{"x": 1}, []any{"person:ann"}, nil} {
		w := o.raw(t, "mia", "POST", path+"/marks", map[string]any{"frame": "f_1", "shape": map[string]any{"x": 1, "y": 2, "by": by}, "text": "Poison"})
		if w.Code != 422 || errorOf(t, w.Body.Bytes()) != errCanvasMarkAuthor.Error() {
			t.Fatalf("a mark whose by is %v answered %d %s, want 422", by, w.Code, w.Body)
		}
	}
	if after := len(canvas.asked("viewer_mark")); after != before {
		t.Fatalf("canvas-core was asked to keep %d marks whose by is not text", after-before)
	}

	// POST /ops: a mark written as an op is owned the same way.
	o.do(t, "abir", "POST", path+"/ops", -1, ops(
		`{"t":"mark","id":"m_op","frame":"f_1","shape":{"doc":"reply","thread":"m_a","by":"person:santosh"},"text":"As an op"}`,
		`{"t":"mark","id":"m_pin","frame":"f_1","shape":{"x":3,"y":4},"text":"A pin"}`,
	), 200, nil)
	apply := lastAsked("viewer_apply")
	sent, _ := apply["ops"].([]any)
	if apply["author"] != "person:abir" || len(sent) != 2 || shapeOf(sent[0])["by"] != "person:abir" {
		t.Fatalf("the op batch was sent on as author %v, ops %v", apply["author"], apply["ops"])
	}
	if _, has := shapeOf(sent[1])["by"]; has {
		t.Fatalf("a pin op with no by was given one: %v", sent[1])
	}
	before = len(canvas.asked("viewer_apply"))
	w := o.raw(t, "abir", "POST", path+"/ops", ops(`{"t":"mark","id":"m_bad","frame":"f_1","shape":{"x":1,"y":2,"by":7},"text":"Poison"}`))
	if w.Code != 422 || !strings.Contains(errorOf(t, w.Body.Bytes()), errCanvasMarkAuthor.Error()) || len(canvas.asked("viewer_apply")) != before {
		t.Fatalf("a mark op whose by is a number answered %d %s", w.Code, w.Body)
	}
	// A batch with no mark names no author: nothing in it has one.
	o.do(t, "abir", "POST", path+"/ops", -1, ops(`{"t":"put","id":"f_2","type":"frame","props":{"kind":"board","name":"Two"}}`), 200, nil)
	if _, has := lastAsked("viewer_apply")["author"]; has {
		t.Fatal("a batch with no mark was sent on with an author")
	}
}

// WHO ONLY COMMENTS IS SAID TO CANVAS-CORE. Its rule is that someone who may
// comment and not change the canvas resolves the threads they started and
// nobody else's, and it applies it only when the request says "commenter".
// The server never said it, so anyone with the comment permission could close
// anyone's thread. It is sent for a caller below edit and left out otherwise.
func TestACommentersMarkSaysSoToCanvasCore(t *testing.T) {
	o, canvas, id := scriptedCanvasOrg(t, map[string]string{"viewer_mark": `{"id":"m_saved","frame":"f_1","text":"","shape":{}}`})
	resolve := map[string]any{"frame": "f_1", "shape": map[string]any{"doc": "resolved", "thread": "m_a"}, "text": ""}
	for who, commenter := range map[string]bool{"mia": true, "abir": false, "santosh": false} {
		o.do(t, who, "POST", "/v1/canvases/"+id+"/marks", -1, resolve, 201, nil)
		asked := canvas.asked("viewer_mark")
		req := asked[len(asked)-1]
		if flag, _ := req["commenter"].(bool); flag != commenter {
			t.Fatalf("%s's mark was sent with commenter %v, want %v", who, req["commenter"], commenter)
		}
		if _, has := req["commenter"]; has && !commenter {
			t.Fatalf("%s can change the canvas and the request still carries commenter", who)
		}
	}

	// canvas-core's refusal under that rule reaches the person as a 403 in its own words.
	refusing := `{"error":{"code":"role","message":"Only whoever started this thread, or someone who can change the canvas, can resolve it."}}`
	o, _, id = scriptedCanvasOrg(t, map[string]string{"viewer_mark": refusing})
	w := o.raw(t, "mia", "POST", "/v1/canvases/"+id+"/marks", resolve)
	if w.Code != 403 || !strings.Contains(errorOf(t, w.Body.Bytes()), "Only whoever started this thread") {
		t.Fatalf("canvas-core's refusal of a commenter's resolve reached the person as %d %s", w.Code, w.Body)
	}
}
