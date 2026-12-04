package serve

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"image"
	"image/png"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
	"github.com/Agent-Field/codeaf/internal/factory/canvasrpc"
)

// A PERSON'S AFI DRAWS IN THE ORGANIZATION (owner's video, 2026-11-26: Afi in
// an organization window made a canvas on the laptop, which nobody else could
// open). One `canvas` command per request, in a workstream, as the person:
// "make a canvas in my space" lands in their space's Files on the server, it
// can be drawn on again and again, and the people it is shared with read it
// while nobody else reaches it.
func TestPersonsAfiDrawsACanvasInTheOrganization(t *testing.T) {
	o := canvasOrg(t)
	o.h.workstreamCanvasCommandRoutes()
	run := func(who, ws string, status int, args ...string) string {
		t.Helper()
		var out api.CanvasCommandAnswer
		o.do(t, who, "POST", "/v1/workstreams/"+ws+"/canvas/command", -1, api.CanvasCommand{Args: args}, status, &out)
		return out.Output
	}

	var space api.MySpace
	o.do(t, "santosh", "GET", "/v1/myspace", -1, nil, 200, &space)
	var made struct{ ID string }
	if err := json.Unmarshal([]byte(run("santosh", space.Workstream.ID, 200, "canvas", "new", "--title", "Jim's birthday invite")), &made); err != nil || made.ID == "" {
		t.Fatalf("new answered nothing usable: %v", err)
	}
	c, ok, err := o.st.Canvas(made.ID)
	if err != nil || !ok || c.Workstream != space.Workstream.ID {
		t.Fatalf("the canvas = %+v %v %v, want it in santosh's space", c, ok, err)
	}
	// Drawn on twice: each request is a fresh door, and the agent is seated once.
	run("santosh", space.Workstream.ID, 200, "frame", "add", made.ID, "--kind", "design", "--name", "Invite", "--json", `{"w":1080,"h":1350}`)
	run("santosh", space.Workstream.ID, 200, "frame", "add", made.ID, "--kind", "design", "--name", "Back", "--json", `{"w":1080,"h":1350}`)
	if shown := run("santosh", space.Workstream.ID, 200, "show", made.ID); !strings.Contains(shown, "Invite") || !strings.Contains(shown, "Back") {
		t.Fatalf("show = %.300s", shown)
	}
	if list := run("santosh", space.Workstream.ID, 200, "list"); !strings.Contains(list, made.ID) {
		t.Fatalf("list = %.300s", list)
	}
	files, err := o.h.config.Store.WorkstreamFiles(space.Workstream.ID)
	if err != nil {
		t.Fatal(err)
	}
	named := false
	for _, f := range files {
		named = named || (f.CanvasID == made.ID && f.Kind == factory.FileCanvas)
	}
	if !named {
		t.Fatal("the canvas is not in the space's Files")
	}

	// Someone else's space is not reachable, and a workstream shared to view reads but does not draw.
	run("abir", space.Workstream.ID, 404)
	pantry := o.create(t, "santosh", api.WorkstreamNew{Name: "Pantry"})
	shares := []factory.Share{{Kind: "person", ID: "abir", Role: "view"}}
	o.do(t, "santosh", "PUT", "/v1/workstreams/"+pantry.ID+"/shares", -1, api.WorkstreamSharesPut{Shares: &shares}, 200, nil)
	var cards struct{ ID string }
	_ = json.Unmarshal([]byte(run("santosh", pantry.ID, 200, "new", "--title", "Launch cards")), &cards)
	run("abir", pantry.ID, 200, "show", cards.ID)
	run("abir", pantry.ID, 422, "frame", "add", cards.ID, "--kind", "design", "--name", "Mine")
	run("abir", pantry.ID, 422, "new", "--title", "Abir's")
	// A canvas of another workstream is not this one's.
	run("santosh", pantry.ID, 422, "show", made.ID)
	// A flag that reaches the server's disk is refused.
	run("santosh", pantry.ID, 422, "show", cards.ID, "--root", "/")
}

