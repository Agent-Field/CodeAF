package serve

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"image"
	"image/png"
	"net/http/httptest"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
	"github.com/Agent-Field/codeaf/internal/factory/canvasrpc"
	"github.com/Agent-Field/codeaf/internal/factory/live"
)

// canvasProgram is canvas-core's `canvas` program for a test that needs the
// real one, found the way the server finds its own (canvasrpc.Find): the one
// CODEAF_CANVAS_BIN names, else `canvas` beside the running binary, else
// `canvas` on PATH. Every test that needs the program asks here, so they all
// run wherever one is available and skip together where none is.
//
// The program is built from the desk repository (crates/canvas):
// `cargo build --release -p canvas-core --bin canvas`. Without one these tests
// are skipped and say so: what canvas-core decides is canvas-core's, and a
// fake of it would test nothing but the fake. What the server itself decides
// around it (who a command is run for, what an answer is cut to, how a
// refusal is carried, what is recorded) is tested without it, against the
// scripted stand-in (canvas_scripted_test.go).
func canvasProgram(t *testing.T) string {
	t.Helper()
	bin := canvasrpc.Find()
	if bin == "" {
		t.Skipf("no canvas program: set %s to canvas-core's `canvas` (desk repo crates/canvas), or put it on PATH", canvasrpc.BinEnv)
	}
	return bin
}

// canvasOrg is the org scene with canvases kept by the real `canvas` program.
func canvasOrg(t *testing.T) *wsOrg {
	t.Helper()
	bin := canvasProgram(t)
	o := newWSOrg(t)
	o.h.config.Canvas = canvasrpc.New(bin, o.st.CanvasRoot())
	o.h.canvasRoutes()
	return o
}

type canvasOps struct {
	Seq int64 `json:"seq"`
	Ops []struct {
		Seq   int64           `json:"seq"`
		Actor string          `json:"actor"`
		Op    json.RawMessage `json:"op"`
	} `json:"ops"`
}

func ops(list ...string) api.CanvasOpsPost {
	out := api.CanvasOpsPost{}
	for _, s := range list {
		out.Ops = append(out.Ops, json.RawMessage(s))
	}
	return out
}

func TestCheckedCanvasOpsRequiresCurrentSeqAndEditAccess(t *testing.T) {
	o := canvasOrg(t)
	var cv map[string]any
	o.do(t, "santosh", "POST", "/v1/canvases", -1, api.CanvasNew{
		Title: "Invitation",
		Shares: []factory.Share{
			{Kind: "person", ID: "abir", Role: "edit"},
			{Kind: "person", ID: "mia", Role: "view"},
		},
	}, 201, &cv)
	path := "/v1/canvases/" + cv["id"].(string) + "/ops"
	for _, base := range []string{"", `"base_seq":null,`, `"base_seq":-1,`} {
		body := json.RawMessage(`{` + base + `"ops":[{"t":"meta","key":"title","value":"Preview required"}]}`)
		o.do(t, "abir", "POST", path+"/checked", -1, body, 400, nil)
	}
	var first, kept, log canvasOps
	o.do(t, "santosh", "POST", path, -1, ops(
		`{"t":"put","id":"f_invite000000","type":"frame","props":{"kind":"slide","name":"Invitation"}}`,
		`{"t":"put","id":"n_invite000000","parent":"f_invite000000","type":"text","props":{"text":"Start time: 2 pm"}}`,
	), 200, &first)

	edit := ops(`{"t":"patch","id":"n_invite000000","props":{"text":"Start time: 3 pm"}}`)
	edit.BaseSeq = first.Seq
	o.do(t, "mia", "POST", path+"/checked", -1, edit, 403, nil)
	o.do(t, "abir", "POST", path+"/checked", -1, edit, 200, &kept)
	if kept.Seq <= first.Seq || len(kept.Ops) != 1 || kept.Ops[0].Actor != "person:abir" {
		t.Fatalf("checked write was not stored as its signed-in author: %+v", kept)
	}

	older := ops(`{"t":"patch","id":"n_invite000000","props":{"text":"Start time: 4 pm"}}`)
	older.BaseSeq = first.Seq
	var refused struct{ Reason string }
	o.do(t, "santosh", "POST", path+"/checked", -1, older, 409, &refused)
	if refused.Reason != "stale" {
		t.Fatalf("stale checked write should say to review it again, got %q", refused.Reason)
	}
	o.do(t, "mia", "GET", path+"?since="+strconv.FormatInt(first.Seq, 10), -1, nil, 200, &log)
	if log.Seq != kept.Seq || len(log.Ops) != 1 || !strings.Contains(string(log.Ops[0].Op), "Start time: 3 pm") {
		t.Fatalf("stale checked write changed the shared canvas: %+v", log)
	}
}

