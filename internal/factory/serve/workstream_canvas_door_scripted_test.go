package serve

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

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

// THE DOOR'S CUT, WITHOUT CANVAS-CORE. The command line answers everything on
// the canvas; the door keeps what canvas-core's viewer-scoped requests name
// for the person being answered, and runs the command for them.
func TestTheCanvasDoorCutsAReadToThePersonsViewWithAScriptedCanvas(t *testing.T) {
	d := newScriptedDoor(t)
	if theirs := d.reads(t, "abir", "marks", d.id); strings.Contains(theirs, "Too dark for the launch?") || !strings.Contains(theirs, "Ready for review") {
		t.Fatalf("another person's Afi ran marks and read %s", theirs)
	}
	if own := d.reads(t, "santosh", "marks", d.id); !strings.Contains(own, "Too dark for the launch?") || !strings.Contains(own, "Ready for review") {
		t.Fatalf("the try's author ran marks and read %s", own)
	}
	if shown := d.reads(t, "abir", "show", d.id); strings.Contains(shown, doorTry) || strings.Contains(shown, "draft recipe") || !strings.Contains(shown, doorFrame) {
		t.Fatalf("another person's Afi was shown the unshared try: %s", shown)
	}
	if own := d.reads(t, "santosh", "show", d.id); !strings.Contains(own, doorTry) || !strings.Contains(own, "draft recipe") {
		t.Fatalf("the try's author is not shown their own try: %s", own)
	}
	if listed := d.reads(t, "abir", "asset", "list", d.id); strings.Contains(listed, doorSha) {
		t.Fatalf("another person's Afi was listed the try's picture: %s", listed)
	}
	if listed := d.reads(t, "santosh", "asset", "list", d.id); !strings.Contains(listed, doorSha) {
		t.Fatalf("the try's author is not listed their own picture: %s", listed)
	}
	// Every command was run for the person it answered, named in the
	// environment and never in the command's own words.
	ran := d.canvas.asked("cli")
	if len(ran) != 6 {
		t.Fatalf("the canvas program ran %d commands, want 6: %v", len(ran), ran)
	}
	for i, who := range []string{"abir", "santosh", "abir", "santosh", "abir", "santosh"} {
		if ran[i]["viewer"] != "person:"+who || strings.Contains(ran[i]["argv"].(string), who) {
			t.Fatalf("command %d ran as %v with %v, want it run for person:%s by the environment alone", i, ran[i]["viewer"], ran[i]["argv"], who)
		}
	}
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

// ONE HAND-OVER AT A TIME ON A CANVAS. Two agents asking for a canvas's unread
// comments at once could both be handed the same one: the server's taker
// (some comment is hidden from its person) read the comment as unread, the
// other door then had canvas-core hand it over and found no record of it, and
// the first recorded it and answered it too. `marks --unread` through the
// door now takes the canvas's hand-over turn from before it reads until it has
// recorded what it handed over, so a second door starts only when the first
// is done and finds its record. A plain read takes no turn.
func TestTheDoorTakesACanvasesUnreadCommentsOneCallAtATime(t *testing.T) {
	d := newScriptedDoor(t)
	take := func(who string) chan string {
		out := make(chan string, 1)
		go func() {
			data, _ := json.Marshal(api.CanvasCommand{Args: []string{"marks", d.id, "--unread"}})
			out <- d.raw(t, who, "POST", "/v1/workstreams/"+d.ws+"/canvas/command", json.RawMessage(data)).Body.String()
		}()
		return out
	}
	// Another hand-over on this canvas is under way: the test holds its turn.
	done := d.h.canvasUnreadTurn(d.id)
	waiting := take("santosh")
	time.Sleep(300 * time.Millisecond)
	if n := len(d.canvas.asked("")); n != 0 {
		done()
		t.Fatalf("a door asked canvas-core %d times for the unread comments while another hand-over on the canvas was not finished", n)
	}
	// A plain read of the marks, and a hand-over on another canvas, do not wait.
	if all := d.reads(t, "santosh", "marks", d.id); !strings.Contains(all, "Ready for review") {
		done()
		t.Fatalf("a plain read of the marks waited for, or lost, the hand-over: %s", all)
	}
	other := d.h.canvasUnreadTurn("cv_mnopqrstuvwx")
	other()
	// The other hand-over gave the frame's comment to somebody and recorded it.
	if _, err := d.st.TakeCanvasMarks(d.id, []string{doorFrameMark}); err != nil {
		done()
		t.Fatal(err)
	}
	done()
	own := <-waiting
	if strings.Contains(own, "Ready for review") || !strings.Contains(own, "Too dark for the launch?") {
		t.Fatalf("the door that waited was handed %s, want the comment on the try alone: the other was handed over while it waited", own)
	}
}

// AFI'S REPLY ASKS WHAT THE PERSON'S OWN REPLY ASKS, WITHOUT CANVAS-CORE. The
// door itself decides who may answer a comment: view alone may not, a thread
// the person is not shown answers as one that is not there (and the command
// is never run), and a reply that was kept tells the canvas's other readers
// once, as Afi and whose, and not the person whose Afi wrote it.
func TestAfisReplyThroughTheDoorFollowsThePersonsRightsWithAScriptedCanvas(t *testing.T) {
	const kept = `{"id":"m_reply0000001","frame":"` + doorFrame + `","text":"On it.","by":"afi","shape":{"doc":"reply","thread":"` + doorFrameMark + `","by":"afi"}}`
	d := newScriptedDoor(t,
		// The marks a notice may be told of, read as nobody in particular.
		scriptedCase{[]string{`"cmd":"viewer_marks"`, `"viewer":"notice:`}, `{"marks":[{"id":"` + doorFrameMark + `"}]}`},
		scriptedCase{[]string{`"cmd":"cli"`, `"argv":"doc-reply `}, kept},
	)
	replies := func() int {
		n := 0
		for _, ran := range d.canvas.asked("cli") {
			if strings.HasPrefix(ran["argv"].(string), "doc-reply ") {
				n++
			}
		}
		return n
	}
	told := func(who string) []string {
		t.Helper()
		feed, err := d.st.ActivityFeed(who, 0, "")
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, n := range feed.Notices {
			out = append(out, n.Title+"|"+n.Preview+"|"+n.Target.Sub)
		}
		return out
	}
	// mia holds comment in the project; taken down to view, her Afi may read and not answer.
	shares := []factory.Share{{Kind: "person", ID: "abir", Role: "edit"}, {Kind: "person", ID: "mia", Role: "view"}}
	d.do(t, "santosh", "PUT", "/v1/workstreams/"+d.ws+"/shares", -1, api.WorkstreamSharesPut{Shares: &shares}, 200, nil)
	if code, words := d.run(t, "mia", "doc-reply", d.id, doorFrameMark, "--text", "On it."); code != 422 || words != errAgentNoComment.Error() {
		t.Fatalf("a viewer's Afi answered a comment: %d %q", code, words)
	}
	// The comment on santosh's unshared try is not abir's to read, so not his Afi's to answer.
	if code, words := d.run(t, "abir", "doc-reply", d.id, doorTryMark, "--text", "A little."); code != 422 || words != errCanvasNoThread.Error() {
		t.Fatalf("another editor's Afi answered a comment on a private try: %d %q", code, words)
	}
	if code, _ := d.run(t, "abir", "doc-reply", d.id, "--text", "Hello"); code != 422 {
		t.Fatalf("a reply that names no thread = %d", code)
	}
	if n := replies(); n != 0 {
		t.Fatalf("the canvas program was asked to write %d replies the door should have refused", n)
	}
	// A thread abir reads is answered, run for him and written by the agent.
	code, out := d.run(t, "abir", "doc-reply", d.id, doorFrameMark, "--text", "On it.")
	if code != 200 || !strings.Contains(out, "m_reply0000001") {
		t.Fatalf("doc-reply = %d %q", code, out)
	}
	ran := d.canvas.asked("cli")
	if last := ran[len(ran)-1]; last["viewer"] != "person:abir" || replies() != 1 {
		t.Fatalf("the reply ran as %v, %d times", last["viewer"], replies())
	}
	for _, who := range []string{"santosh", "mia"} {
		if got := told(who); len(got) != 1 || got[0] != "New Canvas reply|On it.|"+doorFrameMark {
			t.Fatalf("%s was told %v, want the one reply in its thread", who, got)
		}
	}
	feed, err := d.st.ActivityFeed("santosh", 0, "")
	if err != nil || !strings.HasPrefix(feed.Notices[0].Source, "Afi · ") {
		t.Fatalf("the reply is told as from %q (%v), want Afi and whose", feed.Notices[0].Source, err)
	}
	if got := told("abir"); len(got) != 0 {
		t.Fatalf("abir was told of his own Afi's reply: %v", got)
	}
}

// A RESOLVED THREAD TAKES NO MORE REPLIES, ON EVERY DOOR, WITHOUT CANVAS-CORE.
// The refusal is canvas-core's (code "stale"). The server carries it to the
// person in canvas-core's words as HTTP 409 on a mark and on an op, and to
// Afi through the command door as 422 with the same words, and tells nobody
// of a reply that was not kept.
func TestAResolvedThreadsRefusalIsCarriedOnEveryDoorWithAScriptedCanvas(t *testing.T) {
	const resolved = `{"error":{"code":"stale","message":"This comment thread is resolved."}}`
	d := newScriptedDoor(t,
		scriptedCase{[]string{`"cmd":"viewer_mark"`}, resolved},
		scriptedCase{[]string{`"cmd":"viewer_apply"`}, resolved},
		scriptedCase{[]string{`"cmd":"cli"`, `"argv":"doc-reply `}, resolved},
	)
	path := "/v1/canvases/" + d.id
	told := func() int {
		t.Helper()
		n := 0
		for _, who := range []string{"santosh", "abir", "mia"} {
			feed, err := d.st.ActivityFeed(who, 0, "")
			if err != nil {
				t.Fatal(err)
			}
			n += len(feed.Notices)
		}
		return n
	}
	reply := map[string]any{"doc": "reply", "thread": doorFrameMark}
	w := d.raw(t, "mia", "POST", path+"/marks", map[string]any{"frame": doorFrame, "shape": reply, "text": "One more thing."})
	if w.Code != 409 || errorOf(t, w.Body.Bytes()) != "This comment thread is resolved." || !strings.Contains(w.Body.String(), `"reason":"stale"`) {
		t.Fatalf("a reply to a resolved thread = %d %s, want 409 stale in canvas-core's words", w.Code, w.Body)
	}
	op := `{"t":"mark","id":"m_reply0000001","frame":"` + doorFrame + `","shape":{"doc":"reply","thread":"` + doorFrameMark + `"},"text":"One more thing."}`
	w = d.raw(t, "abir", "POST", path+"/ops", ops(op))
	if w.Code != 409 || errorOf(t, w.Body.Bytes()) != "This comment thread is resolved." {
		t.Fatalf("a reply written as an op to a resolved thread = %d %s, want 409 in canvas-core's words", w.Code, w.Body)
	}
	if code, words := d.run(t, "mia", "doc-reply", d.id, doorFrameMark, "--text", "One more thing."); code != 422 || words != "This comment thread is resolved." {
		t.Fatalf("Afi's reply to a resolved thread = %d %q, want 422 in canvas-core's words", code, words)
	}
	if n := told(); n != 0 {
		t.Fatalf("%d notices were written for replies that were refused", n)
	}
}