// A PERSON'S AFI ANSWERS A COMMENT IN ITS OWN THREAD on an organization
// canvas, as it does on a canvas kept on a laptop (`canvas doc-reply`). It
// asks what the person's own reply asks: the comment permission, not edit,
// and a thread the person can read. The other readers are told of the reply.
func TestPersonsAfiAnswersACommentOnAnOrganizationCanvas(t *testing.T) {
	o := canvasOrg(t)
	o.h.workstreamCanvasCommandRoutes()
	call := func(who, ws string, args ...string) (int, string) {
		t.Helper()
		data, _ := json.Marshal(api.CanvasCommand{Args: args})
		w := o.raw(t, who, "POST", "/v1/workstreams/"+ws+"/canvas/command", json.RawMessage(data))
		if w.Code != 200 {
			return w.Code, errorOf(t, w.Body.Bytes())
		}
		var out api.CanvasCommandAnswer
		if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
			t.Fatal(err)
		}
		return w.Code, out.Output
	}
	share := func(ws string, shares ...factory.Share) {
		t.Helper()
		o.do(t, "santosh", "PUT", "/v1/workstreams/"+ws+"/shares", -1, api.WorkstreamSharesPut{Shares: &shares}, 200, nil)
	}
	pantry := o.create(t, "santosh", api.WorkstreamNew{Name: "Pantry"}).ID
	share(pantry, factory.Share{Kind: "person", ID: "mia", Role: "comment"}, factory.Share{Kind: "person", ID: "abir", Role: "view"})
	var cards struct{ ID string }
	_, made := call("santosh", pantry, "new", "--title", "Launch cards")
	if err := json.Unmarshal([]byte(made), &cards); err != nil || cards.ID == "" {
		t.Fatalf("new answered %q", made)
	}
	path := "/v1/canvases/" + cards.ID
	const frame = "f_launch00000a"
	o.do(t, "santosh", "POST", path+"/ops", -1, ops(`{"t":"put","id":"`+frame+`","type":"frame","props":{"kind":"board","name":"One"}}`), 200, nil)
	var root struct{ ID string }
	o.do(t, "santosh", "POST", path+"/marks", -1, map[string]any{"frame": frame, "shape": map[string]any{"x": 8, "y": 10}, "text": "Bigger please"}, 201, &root)
	updatedBy := func() string {
		t.Helper()
		c, ok, err := o.st.Canvas(cards.ID)
		if err != nil || !ok {
			t.Fatalf("the canvas: %v %v", ok, err)
		}
		return c.UpdatedBy
	}
	before := updatedBy()

	// View alone reads the thread and may not answer in it.
	if code, words := call("abir", pantry, "doc-reply", cards.ID, root.ID, "--text", "On it."); code != 422 || words != errAgentNoComment.Error() {
		t.Fatalf("a viewer's Afi answered a comment: %d %q", code, words)
	}
	// Comment answers, and still does not draw.
	code, out := call("mia", pantry, "doc-reply", cards.ID, root.ID, "--text", "Teal it is.")
	var reply struct {
		ID    string
		Shape struct{ Doc, Thread, By string }
	}
	if err := json.Unmarshal([]byte(out), &reply); code != 200 || err != nil || reply.ID == "" || reply.Shape.Doc != "reply" || reply.Shape.Thread != root.ID {
		t.Fatalf("doc-reply = %d %q", code, out)
	}
	if reply.Shape.By == "" || strings.HasPrefix(reply.Shape.By, "person:") {
		t.Fatalf("the reply is written as %q, want the agent", reply.Shape.By)
	}
	if code, _ := call("mia", pantry, "frame", "add", cards.ID, "--kind", "design", "--name", "Mine"); code != 422 {
		t.Fatalf("the comment permission drew a frame: %d", code)
	}
	if after := updatedBy(); after != before {
		t.Fatalf("a reply marked the canvas as changed by %q (was %q)", after, before)
	}
	// The thread's other reader is told once, by the agent and whose it was; the person is not told of their own agent.
	feed, err := o.st.ActivityFeed("santosh", 0, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(feed.Notices) != 1 || feed.Notices[0].Title != "New Canvas reply" || feed.Notices[0].Preview != "Teal it is." ||
		!strings.HasPrefix(feed.Notices[0].Source, "Afi · ") || feed.Notices[0].Target.Sub != root.ID {
		t.Fatalf("the thread's author was told %+v", feed.Notices)
	}
	if feed, err := o.st.ActivityFeed("mia", 0, ""); err != nil || len(feed.Notices) != 1 || feed.Notices[0].Title != "New Canvas comment" {
		t.Fatalf("mia was told %+v, %v, want only the first comment", feed.Notices, err)
	}
	// A thread that is not there, a missing thread and a flag that reaches the disk are refused.
	if code, words := call("mia", pantry, "doc-reply", cards.ID, "m_nothere00000", "--text", "Hello"); code != 422 || words != errCanvasNoThread.Error() {
		t.Fatalf("a reply to no thread = %d %q", code, words)
	}
	if code, _ := call("mia", pantry, "doc-reply", cards.ID, "--text", "Hello"); code != 422 {
		t.Fatalf("a reply that names no thread = %d", code)
	}
	if code, _ := call("mia", pantry, "doc-reply", cards.ID, root.ID, "--text", "Hello", "--root", "/"); code != 422 {
		t.Fatalf("a reply with --root = %d", code)
	}

	// A comment on a picture try its author has not shared is its author's
	// alone: another editor's Afi cannot answer in it, and is told what it is
	// told of a thread that does not exist.
	share(pantry, factory.Share{Kind: "person", ID: "abir", Role: "edit"})
	const picture, draft = "f_picture000001", "v_picture000001"
	var imageData bytes.Buffer
	if err := png.Encode(&imageData, image.NewRGBA(image.Rect(0, 0, 256, 256))); err != nil {
		t.Fatal(err)
	}
	sha := fmt.Sprintf("%x", sha256.Sum256(imageData.Bytes()))
	r := httptest.NewRequest("PUT", path+"/assets/"+sha+"?name=draft.png", bytes.NewReader(imageData.Bytes()))
	r.RemoteAddr = "192.0.2.1:1234"
	r.Header.Set("Authorization", "Bearer "+o.tokens["santosh"])
	r.Header.Set("Content-Type", "image/png")
	w := httptest.NewRecorder()
	o.h.ServeHTTP(w, r)
	if w.Code != 200 {
		t.Fatalf("upload: %d %s", w.Code, w.Body)
	}
	o.do(t, "santosh", "POST", path+"/ops", -1, ops(
		`{"t":"put","id":"`+picture+`","type":"frame","props":{"kind":"picture","name":"Hero","w":256,"h":256}}`,
		`{"t":"put","id":"`+draft+`","parent":"`+picture+`","type":"version","props":{"asset":"`+sha+`","recipe":{"how":"generate","prompt":"draft recipe","model":"image-model"},"state":"offered","ai":true}}`,
	), 200, nil)
	var private struct{ ID string }
	o.do(t, "santosh", "POST", path+"/marks", -1, map[string]any{"frame": picture, "node": draft, "text": "Too dark?"}, 201, &private)
	if code, words := call("abir", pantry, "doc-reply", cards.ID, private.ID, "--text", "A little."); code != 422 || words != errCanvasNoThread.Error() {
		t.Fatalf("another editor's Afi answered a comment on a private try: %d %q", code, words)
	}
	if code, out := call("santosh", pantry, "doc-reply", cards.ID, private.ID, "--text", "Lighten it."); code != 200 {
		t.Fatalf("the author's Afi could not answer on their own try: %d %q", code, out)
	}
	if feed, err := o.st.ActivityFeed("abir", 0, ""); err != nil || len(feed.Notices) != 2 {
		t.Fatalf("abir was told %+v, %v, want the first comment and its reply and nothing of the private try", feed.Notices, err)
	}

	// A RESOLVED THREAD TAKES NO MORE REPLIES, an agent's included. The refusal
	// is canvas-core's, and Afi is told it in canvas-core's words, so it can
	// say why it did not answer; nobody is told of a reply that was not kept.
	o.do(t, "santosh", "POST", path+"/marks", -1, map[string]any{"frame": frame, "shape": map[string]string{"doc": "resolved", "thread": root.ID}, "text": ""}, 201, nil)
	toldBefore, err := o.st.ActivityFeed("santosh", 0, "")
	if err != nil {
		t.Fatal(err)
	}
	if code, words := call("abir", pantry, "doc-reply", cards.ID, root.ID, "--text", "One more thing."); code != 422 || words != "This comment thread is resolved." {
		t.Fatalf("Afi's reply to a resolved thread = %d %q, want 422 in canvas-core's words", code, words)
	}
	if toldAfter, err := o.st.ActivityFeed("santosh", 0, ""); err != nil || len(toldAfter.Notices) != len(toldBefore.Notices) {
		t.Fatalf("a reply that was refused was told as news: %+v, %v", toldAfter.Notices, err)
	}
}