func TestCheckedCanvasWriteRefusesChangedSignerAndNamesOlderSidecar(t *testing.T) {
	o := newWSOrg(t)
	side := newScriptedCanvas(t, o.st.CanvasRoot(), map[string]string{
		"viewer_apply_checked": `{"error":{"code":"usage","message":"rpc has no cmd \"viewer_apply_checked\""}}`,
	})
	o.h.config.Canvas = side.side
	o.h.canvasRoutes()
	const id = "cv_abcdefghijkl"
	if _, err := o.st.EditCanvases(func(all factory.OrgCanvases) (bool, error) {
		all[id] = factory.OrgCanvas{ID: id, Owner: factory.WorkstreamOwner{Kind: "person", ID: "santosh"}, CreatedBy: "santosh", CreatedAt: o.h.clock()}
		return true, nil
	}); err != nil {
		t.Fatal(err)
	}

	path := "/v1/canvases/" + id + "/ops/checked"
	change := ops(`{"t":"meta","key":"title","value":"Reviewed title"}`)
	change.ExpectedSigner = "abir"
	var refused struct{ Reason string }
	o.do(t, "santosh", "POST", path, -1, change, 409, &refused)
	if refused.Reason != "caller_changed" || len(side.asked("")) != 0 {
		t.Fatalf("changed signer reached the Canvas service: %+v", refused)
	}
	change.ExpectedSigner = "santosh"
	o.do(t, "santosh", "POST", path, -1, change, 409, &refused)
	if refused.Reason != api.CanvasCheckedUnsupported || len(side.asked("viewer_apply_checked")) != 1 || len(side.asked("viewer_apply")) != 0 {
		t.Fatalf("incompatible Canvas service was not handled without fallback: %+v", refused)
	}
}

// TWO PEOPLE, ONE CANVAS, DIFFERENT FRAMES: santosh and abir each hold a hand
// on their own frame and both write at once; each sees the other's ops; a
// write into the frame the other's hand is on is refused with 409, naming
// who and carrying what the writer has not seen. Every op is stamped as the
// person who sent it.
func TestTwoPeopleWriteOneCanvasInDifferentFrames(t *testing.T) {
	o := canvasOrg(t)
	var cv map[string]any
	o.do(t, "santosh", "POST", "/v1/canvases", -1, api.CanvasNew{Title: "Webhook board", Shares: []factory.Share{{Kind: "person", ID: "abir", Role: "edit"}}}, 201, &cv)
	id := cv["id"].(string)
	if cv["my_role"] != "full" || cv["title"] != "Webhook board" {
		t.Fatalf("made: %v", cv)
	}
	path := "/v1/canvases/" + id
	o.do(t, "santosh", "POST", path+"/ops", -1, ops(
		`{"t":"put","id":"f_santosh0000a","type":"frame","props":{"kind":"board","name":"Santosh"}}`,
		`{"t":"put","id":"f_abir00000000","type":"frame","props":{"kind":"board","name":"Abir"}}`,
		`{"t":"put","id":"n_santosh0000a","parent":"f_santosh0000a","type":"text","props":{"text":"s","x":0,"y":0,"w":80,"h":20}}`,
		`{"t":"put","id":"n_abir00000000","parent":"f_abir00000000","type":"text","props":{"text":"a","x":0,"y":0,"w":80,"h":20}}`,
	), 200, nil)

	// Both take a hand on their own frame and write there.
	var base canvasOps
	o.do(t, "abir", "GET", path+"/ops?since=0", -1, nil, 200, &base)
	o.do(t, "santosh", "POST", path+"/ops", -1, ops(`{"t":"lease","frame":"f_santosh0000a","actor":"","until":"hand"}`), 200, nil)
	o.do(t, "abir", "POST", path+"/ops", -1, ops(`{"t":"lease","frame":"f_abir00000000","actor":"","until":"hand"}`), 200, nil)
	var s, a canvasOps
	o.do(t, "santosh", "POST", path+"/ops", -1, ops(`{"t":"patch","id":"n_santosh0000a","props":{"text":"santosh typing"}}`), 200, &s)
	o.do(t, "abir", "POST", path+"/ops", -1, ops(`{"t":"patch","id":"n_abir00000000","props":{"text":"abir typing"}}`), 200, &a)
	if len(s.Ops) != 1 || s.Ops[0].Actor != "person:santosh" || len(a.Ops) != 1 || a.Ops[0].Actor != "person:abir" {
		t.Fatalf("stamped as the writer: %+v %+v", s, a)
	}

	// Each sees the other's ops.
	var seen canvasOps
	o.do(t, "abir", "GET", path+"/ops?since="+seqText(base.Seq), -1, nil, 200, &seen)
	var byS bool
	for _, r := range seen.Ops {
		byS = byS || r.Actor == "person:santosh" && strings.Contains(string(r.Op), "santosh typing")
	}
	if !byS || seen.Seq != a.Seq {
		t.Fatalf("abir did not see santosh's edit: %+v", seen)
	}

	// abir in santosh's frame: 409, who, and what abir has not seen.
	w := o.raw(t, "abir", "POST", path+"/ops", api.CanvasOpsPost{BaseSeq: base.Seq, Ops: []json.RawMessage{json.RawMessage(`{"t":"patch","id":"n_santosh0000a","props":{"text":"mine"}}`)}})
	if w.Code != 409 {
		t.Fatalf("into santosh's frame: %d %s", w.Code, w.Body)
	}
	var c api.CanvasConflict
	_ = json.Unmarshal(w.Body.Bytes(), &c)
	if c.Holder != "person:santosh" || c.Frame != "f_santosh0000a" || c.Reason != "conflict" || c.Error != "santosh is working in this frame" || len(c.Ops) < 3 {
		t.Fatalf("conflict: %s", w.Body)
	}
	// Nor may abir take that hand.
	if w := o.raw(t, "abir", "POST", path+"/ops", ops(`{"t":"lease","frame":"f_santosh0000a","actor":"","until":"hand"}`)); w.Code != 409 {
		t.Fatalf("abir took santosh's hand: %d %s", w.Code, w.Body)
	}
	var snap struct {
		Nodes []struct {
			ID    string         `json:"id"`
			Props map[string]any `json:"props"`
		} `json:"nodes"`
	}
	o.do(t, "santosh", "GET", path+"/snapshot", -1, nil, 200, &snap)
	for _, n := range snap.Nodes {
		if n.ID == "n_santosh0000a" && n.Props["text"] != "santosh typing" {
			t.Fatalf("the refused write landed: %v", n.Props)
		}
	}
}

