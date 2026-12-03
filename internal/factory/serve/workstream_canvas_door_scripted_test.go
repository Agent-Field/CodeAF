package serve

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
)

// The tests here hold the canvas door's own rules against the scripted
// stand-in for the `canvas` program (canvas_scripted_test.go), so they run
// where canvas-core is not installed. What canvas-core itself decides is
// tested against the real program in workstream_canvas_command_test.go and
// canvases_test.go, which need one (canvasOrg).

// scriptedDoor is an organization whose canvas program is the scripted
// stand-in, with one canvas in a project santosh owns and abir may edit. It
// answers what the canvas would for a picture try santosh has not shared: a
// comment on the try and one on the frame, the try's node and its picture.
type scriptedDoor struct {
	*wsOrg
	canvas *scriptedCanvas
	ws, id string
}

const (
	doorCanvas    = "cv_abcdefghijkl"
	doorFrame     = "f_picture000001"
	doorTry       = "v_picture000001"
	doorTryMark   = "m_try0000000001"
	doorFrameMark = "m_frame00000001"
	doorSha       = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
)

func newScriptedDoor(t *testing.T, first ...scriptedCase) *scriptedDoor {
	t.Helper()
	tryMark := `{"id":"` + doorTryMark + `","frame":"` + doorFrame + `","node":"` + doorTry + `","text":"Too dark for the launch?","by":"person:santosh","read":false,"shape":{}}`
	frameMark := `{"id":"` + doorFrameMark + `","frame":"` + doorFrame + `","text":"Ready for review","by":"person:santosh","read":false,"shape":{}}`
	frame, try := `{"id":"`+doorFrame+`"}`, `{"id":"`+doorTry+`","parent":"`+doorFrame+`"}`
	abir := `"viewer":"person:abir"`
	cases := append(first,
		// What canvas-core's viewer-scoped requests show each person.
		scriptedCase{[]string{`"cmd":"viewer_marks"`, abir}, `{"marks":[` + frameMark + `]}`},
		scriptedCase{[]string{`"cmd":"viewer_marks"`}, `{"marks":[` + tryMark + `,` + frameMark + `]}`},
		scriptedCase{[]string{`"cmd":"marks"`}, `{"marks":[` + tryMark + `,` + frameMark + `]}`},
		scriptedCase{[]string{`"cmd":"viewer_snapshot"`, abir}, `{"nodes":[` + frame + `]}`},
		scriptedCase{[]string{`"cmd":"viewer_snapshot"`}, `{"nodes":[` + frame + `,` + try + `]}`},
		scriptedCase{[]string{`"cmd":"snapshot"`}, `{"nodes":[` + frame + `,` + try + `]}`},
		scriptedCase{[]string{`"cmd":"assets"`, abir}, `[]`},
		scriptedCase{[]string{`"cmd":"assets"`}, `[{"sha":"` + doorSha + `"}]`},
		// What the command line answers, which knows no viewer.
		scriptedCase{[]string{`"cmd":"cli"`, `"argv":"marks `}, `[` + tryMark + `,` + frameMark + `]`},
		scriptedCase{[]string{`"cmd":"cli"`, `"argv":"show `}, `{"id":"` + doorCanvas + `","nodes":[{"id":"` + doorFrame + `","children":[{"id":"` + doorTry + `","props":{"prompt":"draft recipe"}}]}]}`},
		scriptedCase{[]string{`"cmd":"cli"`, `"argv":"asset list `}, `[{"sha":"` + doorSha + `","name":"draft.png"}]`},
	)
	o := newWSOrg(t)
	canvas := newScriptedCanvasCases(t, o.st.CanvasRoot(), cases)
	o.h.config.Canvas = canvas.side
	o.h.canvasRoutes()
	o.h.workstreamCanvasCommandRoutes()
	pantry := o.create(t, "santosh", api.WorkstreamNew{Name: "Pantry"}).ID
	shares := []factory.Share{{Kind: "person", ID: "abir", Role: "edit"}, {Kind: "person", ID: "mia", Role: "comment"}}
	o.do(t, "santosh", "PUT", "/v1/workstreams/"+pantry+"/shares", -1, api.WorkstreamSharesPut{Shares: &shares}, 200, nil)
	if _, err := o.st.EditCanvases(func(all factory.OrgCanvases) (bool, error) {
		all[doorCanvas] = factory.OrgCanvas{ID: doorCanvas, Owner: factory.WorkstreamOwner{Kind: "person", ID: "santosh"}, Workstream: pantry, CreatedBy: "santosh", CreatedAt: o.h.clock()}
		return true, nil
	}); err != nil {
		t.Fatal(err)
	}
	return &scriptedDoor{wsOrg: o, canvas: canvas, ws: pantry, id: doorCanvas}
}