// THE CANVAS COMMAND ROUTE NEVER ANSWERS THE SYSTEM'S OWN WORDS. A file with
// no name made the write fail and the body carried the server's canvas folder;
// a canvas program that could not run carried its path. A nameless file is
// refused by name, and a failure of the server's own is one fixed sentence.
func TestTheCanvasCommandRouteNamesNoServerPath(t *testing.T) {
	o := newWSOrg(t)
	root := o.st.CanvasRoot()
	o.h.config.Canvas = canvasrpc.New(filepath.Join(t.TempDir(), "no-such-canvas-program"), root)
	o.h.workstreamCanvasCommandRoutes()
	pantry := o.create(t, "santosh", api.WorkstreamNew{Name: "Pantry"}).ID
	const id = "cv_abcdefghijkl"
	if _, err := o.st.EditCanvases(func(all factory.OrgCanvases) (bool, error) {
		all[id] = factory.OrgCanvas{ID: id, Owner: factory.WorkstreamOwner{Kind: "person", ID: "santosh"}, Workstream: pantry, CreatedBy: "santosh", CreatedAt: o.h.clock()}
		return true, nil
	}); err != nil {
		t.Fatal(err)
	}
	call := func(body api.CanvasCommand) (int, string) {
		t.Helper()
		data, _ := json.Marshal(body)
		w := o.raw(t, "santosh", "POST", "/v1/workstreams/"+pantry+"/canvas/command", json.RawMessage(data))
		for _, leak := range []string{root, canvasrpc.New("", root).Root, "no-such-canvas-program", "/work/", ".calls"} {
			if leak != "" && strings.Contains(w.Body.String(), leak) {
				t.Fatalf("the answer to %v names %q: %s", body.Args, leak, w.Body)
			}
		}
		return w.Code, errorOf(t, w.Body.Bytes())
	}
	for _, name := range []string{"", " ", ".", "..", "/"} {
		if code, words := call(api.CanvasCommand{Args: []string{"show", id}, Files: map[string]string{name: "x"}}); code != 422 || !strings.Contains(words, "needs a plain name") {
			t.Fatalf("a file named %q answered %d %q", name, code, words)
		}
	}
	// The canvas program cannot be run: the server's own failure, in the one sentence.
	if code, words := call(api.CanvasCommand{Args: []string{"show", id}}); code != 500 || words != errCanvasDoorFailed.Error() {
		t.Fatalf("a canvas program that cannot run answered %d %q", code, words)
	}
}