// AN OP NAMES NOBODY BUT ITS SENDER: a hand for someone else, a member, an
// agent's wait or a reserved meta key is refused before canvas-core sees it.
func TestCanvasOpsAreThePersonsOwn(t *testing.T) {
	v := Viewer{Handle: "abir"}
	now := time.Date(2026, 11, 13, 12, 0, 0, 0, time.UTC)
	for _, bad := range []string{
		`{"t":"lease","frame":"f_x","actor":"person:santosh","until":"hand"}`,
		`{"t":"member","actor":"person:mia","kind":"person","role":"edit"}`,
		`{"t":"wait","frame":"f_x"}`,
		`{"t":"proposal","frame":"f_x","holder":"x","op":{}}`,
		`{"t":"meta","key":"trashed","value":"now"}`,
		`{"t":"meta","key":"invite:did:x","value":"{}"}`,
		`not json`,
	} {
		if _, _, err := cleanCanvasOps([]json.RawMessage{json.RawMessage(bad)}, v, now); err == nil {
			t.Errorf("accepted %s", bad)
		}
	}
	got, handsOnly, err := cleanCanvasOps([]json.RawMessage{json.RawMessage(`{"t":"lease","frame":"f_x","actor":"","until":"hand"}`)}, v, now)
	if err != nil || !handsOnly || got[0]["actor"] != "person:abir" || got[0]["until"] != "2026-11-13T12:00:10.000Z" {
		t.Fatalf("hand: %v %v %v", got, handsOnly, err)
	}
	for _, content := range []string{
		`{"t":"meta","key":"title","value":"x"}`,
		`{"t":"cells","frame":"f_budget","set":{"B2":"20"}}`,
	} {
		if _, handsOnly, err := cleanCanvasOps([]json.RawMessage{json.RawMessage(content)}, v, now); err != nil || handsOnly {
			t.Errorf("content op must need edit: %s: handsOnly=%v err=%v", content, handsOnly, err)
		}
	}
}

// THE ROLES: someone it is not shared with gets 404 for everything; view
// reads but neither comments nor writes; comment adds a mark (kept with who
// wrote it) and takes a hand but writes nothing; only full shares or
// deletes. The operator is never told a private canvas exists.
func TestCanvasRolesAndPrivacy(t *testing.T) {
	o := canvasOrg(t)
	var cv map[string]any
	o.do(t, "santosh", "POST", "/v1/canvases", -1, api.CanvasNew{Title: "Launch", Shares: []factory.Share{{Kind: "person", ID: "abir", Role: "view"}, {Kind: "person", ID: "mia", Role: "comment"}}}, 201, &cv)
	id := cv["id"].(string)
	path := "/v1/canvases/" + id
	o.do(t, "santosh", "POST", path+"/ops", -1, ops(`{"t":"put","id":"f_launch00000a","type":"frame","props":{"kind":"board","name":"One"}}`), 200, nil)

	o.do(t, "abir", "GET", path+"/snapshot", -1, nil, 200, nil)
	o.do(t, "abir", "POST", path+"/ops", -1, ops(`{"t":"meta","key":"title","value":"x"}`), 403, nil)
	o.do(t, "abir", "POST", path+"/marks", -1, map[string]any{"text": "hm"}, 403, nil)
	var mark map[string]any
	o.do(t, "mia", "POST", path+"/marks", -1, map[string]any{"frame": "f_launch00000a", "text": "bigger?"}, 201, &mark)
	if mark["by"] != "person:mia" {
		t.Fatalf("mark: %v", mark)
	}
	o.do(t, "mia", "POST", path+"/ops", -1, ops(`{"t":"lease","frame":"f_launch00000a","actor":"","until":"hand"}`), 200, nil)
	o.do(t, "mia", "POST", path+"/ops", -1, ops(`{"t":"put","type":"frame","props":{"kind":"board","name":"Mia"}}`), 403, nil)
	o.do(t, "mia", "PUT", path+"/shares", -1, api.CanvasSharesPut{Shares: []factory.Share{}}, 403, nil)
	o.do(t, "mia", "DELETE", path, -1, nil, 403, nil)

	// Private: shares grant nothing, and the operator is not told it exists,
	// not even its name (OWNER-DECISIONS §8).
	priv := true
	o.do(t, "santosh", "PUT", path+"/shares", -1, api.CanvasSharesPut{Shares: []factory.Share{{Kind: "person", ID: "abir", Role: "edit"}}, Private: &priv}, 200, nil)
	o.do(t, "abir", "GET", path, -1, nil, 404, nil)
	o.do(t, "owner", "GET", path+"/snapshot", -1, nil, 404, nil)
	var list struct {
		Canvases []map[string]any `json:"canvases"`
	}
	o.do(t, "owner", "GET", "/v1/canvases", -1, nil, 200, &list)
	if len(list.Canvases) != 0 {
		t.Fatalf("the operator was told a private canvas exists: %v", list.Canvases)
	}
	o.do(t, "abir", "GET", "/v1/canvases", -1, nil, 200, &list)
	if len(list.Canvases) != 0 {
		t.Fatalf("abir sees a private canvas: %v", list.Canvases)
	}
	o.do(t, "santosh", "DELETE", path, -1, nil, 204, nil)
	o.do(t, "santosh", "GET", path, -1, nil, 404, nil)
}