// run sends one command through the door as who and answers its status and
// its output, or its refusal.
func (d *scriptedDoor) run(t *testing.T, who string, args ...string) (int, string) {
	t.Helper()
	data, _ := json.Marshal(api.CanvasCommand{Args: args})
	w := d.raw(t, who, "POST", "/v1/workstreams/"+d.ws+"/canvas/command", json.RawMessage(data))
	if w.Code != 200 {
		return w.Code, errorOf(t, w.Body.Bytes())
	}
	var out api.CanvasCommandAnswer
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	return w.Code, out.Output
}

func (d *scriptedDoor) reads(t *testing.T, who string, args ...string) string {
	t.Helper()
	code, out := d.run(t, who, args...)
	if code != 200 {
		t.Fatalf("%s ran %v: %d %s", who, args, code, out)
	}
	return out
}

// AN UNREAD COMMENT IS HANDED OVER ONCE, FROM WHAT THE PERSON IS SHOWN. Where
// a comment is hidden from the person, `marks --unread` cannot be given to
// canvas-core (it would mark the hidden one read), so nothing was ever marked
// read and the same comment was handed over on every call: an agent that
// answers what it is handed replied to it turn after turn. The server now
// remembers what it handed over. The hidden comment stays unread for its own
// reader, and a comment the server already handed to somebody is not handed
// over again by canvas-core's own hand-over.
func TestMarksUnreadThroughTheDoorHandsACommentOverOnce(t *testing.T) {
	d := newScriptedDoor(t)
	first := d.reads(t, "abir", "marks", d.id, "--unread")
	if strings.Contains(first, "Too dark for the launch?") || !strings.Contains(first, "Ready for review") {
		t.Fatalf("another person's Afi took the unread comments and read %s", first)
	}
	for i := range 2 {
		if again := d.reads(t, "abir", "marks", d.id, "--unread"); strings.Contains(again, "Ready for review") || again != "[]" {
			t.Fatalf("asked again (%d), the door handed the same comment over: %s", i+2, again)
		}
	}
	// It is still a comment on the canvas: only the hand-over is used up.
	if all := d.reads(t, "abir", "marks", d.id); !strings.Contains(all, "Ready for review") {
		t.Fatalf("a comment that was handed over left the canvas's marks: %s", all)
	}
	// canvas-core was never given the flag for someone a comment is hidden from.
	for _, ran := range d.canvas.asked("cli") {
		if strings.Contains(ran["argv"].(string), "--unread") {
			t.Fatalf("the flag reached the canvas program for %v: %v", ran["viewer"], ran["argv"])
		}
	}
	// The try's author is shown everything, so canvas-core hands over its
	// unread comments itself. The one on the try was never used up; the one
	// the server already handed to abir's Afi is not handed over twice.
	own := d.reads(t, "santosh", "marks", d.id, "--unread")
	if !strings.Contains(own, "Too dark for the launch?") {
		t.Fatalf("the comment on the try was used up by someone who was never shown it: %s", own)
	}
	if strings.Contains(own, "Ready for review") {
		t.Fatalf("a comment already handed over was handed over again: %s", own)
	}
	ran := d.canvas.asked("cli")
	if last := ran[len(ran)-1]; last["viewer"] != "person:santosh" || !strings.HasSuffix(last["argv"].(string), "--unread") {
		t.Fatalf("the author's hand-over ran as %v with %v, want canvas-core's own --unread", last["viewer"], last["argv"])
	}
	// canvas-core holds both as read now, so the server's own record is dropped.
	if left, err := d.st.ForgetCanvasMarks(d.id, []string{doorFrameMark, doorTryMark}); err != nil || len(left) != 0 {
		t.Fatalf("the server still records %v as handed over (%v)", left, err)
	}
}