// THE CANVAS COMMAND DOOR READS AS THE PERSON IT ANSWERS. The command runs as
// the agent and canvas-core's command line knows no viewer, so `marks` and
// `show` answered everything: a comment on a picture try its author had not
// shared, and the try itself, reached another person's Afi. The door now keeps
// only what canvas-core's viewer-scoped requests show that person. The try's
// author still reads all of it, and `marks --unread` uses up no comment the
// person is not shown.
func TestTheCanvasDoorReadsAsThePersonItAnswers(t *testing.T) {
	o := canvasOrg(t)
	o.h.workstreamCanvasCommandRoutes()
	run := func(who, ws string, status int, args ...string) string {
		t.Helper()
		data, _ := json.Marshal(api.CanvasCommand{Args: args})
		w := o.raw(t, who, "POST", "/v1/workstreams/"+ws+"/canvas/command", json.RawMessage(data))
		if w.Code != status {
			t.Fatalf("%s ran %v: %d %s, want %d", who, args, w.Code, w.Body, status)
		}
		if status != 200 {
			return errorOf(t, w.Body.Bytes())
		}
		var out api.CanvasCommandAnswer
		if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
			t.Fatal(err)
		}
		return out.Output
	}
	pantry := o.create(t, "santosh", api.WorkstreamNew{Name: "Pantry"}).ID
	shares := []factory.Share{{Kind: "person", ID: "abir", Role: "edit"}}
	o.do(t, "santosh", "PUT", "/v1/workstreams/"+pantry+"/shares", -1, api.WorkstreamSharesPut{Shares: &shares}, 200, nil)
	var cards struct{ ID string }
	if err := json.Unmarshal([]byte(run("santosh", pantry, 200, "new", "--title", "Hero pictures")), &cards); err != nil || cards.ID == "" {
		t.Fatal("no canvas was made")
	}
	path := "/v1/canvases/" + cards.ID
	const frame, draft = "f_picture000001", "v_picture000001"
	var imageData bytes.Buffer
	if err := png.Encode(&imageData, image.NewRGBA(image.Rect(0, 0, 256, 256))); err != nil {
		t.Fatal(err)
	}
	sha := fmt.Sprintf("%x", sha256.Sum256(imageData.Bytes()))
	r := httptest.NewRequest("PUT", path+"/assets/"+sha+"?name=draft.png", bytes.NewReader(imageData.Bytes()))
	r.RemoteAddr = "192.0.2.1:1234"
	r.Header.Set("Authorization", "Bearer "+o.tokens["santosh"])
	r.Header.Set("Content-Type", "image/png")
	w := httptest.NewRecorder()
	o.h.ServeHTTP(w, r)
	if w.Code != 200 {
		t.Fatalf("upload: %d %s", w.Code, w.Body)
	}
	// santosh's picture try, which he has neither shared nor used, a comment on it, and one on the frame.
	o.do(t, "santosh", "POST", path+"/ops", -1, ops(
		`{"t":"put","id":"`+frame+`","type":"frame","props":{"kind":"picture","name":"Hero","w":256,"h":256}}`,
		`{"t":"put","id":"`+draft+`","parent":"`+frame+`","type":"version","props":{"asset":"`+sha+`","recipe":{"how":"generate","prompt":"draft recipe","model":"image-model"},"state":"offered","ai":true}}`,
	), 200, nil)
	o.do(t, "santosh", "POST", path+"/marks", -1, map[string]any{"frame": frame, "node": draft, "text": "Too dark for the launch?"}, 201, nil)
	o.do(t, "santosh", "POST", path+"/marks", -1, map[string]any{"frame": frame, "text": "Ready for review"}, 201, nil)

	for _, args := range [][]string{{"marks", cards.ID}} {
		theirs := run("abir", pantry, 200, args...)
		if strings.Contains(theirs, "Too dark for the launch?") || !strings.Contains(theirs, "Ready for review") {
			t.Fatalf("another person's Afi ran %v and read %s", args, theirs)
		}
		if own := run("santosh", pantry, 200, args...); !strings.Contains(own, "Too dark for the launch?") || !strings.Contains(own, "Ready for review") {
			t.Fatalf("the try's author ran %v and read %s", args, own)
		}
	}
	shown := run("abir", pantry, 200, "show", cards.ID)
	if strings.Contains(shown, draft) || strings.Contains(shown, "draft recipe") || !strings.Contains(shown, frame) {
		t.Fatalf("another person's Afi was shown the unshared try: %s", shown)
	}
	if own := run("santosh", pantry, 200, "show", cards.ID); !strings.Contains(own, draft) {
		t.Fatalf("the try's author is not shown their own try: %s", own)
	}
	if listed := run("abir", pantry, 200, "asset", "list", cards.ID); strings.Contains(listed, sha) {
		t.Fatalf("another person's Afi was listed the try's picture: %s", listed)
	}
	if listed := run("santosh", pantry, 200, "asset", "list", cards.ID); !strings.Contains(listed, sha) {
		t.Fatalf("the try's author is not listed their own picture: %s", listed)
	}
	// `marks --unread` takes what is unread and marks it read. Another person's
	// Afi is answered the unread comments it is shown, and does not use up the
	// one it is not: the try's author still reads it as unread afterwards.
	if unread := run("abir", pantry, 200, "marks", cards.ID, "--unread"); strings.Contains(unread, "Too dark for the launch?") || !strings.Contains(unread, "Ready for review") {
		t.Fatalf("another person's Afi took the unread comments and read %s", unread)
	}
	// What the server handed over is handed over once: asked again and again,
	// another person's Afi is not given the same comment to answer each time.
	for range 2 {
		if again := run("abir", pantry, 200, "marks", cards.ID, "--unread"); strings.Contains(again, "Ready for review") || strings.Contains(again, "Too dark for the launch?") {
			t.Fatalf("the door handed the same unread comment over again: %s", again)
		}
	}
	if all := run("abir", pantry, 200, "marks", cards.ID); !strings.Contains(all, "Ready for review") {
		t.Fatalf("a comment that was handed over left the canvas's marks: %s", all)
	}
	// A comment written since is unread, and is handed over once too.
	o.do(t, "santosh", "POST", path+"/marks", -1, map[string]any{"frame": frame, "text": "One more note"}, 201, nil)
	if next := run("abir", pantry, 200, "marks", cards.ID, "--unread"); !strings.Contains(next, "One more note") || strings.Contains(next, "Ready for review") {
		t.Fatalf("after a new comment the door handed over %s, want the new one alone", next)
	}
	// The try's author takes the rest: the comment on the try, which nobody
	// else could use up, and nothing the server had already handed over.
	if unread := run("santosh", pantry, 200, "marks", cards.ID, "--unread"); !strings.Contains(unread, "Too dark for the launch?") {
		t.Fatalf("the comment on the try was used up by someone who was never shown it: %s", unread)
	} else if strings.Contains(unread, "Ready for review") || strings.Contains(unread, "One more note") {
		t.Fatalf("a comment already handed over was handed over again: %s", unread)
	}
	// Taken by its own reader, it is read: the flag's own behaviour where nothing is hidden.
	if unread := run("santosh", pantry, 200, "marks", cards.ID, "--unread"); strings.Contains(unread, "Too dark for the launch?") {
		t.Fatalf("a comment its reader took is still unread: %s", unread)
	}
}