// A COMMENT THREAD ON A CANVAS IS THE DESK'S SHAPES (canvas_comments.go): a
// reply names its thread with {"doc":"reply","thread"}, and a thread is
// resolved by {"doc":"resolved","thread"} with no words of its own. A comment
// and a reply are news to the canvas's other readers, under the thread's
// first comment; a resolution and a request to write are not.
//
// canvas-core holds the thread's rules and the server says them in its words:
// who may only comment resolves the threads they started and nobody else's
// (whoever can change the canvas resolves any), a resolved thread takes no
// more replies, and who wrote a mark is the signed-in caller whatever the
// request's shape claims.
func TestCanvasCommentThreadActivity(t *testing.T) {
	o := canvasOrg(t)
	var cv map[string]any
	o.do(t, "santosh", "POST", "/v1/canvases", -1, api.CanvasNew{Title: "Design review", Shares: []factory.Share{{Kind: "person", ID: "mia", Role: "comment"}}}, 201, &cv)
	id := cv["id"].(string)
	path := "/v1/canvases/" + id
	const frame = "f_launch00000a"
	o.do(t, "santosh", "POST", path+"/ops", -1, ops(`{"t":"put","id":"f_launch00000a","type":"frame","props":{"kind":"board","name":"One"}}`), 200, nil)

	var root, reply struct{ ID string }
	// mia's pin claims to be santosh's: the server writes her over the claim.
	o.do(t, "mia", "POST", path+"/marks", -1, map[string]any{"frame": frame, "shape": map[string]any{"x": 8, "y": 10, "by": "person:santosh"}, "text": "Please adjust the color."}, 201, &root)
	post := func(who string, shape map[string]string, words string, status int, out any) {
		t.Helper()
		o.do(t, who, "POST", path+"/marks", -1, map[string]any{"frame": frame, "shape": shape, "text": words}, status, out)
	}
	post("santosh", map[string]string{"doc": "reply", "thread": root.ID}, "I will take a look.", 201, &reply)
	post("santosh", map[string]string{"doc": "reply", "thread": root.ID}, "", 400, nil)
	post("santosh", map[string]string{"doc": "resolved"}, "", 400, nil)

	notices := func(who string) []factory.ActivityNotice {
		t.Helper()
		var feed factory.ActivityFeed
		o.do(t, who, "GET", "/v1/profile/activity", -1, nil, 200, &feed)
		var out []factory.ActivityNotice
		for _, n := range feed.Notices {
			if strings.HasPrefix(n.ID, "canvas/") {
				out = append(out, n)
			}
		}
		return out
	}
	checkNotice := func(who, verb, markID, words string) {
		t.Helper()
		got := notices(who)
		if len(got) != 1 {
			t.Fatalf("%s: expected only the other person's notice, got %+v", who, got)
		}
		n := got[0]
		target := factory.ActivityTarget{Kind: "canvas", Object: id, Sub: root.ID}
		if n.ID != "canvas/"+id+"/"+markID || n.Read || n.Title != "New Canvas "+verb || n.Preview != words || n.Source == "" || n.Target != target {
			t.Fatalf("%s: incorrect notice %+v", who, n)
		}
	}
	checkNotice("santosh", "comment", root.ID, "Please adjust the color.")
	checkNotice("mia", "reply", reply.ID, "I will take a look.")

	// The desk writes a reply as an op beside its other changes: the same news.
	o.do(t, "santosh", "POST", path+"/ops", -1, ops(`{"t":"mark","id":"m_reply00000b","frame":"`+frame+`","shape":{"doc":"reply","thread":"`+root.ID+`"},"text":"Done: it is teal now."}`), 200, nil)
	got := notices("mia")
	if len(got) != 2 || got[0].ID != "canvas/"+id+"/m_reply00000b" || got[0].Title != "New Canvas reply" || got[0].Target.Sub != root.ID {
		t.Fatalf("a reply written as an op: %+v", got)
	}

	// Someone who may only comment resolves the threads they started. mia did
	// not start santosh's: she is refused in canvas-core's words, and it stays open.
	refused := func(who, method, route string, body any, status int, words string) {
		t.Helper()
		w := o.raw(t, who, method, route, body)
		if said := errorOf(t, w.Body.Bytes()); w.Code != status || said != words {
			t.Fatalf("%s %s %s = %d %q, want %d %q", who, method, route, w.Code, said, status, words)
		}
	}
	var other struct{ ID string }
	o.do(t, "santosh", "POST", path+"/marks", -1, map[string]any{"frame": frame, "shape": map[string]any{"x": 40, "y": 10}, "text": "Is the logo final?"}, 201, &other)
	refused("mia", "POST", path+"/marks", map[string]any{"frame": frame, "shape": map[string]string{"doc": "resolved", "thread": other.ID}, "text": ""},
		403, "Only whoever started this thread, or someone who can change the canvas, can resolve it.")

	// Her own thread she resolves, with no comment of her own, and whoever can
	// change the canvas resolves any; a request to write is an ask to an
	// agent. None of it is news.
	told, toldOwner := len(notices("mia")), len(notices("santosh"))
	post("mia", map[string]string{"doc": "resolved", "thread": root.ID}, "", 201, nil)
	post("santosh", map[string]string{"doc": "pending"}, "Write the summary", 201, nil)
	if got := notices("mia"); len(got) != told {
		t.Fatalf("a resolution or a request to write was told as news: %+v", got)
	}

	// A RESOLVED THREAD TAKES NO MORE REPLIES. The refusal is canvas-core's and
	// is answered in its words through both doors a person's reply comes by;
	// a reply that was not kept is told to nobody.
	const resolved = "This comment thread is resolved."
	refused("mia", "POST", path+"/marks", map[string]any{"frame": frame, "shape": map[string]string{"doc": "reply", "thread": root.ID}, "text": "One more thing."}, 409, resolved)
	refused("santosh", "POST", path+"/ops", ops(`{"t":"mark","id":"m_reply00000c","frame":"`+frame+`","shape":{"doc":"reply","thread":"`+root.ID+`"},"text":"Too late."}`), 409, resolved)
	if got := notices("mia"); len(got) != told {
		t.Fatalf("a reply to a resolved thread was told as news: %+v", got)
	}
	if got := notices("santosh"); len(got) != toldOwner {
		t.Fatalf("a refused reply reached the thread's other reader: %+v", got)
	}

	// Who wrote each mark stays with it, on a comment and on a reply, and is
	// the person who sent it: the writer mia's pin claimed is not believed.
	var kept struct {
		Marks []canvasMark `json:"marks"`
	}
	o.do(t, "mia", "GET", path+"/marks", -1, nil, 200, &kept)
	threads := canvasThreads(kept.Marks)
	if len(threads) != 2 || threads[0].ID != root.ID || threads[0].By != "person:mia" || !threads[0].Resolved || threads[0].Resolution != "" ||
		len(threads[0].Replies) != 2 || threads[0].Replies[0].By != "person:santosh" || threads[0].Replies[1].Text != "Done: it is teal now." ||
		threads[1].ID != other.ID || threads[1].By != "person:santosh" || threads[1].Resolved {
		t.Fatalf("the threads as the server reads them: %+v", threads)
	}
	for _, m := range kept.Marks {
		if m.ID == root.ID && (m.By != "person:mia" || strings.Contains(string(m.Shape), "santosh")) {
			t.Fatalf("the pin kept the writer its sender claimed: by %q, shape %s", m.By, m.Shape)
		}
	}
	feed, err := o.st.ActivityFeed("abir", 0, "")
	if err != nil || len(feed.Notices) != 0 {
		t.Fatalf("unshared canvas reached Abir: %+v %v", feed, err)
	}
}

// A CHANGE IS HEARD by those who may view the canvas, with its seq and who
// wrote it, and by nobody else.
func TestCanvasEventsReachOnlyItsPeople(t *testing.T) {
	o := canvasOrg(t)
	var cv map[string]any
	o.do(t, "santosh", "POST", "/v1/canvases", -1, api.CanvasNew{Title: "Shared", Owner: &api.WorkstreamOwner{Kind: "team", ID: "tm_platform"}}, 201, &cv)
	id := cv["id"].(string)
	var out canvasOps
	o.do(t, "abir", "POST", "/v1/canvases/"+id+"/ops", -1, ops(`{"t":"put","type":"frame","props":{"kind":"board","name":"A"}}`), 200, &out)
	events, _, err := live.Read(o.st.Root())
	if err != nil {
		t.Fatal(err)
	}
	var last live.Event
	for _, e := range events {
		if e.Kind == api.EventCanvasChanged {
			last = e
		}
	}
	sees := func(who string) (string, bool) {
		r := httptest.NewRequest("GET", "/v1/events", nil)
		r.RemoteAddr = "192.0.2.1:1234"
		r.Header.Set("Authorization", "Bearer "+o.tokens[who])
		e, ok := o.h.liveForViewer(r, last)
		return string(e.Data), ok
	}
	want := `{"kind":"canvas.changed","id":"` + id + `","seq":` + seqText(out.Seq) + `,"by":"abir"}`
	if got, ok := sees("santosh"); !ok || got != want {
		t.Fatalf("santosh: %s %v; want %s", got, ok, want)
	}
	if _, ok := sees("mia"); ok {
		t.Fatal("mia is not in Platform and heard it")
	}
}

func TestCanvasImportWithoutBundledAssets(t *testing.T) {
	o := canvasOrg(t)
	const snap = `{"id":"cv_laptop000001","meta":{"title":"Mine"},"tokens":[],"nodes":[],"members":[],"leases":[],"items":[],"seq":0}`
	var made api.CanvasRow
	o.do(t, "santosh", "POST", "/v1/canvases/import", -1, api.CanvasImport{
		Snapshot: json.RawMessage(snap), FromLocalID: "cv_laptop000001",
	}, 201, &made)
	if made.ID == "" || made.Title != "Mine" {
		t.Fatalf("imported canvas: %+v", made)
	}
}

// A LAPTOP CANVAS MOVES IN ONCE: its nodes, tokens and assets arrive, it is
// the importer's, and moving it again answers the same canvas.
func TestCanvasImportMovesALaptopCanvasInOnce(t *testing.T) {
	o := canvasOrg(t)
	img := []byte("\x89PNG pretend")
	sum := sha256.Sum256(img)
	sha := hex.EncodeToString(sum[:])
	snap := `{"id":"cv_laptop000001","meta":{"title":"Mine"},"tokens":[],"members":[],"leases":[],"seq":9,
	  "nodes":[{"id":"f_pics00000000","parent":null,"ord":"a0","type":"frame","props":{"kind":"board","name":"Pics"},"rev":1},
	           {"id":"n_pic000000000","parent":"f_pics00000000","ord":"a0","type":"image","props":{"asset":"` + sha + `","x":0,"y":0,"w":4,"h":4},"rev":1}]}`
	body := api.CanvasImport{Snapshot: json.RawMessage(snap), FromLocalID: "cv_laptop000001", Assets: []api.CanvasAsset{{Sha: sha, Data: img, Type: "image/png", Name: "p.png"}}}
	var first, again map[string]any
	o.do(t, "santosh", "POST", "/v1/canvases/import", -1, body, 201, &first)
	o.do(t, "santosh", "POST", "/v1/canvases/import", -1, body, 200, &again)
	if first["id"] != again["id"] || first["title"] != "Mine" || first["my_role"] != "full" {
		t.Fatalf("import: %v / %v", first, again)
	}
	w := o.raw(t, "santosh", "GET", "/v1/canvases/"+first["id"].(string)+"/assets/"+sha, nil)
	if w.Code != 200 || w.Body.String() != string(img) || w.Header().Get("Content-Type") != "image/png" {
		t.Fatalf("asset: %d %q %s", w.Code, w.Body, w.Header())
	}
	// A canvas with no pictures moves too (owner's test, 2026-11-26: the server
	// sent canvas-core "assets": null and every picture-free move failed).
	plain := api.CanvasImport{Snapshot: json.RawMessage(`{"id":"cv_laptop000002","meta":{"title":"Invite"},"tokens":[],"members":[],"leases":[],"items":[],"seq":1,"nodes":[]}`), FromLocalID: "cv_laptop000002"}
	var invite map[string]any
	o.do(t, "santosh", "POST", "/v1/canvases/import", -1, plain, 201, &invite)
	if invite["title"] != "Invite" {
		t.Fatalf("a canvas with no pictures: %v", invite)
	}
	// Someone else moving their own laptop canvas of the same id gets their own.
	var abirs map[string]any
	o.do(t, "abir", "POST", "/v1/canvases/import", -1, body, 201, &abirs)
	if abirs["id"] == first["id"] {
		t.Fatal("abir's import answered santosh's canvas")
	}
}

// WHO IS IN A CANVAS, AND ON WHICH FRAME: abir in santosh's shared canvas
// sees santosh on his frame; mia, who it is not shared with, gets 404 for a
// heartbeat and hears none of it.
func TestCanvasPresenceSaysWhoIsOnWhichFrame(t *testing.T) {
	o := canvasOrg(t)
	var cv map[string]any
	o.do(t, "santosh", "POST", "/v1/canvases", -1, api.CanvasNew{Title: "Board", Shares: []factory.Share{{Kind: "person", ID: "abir", Role: "edit"}}}, 201, &cv)
	id := cv["id"].(string)
	o.beat(t, "santosh", page(id, "canvas", "f_santosh0000a", true), 200)
	got := o.beat(t, "abir", page(id, "canvas", "f_abir00000000", false), 200)
	want := []api.PresenceHere{{Handle: "abir", Part: "f_abir00000000"}, {Handle: "santosh", Part: "f_santosh0000a", Editing: true}}
	if !reflect.DeepEqual(got.Here, want) {
		t.Fatalf("here: %+v; want %+v", got.Here, want)
	}
	o.beat(t, "mia", page(id, "canvas", "f_santosh0000a", false), 404)
	if seen := o.presenceSeen(t, "mia"); len(seen) != 0 {
		t.Fatalf("mia heard a canvas she cannot see: %+v", seen)
	}
	if seen := o.presenceSeen(t, "abir"); len(seen) == 0 {
		t.Fatal("abir heard nobody")
	}
}

func seqText(n int64) string { return strconv.FormatInt(n, 10) }

// raw sends one request as who and answers the recorder whatever its status.
func (o *wsOrg) raw(t *testing.T, who, method, path string, body any) *httptest.ResponseRecorder {
	t.Helper()
	text := ""
	if body != nil {
		data, _ := json.Marshal(body)
		text = string(data)
	}
	r := httptest.NewRequest(method, path, strings.NewReader(text))
	r.RemoteAddr = "192.0.2.1:1234"
	r.Header.Set("Authorization", "Bearer "+o.tokens[who])
	w := httptest.NewRecorder()
	o.h.ServeHTTP(w, r)
	return w
}

// THE WORDS IN A FRAME ARE THE CANVAS'S: a frame's document is found only by
// those who may view the canvas and only while the frame is on it, written
// only with edit, and dropped when the frame or the whole canvas is deleted.
func TestAFramesWordsFollowItsCanvas(t *testing.T) {
	o := canvasOrg(t)
	var cv map[string]any
	o.do(t, "santosh", "POST", "/v1/canvases", -1, api.CanvasNew{Title: "Words", Shares: []factory.Share{{Kind: "person", ID: "abir", Role: "view"}}}, 201, &cv)
	id := cv["id"].(string)
	path := "/v1/canvases/" + id
	o.do(t, "santosh", "POST", path+"/ops", -1, ops(
		`{"t":"put","id":"f_words0000000","type":"frame","props":{"kind":"board","name":"Words"}}`,
		`{"t":"put","id":"f_other0000000","type":"frame","props":{"kind":"board","name":"Other"}}`,
	), 200, nil)
	doc := "canvas/" + id + "/frame/f_words0000000"
	other := "canvas/" + id + "/frame/f_other0000000"
	var up api.DocUpdated
	o.do(t, "santosh", "POST", "/v1/docs/"+doc+"/updates", -1, api.DocUpdatePost{Update: b64("hello"), Seed: true}, 200, &up)
	o.do(t, "santosh", "POST", "/v1/docs/"+other+"/updates", -1, api.DocUpdatePost{Update: b64("there"), Seed: true}, 200, nil)
	if up.Seq != 1 || up.By != "santosh" {
		t.Fatalf("stamped %+v", up)
	}

	// abir views: reads, cannot write. mia is not shared: absent. A frame
	// the canvas does not have is absent too.
	var st api.DocState
	o.do(t, "abir", "GET", "/v1/docs/"+doc, -1, nil, 200, &st)
	if st.Seq != 1 || st.CanEdit {
		t.Fatalf("abir reads %+v", st)
	}
	o.do(t, "abir", "POST", "/v1/docs/"+doc+"/updates", -1, api.DocUpdatePost{BaseSeq: 1, Update: b64("x")}, 403, nil)
	o.do(t, "mia", "GET", "/v1/docs/"+doc, -1, nil, 404, nil)
	o.do(t, "santosh", "GET", "/v1/docs/canvas/"+id+"/frame/f_nothere000000", -1, nil, 404, nil)

	// Deleting the frame drops its words; putting it back starts empty.
	o.do(t, "santosh", "POST", path+"/ops", -1, ops(`{"t":"del","id":"f_words0000000"}`), 200, nil)
	o.do(t, "santosh", "GET", "/v1/docs/"+doc, -1, nil, 404, nil)
	o.do(t, "santosh", "POST", path+"/ops", -1, ops(`{"t":"put","id":"f_words0000000","type":"frame","props":{"kind":"board","name":"Again"}}`), 200, nil)
	o.do(t, "santosh", "GET", "/v1/docs/"+doc, -1, nil, 200, &st)
	if st.Seq != 0 || len(st.Updates) != 0 {
		t.Fatalf("a deleted frame's words came back: %+v", st)
	}

	// Deleting the canvas drops every frame's words.
	o.do(t, "santosh", "DELETE", path, -1, nil, 204, nil)
	store, err := o.h.docStore()
	if err != nil {
		t.Fatal(err)
	}
	if left, err := store.Since(other, 0); err != nil || left.Seq != 0 {
		t.Fatalf("a deleted canvas's words were kept: %+v %v", left, err)
	}
}

func TestTrashedCanvasLeavesLiveFilesAndRestoresWithCanvas(t *testing.T) {
	o := canvasOrg(t)
	ws := o.create(t, "santosh", api.WorkstreamNew{Name: "Pantry"})
	var cv api.CanvasRow
	o.do(t, "santosh", "POST", "/v1/canvases", -1, api.CanvasNew{Title: "Layouts", Workstream: ws.ID}, 201, &cv)
	path := "/v1/workstreams/" + ws.ID + "/files"
	var list api.WorkstreamFiles
	list = api.WorkstreamFiles{}
	o.do(t, "santosh", "GET", path, -1, nil, 200, &list)
	fileNamed(t, list.Files, "Layouts")
	trashed := true
	o.do(t, "santosh", "PATCH", "/v1/canvases/"+cv.ID, -1, api.CanvasPatch{Trashed: &trashed}, 200, nil)
	list = api.WorkstreamFiles{}
	o.do(t, "santosh", "GET", path, -1, nil, 200, &list)
	for _, f := range list.Files {
		if f.CanvasID == cv.ID {
			t.Fatal("trashed canvas remains in live Files")
		}
	}
	trashed = false
	o.do(t, "santosh", "PATCH", "/v1/canvases/"+cv.ID, -1, api.CanvasPatch{Trashed: &trashed}, 200, nil)
	list = api.WorkstreamFiles{}
	o.do(t, "santosh", "GET", path, -1, nil, 200, &list)
	fileNamed(t, list.Files, "Layouts")
	o.do(t, "santosh", "DELETE", "/v1/canvases/"+cv.ID, -1, nil, 204, nil)
	list = api.WorkstreamFiles{}
	o.do(t, "santosh", "GET", path, -1, nil, 200, &list)
	for _, f := range list.Files {
		if f.CanvasID == cv.ID {
			t.Fatal("deleted canvas remains in live Files")
		}
	}
}

func TestCanvasTrashPublishesFilesRefresh(t *testing.T) {
	o := canvasOrg(t)
	ws := o.create(t, "santosh", api.WorkstreamNew{Name: "Pantry"})
	var cv api.CanvasRow
	o.do(t, "santosh", "POST", "/v1/canvases", -1, api.CanvasNew{Title: "Layouts", Workstream: ws.ID}, 201, &cv)
	o.do(t, "santosh", "GET", "/v1/workstreams/"+ws.ID+"/files", -1, nil, 200, nil)
	trashed := true
	o.do(t, "santosh", "PATCH", "/v1/canvases/"+cv.ID, -1, api.CanvasPatch{Trashed: &trashed}, 200, nil)
	events, _, err := live.Read(o.st.Root())
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range events {
		if e.Kind != api.EventWorkstreamChanged {
			continue
		}
		var change api.WorkstreamEvent
		if json.Unmarshal(e.Data, &change) == nil && change.ID == ws.ID && change.Part == api.PartFiles {
			return
		}
	}
	t.Fatal("canvas trash did not tell open Files views to refresh")
}

func TestPictureTriesAreScopedToAuthenticatedViewer(t *testing.T) {
	o := canvasOrg(t)
	var cv map[string]any
	o.do(t, "santosh", "POST", "/v1/canvases", -1, api.CanvasNew{
		Title: "Picture", Shares: []factory.Share{{Kind: "person", ID: "abir", Role: "edit"}},
	}, 201, &cv)
	path := "/v1/canvases/" + cv["id"].(string)
	const frame = "f_picture000001"
	const draft = "v_picture000001"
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
		`{"t":"put","id":"`+frame+`","type":"frame","props":{"kind":"picture","name":"Hero","w":256,"h":256}}`,
		`{"t":"put","id":"`+draft+`","parent":"`+frame+`","type":"version","props":{"asset":"`+sha+`","recipe":{"how":"generate","prompt":"draft recipe","model":"image-model"},"state":"offered","ai":true}}`,
	), 200, nil)

	check := func(viewer string, visible bool) {
		t.Helper()
		for _, endpoint := range []string{"/snapshot", "/ops?since=0"} {
			w := o.raw(t, viewer, "GET", path+endpoint, nil)
			if w.Code != 200 || strings.Contains(w.Body.String(), draft) != visible ||
				strings.Contains(w.Body.String(), "draft recipe") != visible {
				t.Fatalf("%s %s visibility %v: %d %s", viewer, endpoint, visible, w.Code, w.Body)
			}
		}
		w := o.raw(t, viewer, "GET", path+"/assets/"+sha, nil)
		if visible && (w.Code != 200 || !bytes.Equal(w.Body.Bytes(), imageData.Bytes())) || !visible && w.Code != 404 {
			t.Fatalf("%s asset visibility %v: HTTP %d", viewer, visible, w.Code)
		}
	}
	check("santosh", true)
	check("abir", false)
	toggle := func(value string) {
		t.Helper()
		o.do(t, "santosh", "POST", path+"/ops", -1, ops(`{"t":"meta","key":"picture-tries-shared","value":"`+value+`"}`), 200, nil)
	}
	toggle("on")
	check("abir", true)
	toggle("")
	check("abir", false)
	o.do(t, "santosh", "POST", path+"/ops", -1, ops(`{"t":"patch","id":"`+draft+`","props":{"state":null}}`), 200, nil)
	check("abir", true)
}

// A comment on a picture try is read by whoever can see the try, so nobody
// else is told of it; a comment everyone reads is told as before.
func TestACommentOnAPrivatePictureTryTellsNobodyElse(t *testing.T) {
	o := canvasOrg(t)
	var cv map[string]any
	o.do(t, "santosh", "POST", "/v1/canvases", -1, api.CanvasNew{
		Title: "Picture", Shares: []factory.Share{{Kind: "person", ID: "abir", Role: "edit"}},
	}, 201, &cv)
	path := "/v1/canvases/" + cv["id"].(string)
	const frame = "f_picture000001"
	const draft = "v_picture000001"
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
		`{"t":"put","id":"`+frame+`","type":"frame","props":{"kind":"picture","name":"Hero","w":256,"h":256}}`,
		`{"t":"put","id":"`+draft+`","parent":"`+frame+`","type":"version","props":{"asset":"`+sha+`","recipe":{"how":"generate","prompt":"draft recipe","model":"image-model"},"state":"offered","ai":true}}`,
	), 200, nil)
	told := func() int {
		t.Helper()
		feed, err := o.st.ActivityFeed("abir", 0, "")
		if err != nil {
			t.Fatal(err)
		}
		return len(feed.Notices)
	}
	o.do(t, "santosh", "POST", path+"/marks", -1, map[string]any{"frame": frame, "node": draft, "text": "Too dark?"}, 201, nil)
	if n := told(); n != 0 {
		t.Fatalf("another editor was told of a comment on a try only its author sees: %d notices", n)
	}
	o.do(t, "santosh", "POST", path+"/marks", -1, map[string]any{"frame": frame, "text": "Ready for review"}, 201, nil)
	if n := told(); n != 1 {
		t.Fatalf("the other editor was told of %d comments, want the one on the frame", n)
	}
}

func TestOrganizationCanvasDraftKeepsSheetCellsForItsCreator(t *testing.T) {
	o := canvasOrg(t)
	var made api.CanvasRow
	o.do(t, "santosh", "POST", "/v1/canvases", -1, api.CanvasNew{
		Title:  "Launch budget",
		Shares: []factory.Share{{Kind: "person", ID: "abir", Role: "comment"}},
	}, 201, &made)
	path := "/v1/canvases/" + made.ID
	o.do(t, "santosh", "POST", path+"/ops", -1, ops(
		`{"t":"put","id":"f_budget","type":"frame","props":{"kind":"sheet","name":"Budget"}}`,
		`{"t":"cells","frame":"f_budget","set":{"A1":"Item","B1":"Cost","A2":"Invites","B2":"10"}}`,
	), 200, nil)
	edit := ops(`{"t":"cells","frame":"f_budget","set":{"B2":"20"}}`)
	o.do(t, "abir", "POST", path+"/ops", -1, edit, 403, nil)
	o.do(t, "santosh", "POST", path+"/ops", -1, edit, 200, nil)

	var snapshot struct {
		Members []struct{ Actor, Role string }
		Cells   map[string]map[string]struct{ Input string }
	}
	o.do(t, "santosh", "GET", path+"/snapshot", -1, nil, 200, &snapshot)
	if len(snapshot.Members) != 1 || snapshot.Members[0].Actor != "person:santosh" || snapshot.Members[0].Role != "edit" {
		t.Fatalf("creator is not a member: %+v", snapshot.Members)
	}
	if cell := snapshot.Cells["f_budget"]["B2"]; cell.Input != "20" {
		t.Fatalf("edited cell = %+v", cell)
	}
}
