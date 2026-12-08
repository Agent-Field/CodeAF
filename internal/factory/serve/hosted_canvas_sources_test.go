package serve

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/acl"
	"github.com/Agent-Field/codeaf/internal/factory/api"
	"github.com/Agent-Field/codeaf/internal/factory/store"
	"github.com/Agent-Field/codeaf/internal/remote"
)

// keepCanvasRecord writes a canvas straight into the organization's index, so
// the rules about a session's canvas sources are tested where no canvas
// program is installed.
func keepCanvasRecord(t *testing.T, rig *hostedRig, c factory.OrgCanvas) {
	t.Helper()
	if _, err := rig.st.EditCanvases(func(all factory.OrgCanvases) (bool, error) {
		all[c.ID] = c
		return true, nil
	}); err != nil {
		t.Fatal(err)
	}
}

// A DELETED CANVAS STOPS BEING A REASON TO REFUSE. A hosted chat keeps the
// canvases it read as sources, and a reader needs view on each. A source that
// was deleted can never be shared again: held against a reader it closed the
// chat to everyone for good, its owner included. A canvas that still exists
// and was unshared keeps refusing.
func TestADeletedCanvasSourceNoLongerClosesAHostedChat(t *testing.T) {
	rig := newHostedRig(t)
	const gone, kept = "cv_0123456789abcdef01234567", "cv_89abcdef0123456701234567"
	shared := []factory.Share{{Kind: "person", ID: "santosh", Role: "view"}, {Kind: "person", ID: "mia", Role: "view"}}
	for _, id := range []string{gone, kept} {
		keepCanvasRecord(t, rig, factory.OrgCanvas{ID: id, Owner: factory.WorkstreamOwner{Kind: "person", ID: "abir"}, Shares: shared, CreatedBy: "abir", CreatedAt: rig.h.clock()})
	}
	chat := rig.create(t, "santosh")
	hostedGrant(t, rig, "santosh", chat, "mia", "view")
	if err := rig.st.KeepSessionCanvases(chat, []string{gone, kept}); err != nil {
		t.Fatal(err)
	}
	opens := func(who string, status int, why string) {
		t.Helper()
		if w := rig.send(who, http.MethodGet, "/v1/hosted/sessions/"+chat, nil, nil); w.Code != status {
			t.Fatalf("%s: %s opening the chat answered %d %s, want %d", why, who, w.Code, w.Body, status)
		}
	}
	listed := func(who string) bool {
		t.Helper()
		w := rig.send(who, http.MethodGet, "/v1/hosted/sessions", nil, nil)
		if w.Code != http.StatusOK {
			t.Fatalf("%s listing chats: %d %s", who, w.Code, w.Body)
		}
		return strings.Contains(w.Body.String(), chat)
	}
	opens("santosh", http.StatusOK, "every source is shared")
	opens("mia", http.StatusOK, "every source is shared")

	// abir deletes one source: the record goes, as DELETE /v1/canvases/{id} drops it.
	if _, err := rig.st.EditCanvases(func(all factory.OrgCanvases) (bool, error) {
		delete(all, gone)
		return true, nil
	}); err != nil {
		t.Fatal(err)
	}
	opens("santosh", http.StatusOK, "a source was deleted")
	opens("mia", http.StatusOK, "a source was deleted")
	if !listed("santosh") || !listed("mia") {
		t.Fatal("a deleted source took the chat off its readers' lists")
	}
	left, err := rig.st.SessionCanvases(chat)
	if err != nil || len(left) != 1 || left[0] != kept {
		t.Fatalf("the chat's sources after the delete = %v %v, want only the canvas that still exists", left, err)
	}
	// A source row for a canvas that is not there (an older server left one) asks nothing either.
	if err := rig.st.KeepSessionCanvases(chat, []string{gone}); err != nil {
		t.Fatal(err)
	}
	opens("mia", http.StatusOK, "a source row names no canvas")

	// The canvas that still exists is unshared from mia: she is refused, the owner is not.
	keepCanvasRecord(t, rig, factory.OrgCanvas{ID: kept, Owner: factory.WorkstreamOwner{Kind: "person", ID: "abir"}, Shares: shared[:1], CreatedBy: "abir", CreatedAt: rig.h.clock()})
	opens("mia", http.StatusNotFound, "a source that still exists was unshared")
	if listed("mia") {
		t.Fatal("a chat with an unshared source is still on the reader's list")
	}
	opens("santosh", http.StatusOK, "the owner still views every source")
}

// A PURGED PROJECT'S CANVAS IS STILL ASKED, BY ITS OWN RECORD. Removing a
// project for good leaves each of its canvases its own record: its owner
// still opens it, can share it, make it private or move it. The project's
// owner and shares no longer reach it, and nothing else changes. A hosted chat
// that read it is closed to everyone that record does not let in: people who
// reached it only through the project, people who never had the project and
// were being refused already, and anyone the chat is shared with afterwards.
// An earlier build asked nothing of such a canvas, so an operator's cleanup
// opened the chat to every person it was shared with. Only a canvas whose
// record is gone stops being a reason to refuse.
func TestAPurgedProjectsCanvasIsStillAskedByItsOwnRecord(t *testing.T) {
	rig := newHostedRig(t)
	const source = "cv_0123456789abcdef01234567"
	abir := factory.WorkstreamOwner{Kind: "person", ID: "abir"}
	project := rig.wsOrg.create(t, "abir", api.WorkstreamNew{Name: "Checkout"})
	shares := []factory.Share{{Kind: "person", ID: "santosh", Role: "view"}}
	rig.do(t, "abir", http.MethodPut, "/v1/workstreams/"+project.ID+"/shares", -1, api.WorkstreamSharesPut{Shares: &shares}, http.StatusOK, nil)
	keep := func(private bool, own ...factory.Share) {
		t.Helper()
		keepCanvasRecord(t, rig, factory.OrgCanvas{ID: source, Workstream: project.ID, Owner: abir, Shares: own, Private: private, CreatedBy: "abir", CreatedAt: rig.h.clock()})
	}
	keep(false)
	// santosh's chat read the canvas, which he reaches through the project.
	// It is shared with mia, who never had the project.
	chat := rig.create(t, "santosh")
	if err := rig.st.KeepSessionCanvases(chat, []string{source}); err != nil {
		t.Fatal(err)
	}
	hostedGrant(t, rig, "santosh", chat, "mia", "view")
	opens := func(who string, want bool, why string) {
		t.Helper()
		w := rig.send(who, http.MethodGet, "/v1/hosted/sessions/"+chat, nil, nil)
		if got := w.Code == http.StatusOK; got != want {
			t.Fatalf("%s: %s opening the chat answered %d %s, want open %v", why, who, w.Code, w.Body, want)
		}
		listed := strings.Contains(rig.send(who, http.MethodGet, "/v1/hosted/sessions", nil, nil).Body.String(), chat)
		if listed != want {
			t.Fatalf("%s: the chat is on %s's list: %v, want %v", why, who, listed, want)
		}
	}
	opens("santosh", true, "the project is shared with the chat's owner")
	opens("mia", false, "the reader never had the project")

	rig.do(t, "owner", http.MethodDelete, "/v1/workstreams/"+project.ID+"?purge=1", -1, nil, http.StatusNoContent, nil)
	if c, found, err := rig.st.Canvas(source); err != nil || !found || c.Owner != abir {
		t.Fatalf("the purge is expected to leave the canvas its own record: %+v %v %v", c, found, err)
	}
	// The canvas is its record's owner's alone now.
	opens("mia", false, "the purge opened the chat to a reader who never had the project")
	opens("santosh", false, "the reader reached the canvas only through the project that is gone")
	// Its owner can still share the canvas itself, and that is what opens the chat.
	keep(false, factory.Share{Kind: "person", ID: "santosh", Role: "view"})
	opens("santosh", true, "the canvas's owner shared it again")
	opens("mia", false, "the canvas is not shared with this reader")
	// Shared after the purge: with the canvas's owner, who opens it, and with
	// someone the canvas's record does not let in.
	hostedGrant(t, rig, "santosh", chat, "abir", "view")
	hostedGrant(t, rig, "santosh", chat, "owner", "view")
	opens("abir", true, "the canvas's own record names this reader its owner")
	opens("owner", false, "the chat was shared after the purge with someone the canvas is not shared with")
	// Made private afterwards, it is its owner's alone again.
	keep(true, factory.Share{Kind: "person", ID: "santosh", Role: "view"})
	opens("santosh", false, "the canvas was made private")
	opens("mia", false, "the canvas was made private")
	opens("owner", false, "the canvas was made private")
	opens("abir", true, "a private canvas is still its owner's")

	// Only a canvas whose record is gone stops being a reason to refuse.
	if _, err := rig.st.EditCanvases(func(all factory.OrgCanvases) (bool, error) {
		delete(all, source)
		return true, nil
	}); err != nil {
		t.Fatal(err)
	}
	for _, who := range []string{"santosh", "mia", "abir", "owner"} {
		opens(who, true, "the canvas itself was deleted")
	}
}

// THE CANVAS INDEX IS READ ONCE FOR A REQUEST, HOWEVER MANY CHATS AND READERS
// IT ASKS ABOUT. The index is one document that holds every canvas of the
// organization, and the source rule read and decoded it once for every source
// of every chat: a project's chat list paid that for each chat filed there,
// the chat list for each row, and a share with the whole organization for each
// member, inside the request that made the grant. Each of them now reads the
// index once.
func TestTheCanvasSourceRuleReadsTheCanvasIndexOnceForARequest(t *testing.T) {
	rig := newHostedRig(t)
	const chats, sources = 4, 5
	shared := []factory.Share{{Kind: "person", ID: "mia", Role: "view"}, {Kind: "person", ID: "santosh", Role: "view"}}
	holder := rig.wsOrg.create(t, "abir", api.WorkstreamNew{Name: "Sprites"})
	rig.do(t, "abir", http.MethodPut, "/v1/workstreams/"+holder.ID+"/shares", -1, api.WorkstreamSharesPut{Shares: &shared}, http.StatusOK, nil)
	var ids []string
	for i := range sources {
		c := factory.OrgCanvas{ID: fmt.Sprintf("cv_%024x", i+1), Owner: factory.WorkstreamOwner{Kind: "person", ID: "abir"}, Shares: shared, CreatedBy: "abir", CreatedAt: rig.h.clock()}
		if i%2 == 1 {
			// Some sources are reached through a project, whose record is read too.
			c.Workstream, c.Shares = holder.ID, nil
		}
		keepCanvasRecord(t, rig, c)
		ids = append(ids, c.ID)
	}
	project := rig.wsOrg.create(t, "abir", api.WorkstreamNew{Name: "Checkout"})
	rig.do(t, "abir", http.MethodPut, "/v1/workstreams/"+project.ID+"/shares", -1, api.WorkstreamSharesPut{Shares: &shared}, http.StatusOK, nil)
	var filed []string
	for range chats {
		chat := rig.create(t, "abir")
		rig.do(t, "abir", http.MethodPost, hostedSessionsPath+"/"+chat+"/project", -1, map[string]string{"project": project.ID}, http.StatusOK, nil)
		if err := rig.st.KeepSessionCanvases(chat, ids); err != nil {
			t.Fatal(err)
		}
		hostedGrant(t, rig, "abir", chat, "mia", "view")
		filed = append(filed, chat)
	}
	// reads counts the index reads one request makes, and answers its body.
	reads := func(who, method, path string, body any, status int) (int, string) {
		t.Helper()
		var n atomic.Int64
		stop := store.Observe(func(op string) {
			if op == "Canvases" {
				n.Add(1)
			}
		})
		defer stop()
		w := rig.send(who, method, path, body, nil)
		if w.Code != status {
			t.Fatalf("%s %s %s: %d %s, want %d", who, method, path, w.Code, w.Body, status)
		}
		return int(n.Load()), w.Body.String()
	}
	every := func(body, what string) {
		t.Helper()
		for _, chat := range filed {
			if !strings.Contains(body, chat) {
				t.Fatalf("%s leaves out a chat whose sources the reader may all view: %s", what, body)
			}
		}
	}

	n, body := reads("mia", http.MethodGet, "/v1/workstreams/"+project.ID+"/chats", nil, http.StatusOK)
	every(body, "the project's chat list")
	if n != 1 {
		t.Fatalf("the project's chat list read the canvas index %d times for %d chats of %d sources, want once", n, chats, sources)
	}
	n, body = reads("mia", http.MethodGet, "/v1/hosted/sessions", nil, http.StatusOK)
	every(body, "the chat list")
	if n != 1 {
		t.Fatalf("the chat list read the canvas index %d times for %d chats of %d sources, want once", n, chats, sources)
	}
	// A share with the whole organization asks the rule of every member: the
	// index is read once to find the chat for whoever shares it (the resource
	// routes ask the rule too) and once for the notice, whoever it goes to.
	n, _ = reads("abir", http.MethodPost, "/v1/resources/session/"+filed[0]+"/grants", api.GrantNew{Subject: acl.Subject{Kind: "org", ID: "*"}, Role: "view"}, http.StatusCreated)
	if n != 2 {
		t.Fatalf("sharing a chat with the organization read the canvas index %d times, want twice", n)
	}
	if n, body = reads("santosh", http.MethodGet, "/v1/profile/activity", nil, http.StatusOK); !strings.Contains(body, filed[0]) || !strings.Contains(body, "shared with you") {
		t.Fatalf("a member who views every source was not told of the share: %s", body)
	} else if n > 1 {
		t.Fatalf("the activity history read the canvas index %d times, want once at most", n)
	}
	// A chat that read no canvas costs no read of the index at all.
	plain := rig.create(t, "santosh")
	if n, _ = reads("santosh", http.MethodGet, "/v1/hosted/sessions/"+plain, nil, http.StatusOK); n != 0 {
		t.Fatalf("opening a chat with no canvas source read the canvas index %d times", n)
	}
	// The rule itself is unchanged: a reader who loses one source loses every chat that read it.
	keepCanvasRecord(t, rig, factory.OrgCanvas{ID: ids[0], Owner: factory.WorkstreamOwner{Kind: "person", ID: "abir"}, Shares: shared[1:], CreatedBy: "abir", CreatedAt: rig.h.clock()})
	if _, body = reads("mia", http.MethodGet, "/v1/workstreams/"+project.ID+"/chats", nil, http.StatusOK); strings.Contains(body, filed[0]) || strings.Contains(body, filed[chats-1]) {
		t.Fatalf("the project's chat list names a chat whose source mia may not view: %s", body)
	}
	if _, body = reads("mia", http.MethodGet, "/v1/hosted/sessions", nil, http.StatusOK); strings.Contains(body, filed[0]) || strings.Contains(body, filed[chats-1]) {
		t.Fatalf("the chat list names a chat whose source mia may not view: %s", body)
	}
}

// A SESSION'S CANVAS SEARCH IS BOUNDED AND HOLDS NO LOCK. Each canvas looked at
// is one call to canvas-core, so a query that matches nothing used to walk
// every canvas in the organization, all of it under the chats' registry lock:
// a delete waiting for that lock then held every other hosted list, read and
// wire open behind it. The search looks at hostedCanvasSearchVisits canvases
// at most and says "more", and the lock is free while it runs.
func TestAHostedCanvasSearchIsBoundedAndHoldsNoRegistryLock(t *testing.T) {
	rig := newHostedRig(t)
	canvas := newScriptedCanvas(t, rig.st.CanvasRoot(), map[string]string{"summary": `{"title":"Launch cards","outline":[]}`})
	rig.cfg.Canvas = canvas.side
	rig.configure(t, func(*HostedConfig) {})
	const extra = 30
	if _, err := rig.st.EditCanvases(func(all factory.OrgCanvases) (bool, error) {
		for i := range hostedCanvasSearchVisits + extra {
			id := fmt.Sprintf("cv_%024x", i+1)
			all[id] = factory.OrgCanvas{ID: id, Owner: factory.WorkstreamOwner{Kind: "person", ID: "santosh"}, CreatedBy: "santosh", CreatedAt: rig.h.clock().Add(time.Duration(i) * time.Second)}
		}
		return true, nil
	}); err != nil {
		t.Fatal(err)
	}
	chat := rig.create(t, "santosh")
	token, err := rig.h.config.Hosted.state.bearers.mint(chat, "santosh", rig.h.clock())
	if err != nil {
		t.Fatal(err)
	}
	search := func(query string) (int, struct {
		Canvases []hostedCanvasSummary
		More     bool
	}) {
		var out struct {
			Canvases []hostedCanvasSummary
			More     bool
		}
		w := rig.send("", http.MethodGet, hostedCanvasPath+"?query="+query, nil, map[string]string{"Authorization": "Bearer " + token})
		if w.Code == http.StatusOK {
			if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
				t.Fatal(err)
			}
		}
		return w.Code, out
	}

	// A query that matches nothing stops at the bound and says there is more.
	code, out := search("nothing-is-named-this")
	if code != http.StatusOK || len(out.Canvases) != 0 || !out.More {
		t.Fatalf("an unmatched search = %d %+v, want no canvases and more", code, out)
	}
	if n := len(canvas.asked("summary")); n != hostedCanvasSearchVisits {
		t.Fatalf("an unmatched search asked canvas-core %d times, want %d", n, hostedCanvasSearchVisits)
	}
	// A search that fills its answer first is not cut short by the bound.
	if code, out = search("launch"); code != http.StatusOK || len(out.Canvases) != hostedCanvasSearchLimit || out.More {
		t.Fatalf("a matched search = %d, %d canvases, more %v", code, len(out.Canvases), out.More)
	}

	// While canvas-core is answering, the registry lock is free for a delete.
	before := len(canvas.asked("summary"))
	release := canvas.hold()
	defer release()
	done := make(chan int, 1)
	go func() {
		code, _ := search("launch")
		done <- code
	}()
	deadline := time.Now().Add(20 * time.Second)
	for len(canvas.asked("summary")) == before {
		if time.Now().After(deadline) {
			t.Fatal("the search never reached canvas-core")
		}
		time.Sleep(10 * time.Millisecond)
	}
	registry := &rig.h.config.Hosted.state.registry
	if !registry.TryLock() {
		t.Fatal("the chats' registry lock is held while a search waits for canvas-core")
	}
	registry.Unlock()
	release()
	if code := <-done; code != http.StatusOK {
		t.Fatalf("the held search answered %d", code)
	}
}

// THE CANVAS-SOURCE RULE HOLDS ON EVERY DOOR THAT NAMES A CHAT. A reader who
// may not view a canvas the chat read is told "There is no such chat" by the
// chat's own list, read and wire. The project the chat is filed in listed it
// anyway, with its title, the project read answered for it, and the share
// wrote "shared with you" into the reader's history for a source that would
// not open. All of them now ask the same question.
func TestACanvasSourceIsAskedOnEveryDoorThatNamesAHostedChat(t *testing.T) {
	rig := newHostedRig(t)
	const source = "cv_0123456789abcdef01234567"
	keep := func(shares ...factory.Share) {
		t.Helper()
		keepCanvasRecord(t, rig, factory.OrgCanvas{ID: source, Owner: factory.WorkstreamOwner{Kind: "person", ID: "abir"}, Shares: shares, CreatedBy: "abir", CreatedAt: rig.h.clock()})
	}
	keep()
	project := rig.wsOrg.create(t, "abir", api.WorkstreamNew{Name: "Checkout"})
	shares := []factory.Share{{Kind: "person", ID: "mia", Role: "view"}}
	rig.do(t, "abir", http.MethodPut, "/v1/workstreams/"+project.ID+"/shares", -1, api.WorkstreamSharesPut{Shares: &shares}, http.StatusOK, nil)
	chat := rig.create(t, "abir")
	rig.host.setTitle(chat, "Fix the cart total")
	filePath := hostedSessionsPath + "/" + chat + "/project"
	rig.do(t, "abir", http.MethodPost, filePath, -1, map[string]string{"project": project.ID}, http.StatusOK, nil)
	// The chat read abir's canvas, which mia may not view, and is then shared with her.
	if err := rig.st.KeepSessionCanvases(chat, []string{source}); err != nil {
		t.Fatal(err)
	}
	hostedGrant(t, rig, "abir", chat, "mia", "view")

	coding := func(who string) string {
		t.Helper()
		w := rig.send(who, http.MethodGet, "/v1/workstreams/"+project.ID+"/chats", nil, nil)
		if w.Code != http.StatusOK {
			t.Fatalf("%s reading the project's chats: %d %s", who, w.Code, w.Body)
		}
		var out struct {
			Coding json.RawMessage `json:"coding"`
		}
		_ = json.Unmarshal(w.Body.Bytes(), &out)
		return string(out.Coding)
	}
	history := func(who string) string {
		t.Helper()
		w := rig.send(who, http.MethodGet, "/v1/profile/activity", nil, nil)
		if w.Code != http.StatusOK {
			t.Fatalf("%s reading the history: %d %s", who, w.Code, w.Body)
		}
		return w.Body.String()
	}
	if rows := coding("abir"); !strings.Contains(rows, chat) || !strings.Contains(rows, "Fix the cart total") {
		t.Fatalf("the owner's project list = %s", rows)
	}
	if rows := coding("mia"); strings.Contains(rows, chat) || strings.Contains(rows, "Fix the cart total") {
		t.Fatalf("the project lists a chat whose source mia may not view: %s", rows)
	}
	if w := rig.send("mia", http.MethodGet, filePath, nil, nil); w.Code != http.StatusNotFound || w.Body.String() != hostNoSuchChat {
		t.Fatalf("the project read of a chat mia cannot open = %d %s", w.Code, w.Body)
	}
	if told := history("mia"); strings.Contains(told, chat) || strings.Contains(told, "shared with you") {
		t.Fatalf("mia was told of a chat she cannot open: %s", told)
	}

	// Once the source is shared with her, every door opens, and a new share is told.
	keep(factory.Share{Kind: "person", ID: "mia", Role: "view"})
	if rows := coding("mia"); !strings.Contains(rows, chat) || !strings.Contains(rows, "Fix the cart total") {
		t.Fatalf("with the source shared, mia's project list = %s", rows)
	}
	if w := rig.send("mia", http.MethodGet, filePath, nil, nil); w.Code != http.StatusOK {
		t.Fatalf("with the source shared, the project read = %d %s", w.Code, w.Body)
	}
	other := rig.create(t, "abir")
	if err := rig.st.KeepSessionCanvases(other, []string{source}); err != nil {
		t.Fatal(err)
	}
	hostedGrant(t, rig, "abir", other, "mia", "view")
	if told := history("mia"); !strings.Contains(told, other) || !strings.Contains(told, "shared with you") {
		t.Fatalf("mia was not told of a chat she can open: %s", told)
	}
	// The source is taken away again: the notice she holds names nothing.
	keep()
	if told := history("mia"); strings.Contains(told, "shared with you") || strings.Contains(told, `"kind":"chat"`) || strings.Contains(told, other) || !strings.Contains(told, "Source unavailable") {
		t.Fatalf("a notice kept naming a chat mia can no longer open: %s", told)
	}
}

// THE RESOURCE ROUTES FOLLOW THE CANVAS-SOURCE RULE TOO. A chat that read a
// canvas its reader may not view is "no such chat" on its own list, read and
// wire, but the routes that speak of it as a resource still answered for it:
// its owner, the project it is filed in, the reader's role, its grants, and a
// row in the resource list. They now answer what they answer for a resource
// that is not there.
func TestTheResourceRoutesFollowTheCanvasSourceRule(t *testing.T) {
	rig := newHostedRig(t)
	const source = "cv_0123456789abcdef01234567"
	keep := func(shares ...factory.Share) {
		t.Helper()
		keepCanvasRecord(t, rig, factory.OrgCanvas{ID: source, Owner: factory.WorkstreamOwner{Kind: "person", ID: "abir"}, Shares: shares, CreatedBy: "abir", CreatedAt: rig.h.clock()})
	}
	keep()
	project := rig.wsOrg.create(t, "abir", api.WorkstreamNew{Name: "Checkout"})
	shares := []factory.Share{{Kind: "person", ID: "mia", Role: "view"}}
	rig.do(t, "abir", http.MethodPut, "/v1/workstreams/"+project.ID+"/shares", -1, api.WorkstreamSharesPut{Shares: &shares}, http.StatusOK, nil)
	chat := rig.create(t, "abir")
	rig.do(t, "abir", http.MethodPost, hostedSessionsPath+"/"+chat+"/project", -1, map[string]string{"project": project.ID}, http.StatusOK, nil)
	if err := rig.st.KeepSessionCanvases(chat, []string{source}); err != nil {
		t.Fatal(err)
	}
	hostedGrant(t, rig, "abir", chat, "mia", "view")
	// A chat with no canvas source, shared the same way, is the control.
	plain := rig.create(t, "abir")
	hostedGrant(t, rig, "abir", plain, "mia", "view")

	resource := "/v1/resources/session/" + chat
	reads := []string{resource, resource + "/grants", resource + "/people"}
	answers := func(who string, status int, why string) {
		t.Helper()
		for _, path := range reads {
			if w := rig.send(who, http.MethodGet, path, nil, nil); w.Code != status {
				t.Fatalf("%s: %s reading %s answered %d %s, want %d", why, who, path, w.Code, w.Body, status)
			} else if status == http.StatusNotFound && (strings.Contains(w.Body.String(), "abir") || strings.Contains(w.Body.String(), project.ID)) {
				t.Fatalf("%s: the refusal of %s names the chat's owner or project: %s", why, path, w.Body)
			}
		}
	}
	listed := func(who string) (hidden, control bool) {
		t.Helper()
		for _, path := range []string{"/v1/resources?kind=session", "/v1/resources"} {
			w := rig.send(who, http.MethodGet, path, nil, nil)
			if w.Code != http.StatusOK {
				t.Fatalf("%s listing %s: %d %s", who, path, w.Code, w.Body)
			}
			if !strings.Contains(w.Body.String(), plain) {
				t.Fatalf("%s lists no row for a chat %s may open: %s", path, who, w.Body)
			}
			if strings.Contains(w.Body.String(), chat) {
				hidden = true
			}
		}
		return hidden, true
	}
	if w := rig.send("mia", http.MethodGet, hostedSessionsPath+"/"+chat, nil, nil); w.Code != http.StatusNotFound {
		t.Fatalf("the chat's own read answers mia %d, want 404", w.Code)
	}
	answers("mia", http.StatusNotFound, "mia may not view a canvas the chat read")
	if named, _ := listed("mia"); named {
		t.Fatal("the resource list names a chat whose source mia may not view")
	}
	// She cannot act on it as a resource either.
	if w := rig.send("mia", http.MethodPost, resource+"/grants", personGrant("santosh", "view"), nil); w.Code != http.StatusNotFound {
		t.Fatalf("mia granting on a chat she cannot open answered %d %s, want 404", w.Code, w.Body)
	}
	// The owner, who views the source, is answered as before.
	answers("abir", http.StatusOK, "the owner views the source")
	if named, _ := listed("abir"); !named {
		t.Fatal("the resource list leaves out the owner's own chat")
	}
	// The control chat is untouched for the reader.
	if w := rig.send("mia", http.MethodGet, "/v1/resources/session/"+plain, nil, nil); w.Code != http.StatusOK {
		t.Fatalf("a chat with no canvas source answered mia %d %s", w.Code, w.Body)
	}
	// With the source shared, every route answers her.
	keep(factory.Share{Kind: "person", ID: "mia", Role: "view"})
	answers("mia", http.StatusOK, "the source is shared with mia")
	if named, _ := listed("mia"); !named {
		t.Fatal("with the source shared, the resource list leaves the chat out")
	}
}

// A RESTRICTED CANVAS A SEARCH NAMES IS A SOURCE; A CANVAS THE SESSION READ
// IS TOO. A search's answer goes into the model's conversation and stays in
// the transcript, so a title answered to a chat must not reach a reader who
// joins later without that canvas. A search used to record nothing, and a
// later reader opened the chat with the restricted titles in it. Every canvas
// a search names is now a source; the tests after this one cover canvases
// every member could view when they were found.
func TestAHostedCanvasSearchRecordsTheRestrictedCanvasesItNames(t *testing.T) {
	rig := newHostedRig(t)
	canvas := newScriptedCanvasCases(t, rig.st.CanvasRoot(), []scriptedCase{
		{[]string{`"cmd":"summary"`}, `{"title":"Launch cards","outline":[]}`},
		{[]string{`"cmd":"viewer_snapshot"`}, `{"nodes":[]}`},
		{[]string{`"cmd":"assets"`}, `[]`},
	})
	rig.cfg.Canvas = canvas.side
	rig.configure(t, func(*HostedConfig) {})
	const first, second = "cv_0123456789ab", "cv_cdef01234567"
	for _, id := range []string{first, second} {
		keepCanvasRecord(t, rig, factory.OrgCanvas{ID: id, Owner: factory.WorkstreamOwner{Kind: "person", ID: "abir"},
			Shares: []factory.Share{{Kind: "person", ID: "santosh", Role: "view"}}, CreatedBy: "abir", CreatedAt: rig.h.clock()})
	}
	ask := func(chat, query string, status int) string {
		t.Helper()
		token, err := rig.h.config.Hosted.state.bearers.mint(chat, "santosh", rig.h.clock())
		if err != nil {
			t.Fatal(err)
		}
		w := rig.send("", http.MethodGet, hostedCanvasPath+query, nil, map[string]string{"Authorization": "Bearer " + token})
		if w.Code != status {
			t.Fatalf("canvas request %s: %d %s, want %d", query, w.Code, w.Body, status)
		}
		return w.Body.String()
	}
	sources := func(chat string) []string {
		t.Helper()
		ids, err := rig.st.SessionCanvases(chat)
		if err != nil {
			t.Fatal(err)
		}
		slices.Sort(ids)
		return ids
	}
	opens := func(who, chat string) int {
		t.Helper()
		return rig.send(who, http.MethodGet, "/v1/hosted/sessions/"+chat, nil, nil).Code
	}

	// A chat that only searched: both titles are answered, and both are sources.
	searched := rig.create(t, "santosh")
	if body := ask(searched, "?query=launch", http.StatusOK); !strings.Contains(body, first) || !strings.Contains(body, second) {
		t.Fatalf("the search = %s, want both canvases", body)
	}
	if got := sources(searched); !slices.Equal(got, []string{first, second}) {
		t.Fatalf("a search of restricted canvases recorded %v as the chat's sources, want both", got)
	}
	if n := len(canvas.asked("viewer_snapshot")) + len(canvas.asked("assets")); n != 0 {
		t.Fatalf("a search opened a canvas %d times; it reads titles only", n)
	}
	// Shared with mia, who may view neither canvas, it stays closed to her.
	hostedGrant(t, rig, "santosh", searched, "mia", "view")
	if code := opens("mia", searched); code != http.StatusNotFound {
		t.Fatalf("a chat that found canvases mia may not view answered her %d, want 404", code)
	}
	if code := opens("santosh", searched); code != http.StatusOK {
		t.Fatalf("the owner, who views both canvases, was answered %d", code)
	}

	// A chat that read one canvas has that canvas as its source, and no other.
	read := rig.create(t, "santosh")
	ask(read, "?id="+first, http.StatusOK)
	if got := sources(read); !slices.Equal(got, []string{first}) {
		t.Fatalf("after reading one canvas the chat's sources = %v, want only %s", got, first)
	}
	hostedGrant(t, rig, "santosh", read, "mia", "view")
	if code := opens("mia", read); code != http.StatusNotFound {
		t.Fatalf("a chat that read a canvas mia may not view answered her %d, want 404", code)
	}
	// With that reader in the session, the canvas is no longer everyone's to read or to find.
	ask(read, "?id="+first, http.StatusNotFound)
	if body := ask(read, "?query=launch", http.StatusOK); strings.Contains(body, first) || strings.Contains(body, second) {
		t.Fatalf("a search answered a canvas not everyone in the session may view: %s", body)
	}
}

// orgOpenSearchScene is a canvas that every member may view only through a
// grant to the organization that can end, a chat that found it by search, and
// the doors a reader reads that chat by.
type orgOpenSearchScene struct {
	rig    *hostedRig
	source string
	chat   string
	plain  string
}

// newOrgOpenSearchScene scripts canvas-core to answer one canvas, titled
// title, with one frame named "Who goes", and keeps the canvas's record. The
// operator's account owns the canvas, so it can be invited to the chat as a
// reader who keeps it; abir is an ordinary member who can be invited as one who
// does not. The record shares the canvas with santosh, the chat's owner, so he
// keeps it whatever happens to the organization's grant. santosh's chat is shared with mia, who reaches the
// canvas only through that grant. A second chat of his, which reads no canvas,
// is the control: shared with the same people, it says they are allowed the
// chat itself.
func newOrgOpenSearchScene(t *testing.T, title string, record func(*hostedRig, factory.OrgCanvas) factory.OrgCanvas) *orgOpenSearchScene {
	t.Helper()
	rig := newHostedRig(t)
	canvas := newScriptedCanvas(t, rig.st.CanvasRoot(), map[string]string{
		"summary": `{"title":"` + title + `","outline":[{"id":"f1","name":"Who goes","kind":"frame"}]}`,
	})
	rig.cfg.Canvas = canvas.side
	rig.configure(t, func(*HostedConfig) {})
	sc := &orgOpenSearchScene{rig: rig, source: "cv_0123456789ab"}
	c := factory.OrgCanvas{ID: sc.source, Owner: factory.WorkstreamOwner{Kind: "person", ID: "owner"},
		Shares: []factory.Share{{Kind: "person", ID: "santosh", Role: "view"}}, CreatedBy: "owner", CreatedAt: rig.h.clock()}
	keepCanvasRecord(t, rig, record(rig, c))
	sc.chat = rig.create(t, "santosh")
	hostedGrant(t, rig, "santosh", sc.chat, "mia", "view")
	sc.plain = rig.create(t, "santosh")
	hostedGrant(t, rig, "santosh", sc.plain, "mia", "view")
	return sc
}

// viewsCanvas is whether who may view the source on the canvas's own route.
func (sc *orgOpenSearchScene) viewsCanvas(t *testing.T, who string) bool {
	t.Helper()
	return sc.rig.send(who, http.MethodGet, "/v1/resources/canvas/"+sc.source, nil, nil).Code == http.StatusOK
}

// search asks for query as the chat's model does and answers the body.
func (sc *orgOpenSearchScene) search(t *testing.T, query string) string {
	t.Helper()
	token, err := sc.rig.h.config.Hosted.state.bearers.mint(sc.chat, "santosh", sc.rig.h.clock())
	if err != nil {
		t.Fatal(err)
	}
	w := sc.rig.send("", http.MethodGet, hostedCanvasPath+"?query="+query, nil, map[string]string{"Authorization": "Bearer " + token})
	if w.Code != http.StatusOK {
		t.Fatalf("the search for %q: %d %s", query, w.Code, w.Body)
	}
	return w.Body.String()
}

// sources is the chat's recorded canvas sources.
func (sc *orgOpenSearchScene) sources(t *testing.T) []string {
	t.Helper()
	ids, err := sc.rig.st.SessionCanvases(sc.chat)
	if err != nil {
		t.Fatal(err)
	}
	return ids
}

// reads is whether who reaches chat on each door that carries what it holds:
// its read, the wire that carries its transcript, and the chat list. Every door
// must agree.
func (sc *orgOpenSearchScene) reads(t *testing.T, who, chat, title, why string) bool {
	t.Helper()
	read := sc.rig.send(who, http.MethodGet, hostedSessionsPath+"/"+chat, nil, nil)
	wire := sc.rig.send(who, http.MethodGet, hostedSessionsPath+"/"+chat+"/wire", nil, nil)
	list := sc.rig.send(who, http.MethodGet, hostedSessionsPath, nil, nil)
	opened := read.Code == http.StatusOK
	listed := strings.Contains(list.Body.String(), chat)
	// The wire is no WebSocket here: a reader it lets through is told to
	// upgrade, a reader it refuses is told there is no such chat.
	wired := wire.Body.String() != hostNoSuchChat
	if opened != listed || opened != wired {
		t.Fatalf("%s: the doors disagree for %s: read %d %s, wire %d %s, listed %v", why, who, read.Code, read.Body, wire.Code, wire.Body, listed)
	}
	if !opened && (strings.Contains(read.Body.String(), title) || strings.Contains(wire.Body.String(), title)) {
		t.Fatalf("%s: a refusal to %s names the title: %s %s", why, who, read.Body, wire.Body)
	}
	return opened
}

// A SEARCH RESULT FROM A TEMPORARY ORGANIZATION GRANT IS PROTECTED WHEN THE
// GRANT ENDS. The canvas was open to every member, through a grant to the
// organization on the canvas itself that had an end, when the chat's model
// found it by a frame's name. The title stays in the transcript after the
// grant lapses. A search used to record nothing for a canvas every member
// could view at that moment, so after the lapse the chat still opened, title
// and all, to a reader who had lost the canvas and to anyone it was shared
// with afterwards. Every canvas a search names is now a source.
func TestASearchResultFromATemporaryOrgGrantIsProtectedWhenTheGrantEnds(t *testing.T) {
	const title = "Payroll cuts"
	var ends time.Time
	sc := newOrgOpenSearchScene(t, title, func(rig *hostedRig, c factory.OrgCanvas) factory.OrgCanvas {
		keepCanvasRecord(t, rig, c)
		ends = rig.now.Add(2 * time.Minute)
		rig.do(t, "owner", http.MethodPost, "/v1/resources/canvas/"+c.ID+"/grants", -1,
			api.GrantNew{Subject: acl.Subject{Kind: "org", ID: "*"}, Role: "view", ExpiresAt: &ends}, http.StatusCreated, nil)
		return c
	})
	rig := sc.rig
	if !sc.viewsCanvas(t, "mia") || !sc.viewsCanvas(t, "abir") {
		t.Fatal("the scene needs the canvas open to every member while the grant lasts")
	}

	// While the grant lasts, the search finds the canvas by a frame's name.
	if body := sc.search(t, "who+goes"); !strings.Contains(body, sc.source) || !strings.Contains(body, title) {
		t.Fatalf("the search while the grant lasts = %s, want the canvas", body)
	}
	if got := sc.sources(t); len(got) != 1 || got[0] != sc.source {
		t.Fatalf("a search of a canvas open through a grant that ends recorded %v, want %s", got, sc.source)
	}
	if !sc.reads(t, "mia", sc.chat, title, "the grant lasts") {
		t.Fatal("mia, who views the canvas through the grant, cannot read the chat while it lasts")
	}

	// The grant lapses.
	rig.now = ends.Add(time.Minute)
	if err := rig.h.sweepGrants(rig.now); err != nil {
		t.Fatal(err)
	}
	if sc.viewsCanvas(t, "mia") || sc.viewsCanvas(t, "abir") || !sc.viewsCanvas(t, "santosh") {
		t.Fatal("the scene needs the canvas closed to mia and abir, and still open to santosh, after the lapse")
	}
	// mia, already in the chat, is still allowed the chat but no longer its source.
	if !sc.reads(t, "mia", sc.plain, title, "control") {
		t.Fatal("mia lost the chat that read no canvas")
	}
	if sc.reads(t, "mia", sc.chat, title, "the grant lapsed") {
		t.Fatal("the chat that found the canvas still opens to mia after the grant that let her view it lapsed")
	}
	// Someone the chat is shared with after the lapse, who never had the canvas but its grant.
	hostedGrant(t, rig, "santosh", sc.chat, "abir", "view")
	hostedGrant(t, rig, "santosh", sc.plain, "abir", "view")
	if !sc.reads(t, "abir", sc.plain, title, "control") {
		t.Fatal("the later reader is not allowed the chat that read no canvas")
	}
	if sc.reads(t, "abir", sc.chat, title, "shared after the lapse") {
		t.Fatal("the chat that found the canvas opens to a reader it was shared with after the grant lapsed")
	}
	// Whoever keeps the canvas keeps the chat: santosh, who owns it, and the
	// canvas's owner, invited afterwards.
	if !sc.reads(t, "santosh", sc.chat, title, "the owner keeps the canvas") {
		t.Fatal("the chat's owner, who keeps the canvas, lost the chat")
	}
	hostedGrant(t, rig, "santosh", sc.chat, "owner", "view")
	if !sc.reads(t, "owner", sc.chat, title, "a later reader who views the canvas") {
		t.Fatal("a reader invited after the lapse who views the canvas cannot read the chat")
	}
}

// A SEARCH RESULT FROM A PROJECT'S ORGANIZATION GRANT IS PROTECTED WHEN THE
// GRANT IS REMOVED. The canvas sits in a project that was shared with the
// organization when the chat's model found it by title. The grant is then
// removed from the project. A search used to record nothing for a canvas
// every member could view through its project, so the chat kept its title open
// to a reader who had lost the canvas, on a wire already open as well, and to
// anyone it was shared with afterwards.
func TestASearchResultFromAProjectsOrgGrantIsProtectedWhenTheGrantIsRemoved(t *testing.T) {
	const title = "Launch cards"
	var project string
	var grant acl.Grant
	sc := newOrgOpenSearchScene(t, title, func(rig *hostedRig, c factory.OrgCanvas) factory.OrgCanvas {
		ws := rig.wsOrg.create(t, "owner", api.WorkstreamNew{Name: "Launch"})
		project = ws.ID
		// santosh keeps the project, and so its canvases, by a share of his own.
		shares := c.Shares
		rig.do(t, "owner", http.MethodPut, "/v1/workstreams/"+project+"/shares", -1, api.WorkstreamSharesPut{Shares: &shares}, http.StatusOK, nil)
		rig.do(t, "owner", http.MethodPost, "/v1/resources/workstream/"+project+"/grants", -1,
			api.GrantNew{Subject: acl.Subject{Kind: "org", ID: "*"}, Role: "view"}, http.StatusCreated, &grant)
		c.Workstream, c.Shares = project, nil
		return c
	})
	rig := sc.rig
	if !sc.viewsCanvas(t, "mia") || !sc.viewsCanvas(t, "abir") {
		t.Fatal("the scene needs the canvas open to every member through its project")
	}

	// While the project is shared with the organization, the search finds the canvas by title.
	if body := sc.search(t, "launch"); !strings.Contains(body, sc.source) || !strings.Contains(body, title) {
		t.Fatalf("the search while the project's grant stands = %s, want the canvas", body)
	}
	if got := sc.sources(t); len(got) != 1 || got[0] != sc.source {
		t.Fatalf("a search of a canvas open through its project recorded %v, want %s", got, sc.source)
	}
	if !sc.reads(t, "mia", sc.chat, title, "the project's grant stands") {
		t.Fatal("mia, who views the canvas through its project, cannot read the chat")
	}
	// mia watches the chat on the wire.
	opened := recordGuestHostWires(rig)
	srv := httptest.NewServer(rig.h)
	defer srv.Close()
	client, host := guestConnect(t, srv, opened, rig.tokens["mia"], sc.chat)

	// The grant is removed from the project.
	rig.do(t, "owner", http.MethodDelete, "/v1/resources/workstream/"+project+"/grants/"+grant.ID, -1, nil, http.StatusNoContent, nil)
	if sc.viewsCanvas(t, "mia") || sc.viewsCanvas(t, "abir") || !sc.viewsCanvas(t, "santosh") {
		t.Fatal("the scene needs the canvas closed to mia and abir, and still open to santosh, after the removal")
	}
	// mia's open wire is closed, and the chat is no chat to her.
	guestAccessRemoved(t, client, host)
	if !sc.reads(t, "mia", sc.plain, title, "control") {
		t.Fatal("mia lost the chat that read no canvas")
	}
	if sc.reads(t, "mia", sc.chat, title, "the project's grant was removed") {
		t.Fatal("the chat that found the canvas still opens to mia after the project's grant was removed")
	}
	// Someone the chat is shared with after the removal.
	hostedGrant(t, rig, "santosh", sc.chat, "abir", "view")
	hostedGrant(t, rig, "santosh", sc.plain, "abir", "view")
	if !sc.reads(t, "abir", sc.plain, title, "control") {
		t.Fatal("the later reader is not allowed the chat that read no canvas")
	}
	if sc.reads(t, "abir", sc.chat, title, "shared after the removal") {
		t.Fatal("the chat that found the canvas opens to a reader it was shared with after the project's grant was removed")
	}
	// Whoever keeps the canvas keeps the chat.
	if !sc.reads(t, "santosh", sc.chat, title, "the owner keeps the canvas") {
		t.Fatal("the chat's owner, who keeps the canvas through the project, lost the chat")
	}
	hostedGrant(t, rig, "santosh", sc.chat, "owner", "view")
	if !sc.reads(t, "owner", sc.chat, title, "a later reader who views the canvas") {
		t.Fatal("a reader invited after the removal who views the canvas cannot read the chat")
	}
}

// orgGrantPausedSearch is the scene of a canvas open to every member through a
// grant to the organization on the canvas itself, found by a search that is
// paused just before its last access check. During the pause change runs, as
// the canvas's owner, with the organization's grant's id; the search then goes
// on and its status and body are answered.
func orgGrantPausedSearch(t *testing.T, title string, change func(sc *orgOpenSearchScene, grant string)) (*orgOpenSearchScene, string, int, string) {
	t.Helper()
	var grant acl.Grant
	sc := newOrgOpenSearchScene(t, title, func(rig *hostedRig, c factory.OrgCanvas) factory.OrgCanvas {
		keepCanvasRecord(t, rig, c)
		rig.do(t, "owner", http.MethodPost, "/v1/resources/canvas/"+c.ID+"/grants", -1,
			api.GrantNew{Subject: acl.Subject{Kind: "org", ID: "*"}, Role: "view"}, http.StatusCreated, &grant)
		return c
	})
	rig := sc.rig
	if !sc.viewsCanvas(t, "mia") || !sc.reads(t, "mia", sc.chat, title, "before the search") {
		t.Fatal("the scene needs the canvas and the chat open to mia before the search")
	}
	paused, resume := make(chan struct{}), make(chan struct{})
	var once atomic.Bool
	rig.h.config.Hosted.state.beforeCanvasSources = func() {
		if once.CompareAndSwap(false, true) {
			close(paused)
			<-resume
		}
	}
	token, err := rig.h.config.Hosted.state.bearers.mint(sc.chat, "santosh", rig.h.clock())
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan *httptest.ResponseRecorder, 1)
	go func() {
		done <- rig.send("", http.MethodGet, hostedCanvasPath+"?query=who+goes", nil, map[string]string{"Authorization": "Bearer " + token})
	}()
	select {
	case <-paused:
	case w := <-done:
		t.Fatalf("the search ended before its last access check: %d %s", w.Code, w.Body)
	case <-time.After(30 * time.Second):
		t.Fatal("the search never reached its last access check")
	}
	change(sc, grant.ID)
	close(resume)
	select {
	case w := <-done:
		return sc, grant.ID, w.Code, w.Body.String()
	case <-time.After(30 * time.Second):
		t.Fatal("the search did not finish after it was let go")
	}
	return nil, "", 0, ""
}

// A REFUSED SEARCH LEAVES THE CHAT'S READERS AS THEY WERE. The canvas was open
// to every member through the organization's grant when the search began, and
// the grant was removed while canvas-core was being asked about it. The
// search is refused and answers nothing. It used to record the canvas as the
// chat's source before its last check all the same, so a chat the canvas
// never reached closed to mia, who had read it until then. Nothing is
// recorded now, and mia still reads the chat.
func TestARefusedSearchLeavesTheChatsReadersAsTheyWere(t *testing.T) {
	const title = "Payroll cuts"
	sc, _, code, body := orgGrantPausedSearch(t, title, func(sc *orgOpenSearchScene, grant string) {
		sc.rig.do(t, "owner", http.MethodDelete, "/v1/resources/canvas/"+sc.source+"/grants/"+grant, -1, nil, http.StatusNoContent, nil)
		if sc.viewsCanvas(t, "mia") {
			t.Fatal("the scene needs the canvas closed to mia once the grant is removed")
		}
	})
	if code != http.StatusNotFound || strings.Contains(body, title) || strings.Contains(body, sc.source) {
		t.Fatalf("a search whose canvas closed to a reader during it = %d %s, want a refusal that names nothing", code, body)
	}
	if got := sc.sources(t); len(got) != 0 {
		t.Fatalf("a refused search recorded %v as the chat's sources, want none", got)
	}
	if !sc.reads(t, "mia", sc.chat, title, "the search was refused") {
		t.Fatal("a refused search closed the chat to mia, who read it before and was given nothing new")
	}
	if !sc.reads(t, "santosh", sc.chat, title, "the owner") {
		t.Fatal("the chat's owner lost the chat after a refused search")
	}
}

// A SEARCH ANSWERED AFTER A SHARE CHANGED DURING IT IS STILL PROTECTED. The
// canvas's sharing changed while canvas-core was being asked about it, in a
// way that left every reader of the chat able to view it, so the search is
// answered. Its canvas is a source from before the answer, and when the
// organization's grant is removed afterwards the chat closes to mia with it.
func TestASearchAnsweredAfterAShareChangedDuringItIsStillProtected(t *testing.T) {
	const title = "Payroll cuts"
	sc, grant, code, body := orgGrantPausedSearch(t, title, func(sc *orgOpenSearchScene, _ string) {
		sc.rig.do(t, "owner", http.MethodPost, "/v1/resources/canvas/"+sc.source+"/grants", -1, personGrant("abir", "view"), http.StatusCreated, nil)
	})
	if code != http.StatusOK || !strings.Contains(body, sc.source) || !strings.Contains(body, title) {
		t.Fatalf("a search whose canvas stayed open to every reader = %d %s, want the canvas", code, body)
	}
	if got := sc.sources(t); len(got) != 1 || got[0] != sc.source {
		t.Fatalf("an answered search recorded %v, want %s", got, sc.source)
	}
	sc.rig.do(t, "owner", http.MethodDelete, "/v1/resources/canvas/"+sc.source+"/grants/"+grant, -1, nil, http.StatusNoContent, nil)
	if sc.viewsCanvas(t, "mia") {
		t.Fatal("the scene needs the canvas closed to mia once the grant is removed")
	}
	if sc.reads(t, "mia", sc.chat, title, "the grant was removed after the answer") {
		t.Fatal("the chat that was answered the canvas still opens to mia after she lost it")
	}
	if !sc.reads(t, "mia", sc.plain, title, "control") {
		t.Fatal("mia lost the chat that read no canvas")
	}
	if !sc.reads(t, "santosh", sc.chat, title, "the owner keeps the canvas") {
		t.Fatal("the chat's owner, who keeps the canvas, lost the chat")
	}
}

// A PRIVATE TITLE A SEARCH FOUND REACHES NO READER WITHOUT ITS CANVAS. The
// search matches on a frame's name, the canvas is never opened, and its title
// goes into the model's conversation, where the tool's output and any reply
// that repeats it stay in the transcript. The audience that searched may see
// it. A reader who joins later without the canvas, and a reader who loses the
// canvas, may not: not by opening the chat, not on the wire that carries the
// transcript, and not on a wire already open when the canvas was taken away.
func TestAPrivateTitleASearchFoundReachesNoReaderWithoutItsCanvas(t *testing.T) {
	rig := newHostedRig(t)
	const title = "Payroll cuts"
	canvas := newScriptedCanvas(t, rig.st.CanvasRoot(), map[string]string{
		"summary": `{"title":"` + title + `","outline":[{"id":"f1","name":"Who goes","kind":"frame"}]}`,
	})
	rig.cfg.Canvas = canvas.side
	rig.configure(t, func(*HostedConfig) {})
	const source = "cv_0123456789ab"
	share := func(who string) factory.Share { return factory.Share{Kind: "person", ID: who, Role: "view"} }
	keep := func(shares ...factory.Share) {
		t.Helper()
		keepCanvasRecord(t, rig, factory.OrgCanvas{ID: source, Owner: factory.WorkstreamOwner{Kind: "person", ID: "abir"}, Shares: shares, CreatedBy: "abir", CreatedAt: rig.h.clock()})
	}
	keep(share("santosh"), share("mia"))
	chat := rig.create(t, "santosh")
	hostedGrant(t, rig, "santosh", chat, "mia", "view")

	// mia watches the chat on the wire.
	opened := recordGuestHostWires(rig)
	srv := httptest.NewServer(rig.h)
	defer srv.Close()
	client, host := guestConnect(t, srv, opened, rig.tokens["mia"], chat)

	// The chat's model searches by a frame's name; everyone in the chat may view the canvas.
	token, err := rig.h.config.Hosted.state.bearers.mint(chat, "santosh", rig.h.clock())
	if err != nil {
		t.Fatal(err)
	}
	w := rig.send("", http.MethodGet, hostedCanvasPath+"?query=who+goes", nil, map[string]string{"Authorization": "Bearer " + token})
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), title) {
		t.Fatalf("the search = %d %s, want the restricted canvas's title", w.Code, w.Body)
	}
	for _, cmd := range []string{"viewer_snapshot", "assets", "viewer_marks"} {
		if n := len(canvas.asked(cmd)); n != 0 {
			t.Fatalf("the search asked canvas-core %q %d times; it must not open the canvas", cmd, n)
		}
	}
	if ids, err := rig.st.SessionCanvases(chat); err != nil || len(ids) != 1 || ids[0] != source {
		t.Fatalf("the chat's sources after the search = %v %v, want %s", ids, err, source)
	}

	// The transcript, with the tool's output and a reply that repeats the title, reaches mia.
	transcript := `{"kind":"result","id":1,"payload":{"entries":[{"tool":"org_canvas","output":"` + title + `"},{"reply":"Found ` + title + `."}]}}` + "\n"
	guestWrite(t, client, guestCall(1, remote.MethodTranscript))
	if got := guestHostLine(t, host); got != guestCall(1, remote.MethodTranscript) {
		t.Fatalf("the host received %q for mia's transcript call", got)
	}
	guestWrite(t, host.conn, transcript)
	if got := guestRead(t, client, 5*time.Second); got != transcript {
		t.Fatalf("mia's transcript = %q", got)
	}

	refused := func(who, why string) {
		t.Helper()
		if w := rig.send(who, http.MethodGet, "/v1/hosted/sessions/"+chat, nil, nil); w.Code != http.StatusNotFound || strings.Contains(w.Body.String(), title) {
			t.Fatalf("%s: %s opening the chat answered %d %s, want 404", why, who, w.Code, w.Body)
		}
		if w := rig.send(who, http.MethodGet, "/v1/hosted/sessions/"+chat+"/wire", nil, nil); w.Code != http.StatusNotFound || w.Body.String() != hostNoSuchChat {
			t.Fatalf("%s: %s opening the chat's wire answered %d %s, want no such chat", why, who, w.Code, w.Body)
		}
		if w := rig.send(who, http.MethodGet, "/v1/hosted/sessions", nil, nil); strings.Contains(w.Body.String(), chat) {
			t.Fatalf("%s: the chat is on %s's list: %s", why, who, w.Body)
		}
	}

	// A later reader who may not view the canvas: the operator, who opens no
	// chat by that role, joins.
	hostedGrant(t, rig, "santosh", chat, "owner", "view")
	refused("owner", "a reader joined without the canvas")

	// mia loses the canvas: her open wire is closed and the chat is no chat to her.
	keep(share("santosh"))
	guestAccessRemoved(t, client, host)
	refused("mia", "a reader lost the canvas")

	// The chat's owner, who still views the canvas, keeps the chat.
	if code := rig.send("santosh", http.MethodGet, "/v1/hosted/sessions/"+chat, nil, nil).Code; code != http.StatusOK {
		t.Fatalf("the owner, who still views the source, was answered %d", code)
	}
}

// THE CHAT'S OWNER IS NEVER LOCKED OUT BY A SOURCE THEY THEMSELVES CAN OPEN.
// A hosted chat opens to nobody by the operator's role alone, so the source
// rule is asked without that role. Asked that way of the chat's own owner, it
// closed an operator's own chat over a canvas they can open: one that was
// shared with them when the chat read it, was unshared since, and that they
// still open as the operator. The owner is asked as themselves, with every
// right they hold. A source the owner really cannot open keeps refusing them,
// and so does anyone else's chat for an operator who views its source only as
// the operator.
func TestTheOwnerIsNotLockedOutOfTheirChatByASourceTheyCanOpen(t *testing.T) {
	rig := newHostedRig(t)
	const source = "cv_0123456789abcdef01234567"
	keep := func(private bool, shares ...factory.Share) {
		t.Helper()
		keepCanvasRecord(t, rig, factory.OrgCanvas{ID: source, Owner: factory.WorkstreamOwner{Kind: "person", ID: "abir"}, Shares: shares, Private: private, CreatedBy: "abir", CreatedAt: rig.h.clock()})
	}
	share := func(who string) factory.Share { return factory.Share{Kind: "person", ID: who, Role: "view"} }
	opens := func(who, chat string, status int, why string) {
		t.Helper()
		if w := rig.send(who, http.MethodGet, "/v1/hosted/sessions/"+chat, nil, nil); w.Code != status {
			t.Fatalf("%s: %s opening the chat answered %d %s, want %d", why, who, w.Code, w.Body, status)
		}
	}
	mayOpenSource := func(who string) bool {
		t.Helper()
		return rig.send(who, http.MethodGet, "/v1/resources/canvas/"+source, nil, nil).Code == http.StatusOK
	}
	listed := func(who, chat string) bool {
		t.Helper()
		w := rig.send(who, http.MethodGet, "/v1/hosted/sessions", nil, nil)
		if w.Code != http.StatusOK {
			t.Fatalf("%s listing chats: %d %s", who, w.Code, w.Body)
		}
		var out struct {
			Sessions []struct{ ID string } `json:"sessions"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
			t.Fatal(err)
		}
		for _, row := range out.Sessions {
			if row.ID == chat {
				return true
			}
		}
		return false
	}
	// The canvas is shared with the operator and with santosh when their chats read it.
	keep(false, share("owner"), share("santosh"))
	own := rig.create(t, "owner")
	theirs := rig.create(t, "santosh")
	hostedGrant(t, rig, "santosh", theirs, "owner", "view")
	for _, chat := range []string{own, theirs} {
		if err := rig.st.KeepSessionCanvases(chat, []string{source}); err != nil {
			t.Fatal(err)
		}
	}
	opens("owner", own, http.StatusOK, "the source is shared with the chat's owner")

	// Unshared from both. The operator still opens the canvas, as the operator.
	keep(false)
	if !mayOpenSource("owner") || mayOpenSource("santosh") {
		t.Fatalf("the scene needs a canvas the operator opens (%v) and santosh does not (%v)", mayOpenSource("owner"), mayOpenSource("santosh"))
	}
	opens("owner", own, http.StatusOK, "the owner can still open the source")
	if !listed("owner", own) {
		t.Fatal("the owner's list leaves out a chat whose source its owner can open")
	}
	// Someone else's chat does not open by the operator's role, source included.
	opens("owner", theirs, http.StatusNotFound, "the operator views the source only as the operator")
	// An owner who cannot open the source is still refused what the chat
	// holds, and is told why (403) rather than that there is no such chat.
	opens("santosh", theirs, http.StatusForbidden, "the owner lost the source")

	// A private canvas is not the operator's to open: their own chat is closed to them too.
	keep(true)
	if mayOpenSource("owner") {
		t.Fatal("the scene needs a private canvas the operator cannot open")
	}
	opens("owner", own, http.StatusForbidden, "the owner cannot open the source")
}

// READING A CHAT IS NOT MANAGING IT. The source rule protects what a chat
// holds: its conversation, its files, what it read. Someone who cannot open
// every source is refused all of that, the chat's own owner included. Who the
// chat is shared with is not its content. Its owner, and whoever holds manage
// on it, can always read its record, list and remove its grants, and delete
// it. With the rule on every resource route, an owner who lost a source was
// answered "resource not found" on their own chat's grants while the people
// it was shared with kept opening and steering it on the owner's sandbox and
// spend. On the doors that stay closed, they are told why: which kind of
// thing they can no longer open, never which one.
func TestAChatsOwnerWhoLostASourceStillManagesWhoItIsSharedWith(t *testing.T) {
	rig := newHostedRig(t)
	const source = "cv_0123456789abcdef01234567"
	share := func(who string) factory.Share { return factory.Share{Kind: "person", ID: who, Role: "view"} }
	keep := func(shares ...factory.Share) {
		t.Helper()
		keepCanvasRecord(t, rig, factory.OrgCanvas{ID: source, Owner: factory.WorkstreamOwner{Kind: "person", ID: "abir"}, Shares: shares, CreatedBy: "abir", CreatedAt: rig.h.clock()})
	}
	keep(share("santosh"), share("mia"))
	project := rig.wsOrg.create(t, "santosh", api.WorkstreamNew{Name: "Checkout"})
	chat := rig.create(t, "santosh")
	rig.host.setTitle(chat, "Fix the cart total")
	if err := rig.st.KeepSessionCanvases(chat, []string{source}); err != nil {
		t.Fatal(err)
	}
	rig.do(t, "santosh", http.MethodPost, hostedSessionsPath+"/"+chat+"/project", -1, map[string]string{"project": project.ID}, http.StatusOK, nil)
	toMia := hostedGrant(t, rig, "santosh", chat, "mia", "edit")
	// The operator's account is given full on the chat as a person. The canvas
	// was never shared with it, so it holds manage on a chat it cannot open.
	hostedGrant(t, rig, "santosh", chat, "owner", "full")
	// abir takes the canvas from santosh alone: mia still opens and steers his chat.
	keep(share("mia"))
	resource := "/v1/resources/session/" + chat
	told := func(who, method, path string, body any, status int) string {
		t.Helper()
		w := rig.send(who, method, path, body, nil)
		if w.Code != status {
			t.Fatalf("%s %s %s: %d %s, want %d", who, method, path, w.Code, w.Body, status)
		}
		// No answer about a chat the reader cannot open says which canvas or what the chat is about.
		if who != "mia" && (strings.Contains(w.Body.String(), source) || strings.Contains(w.Body.String(), "Fix the cart total")) {
			t.Fatalf("%s %s %s names the source or the chat's title: %s", who, method, path, w.Body)
		}
		return w.Body.String()
	}
	closed := func(body, door string) {
		t.Helper()
		var refusal struct{ Error, Reason string }
		if err := json.Unmarshal([]byte(body), &refusal); err != nil || refusal.Error != hostedSourceClosed || refusal.Reason != api.ReasonSourceUnavailable {
			t.Fatalf("%s told the chat's owner %s, want the one sentence that says why and reason %q", door, body, api.ReasonSourceUnavailable)
		}
	}
	if code := rig.send("mia", http.MethodGet, hostedSessionsPath+"/"+chat, nil, nil).Code; code != http.StatusOK {
		t.Fatalf("the scene needs a reader who still opens the chat: %d", code)
	}

	// What the chat holds stays closed to its owner, and each door says why.
	closed(told("santosh", http.MethodGet, hostedSessionsPath+"/"+chat, nil, http.StatusForbidden), "the chat's read")
	closed(told("santosh", http.MethodGet, hostedSessionsPath+"/"+chat+"/project", nil, http.StatusForbidden), "the project read")
	if list := told("santosh", http.MethodGet, hostedSessionsPath, nil, http.StatusOK); strings.Contains(list, chat) {
		t.Fatalf("the chat list, which carries titles, lists a chat its owner cannot open: %s", list)
	}
	if list := told("santosh", http.MethodGet, "/v1/workstreams/"+project.ID+"/chats", nil, http.StatusOK); strings.Contains(list, chat) {
		t.Fatalf("the project's chat list, which carries titles, lists a chat its owner cannot open: %s", list)
	}
	// Sharing it further, filing it or copying it out is not managing it downward.
	closed(told("santosh", http.MethodPost, resource+"/grants", personGrant("abir", "view"), http.StatusForbidden), "adding a grant")
	closed(told("santosh", http.MethodPost, resource+"/grants/preview", personGrant("abir", "view"), http.StatusForbidden), "previewing a grant")
	other := rig.wsOrg.create(t, "santosh", api.WorkstreamNew{Name: "Billing"})
	closed(told("santosh", http.MethodPost, resource+"/move", map[string]string{"to": other.ID}, http.StatusForbidden), "moving it")
	closed(told("santosh", http.MethodPost, hostedSessionsPath+"/"+chat+"/project", map[string]string{"project": other.ID}, http.StatusForbidden), "filing it")
	closed(told("santosh", http.MethodPost, resource+"/conversation-shares", map[string]any{}, http.StatusForbidden), "sharing a copy")
	closed(told("santosh", http.MethodPost, resource+"/mentions", map[string]any{}, http.StatusForbidden), "mentioning someone in it")

	// Its record, its grants and its people are his to read.
	var record api.OrgResource
	if err := json.Unmarshal([]byte(told("santosh", http.MethodGet, resource, nil, http.StatusOK)), &record); err != nil ||
		record.Unavailable != api.ReasonSourceUnavailable || record.Label != "" || record.Parent != nil || record.Owner.ID != "santosh" {
		t.Fatalf("the owner's record of the chat = %+v (%v), want it marked %q with no label and no project", record, err, api.ReasonSourceUnavailable)
	}
	if grants := told("santosh", http.MethodGet, resource+"/grants", nil, http.StatusOK); !strings.Contains(grants, toMia.ID) {
		t.Fatalf("the owner's list of grants leaves out mia's: %s", grants)
	}
	if people := told("santosh", http.MethodGet, resource+"/people", nil, http.StatusOK); !strings.Contains(people, "mia") {
		t.Fatalf("the owner's list of people leaves out mia: %s", people)
	}
	var listed api.ResourceList
	if err := json.Unmarshal([]byte(told("santosh", http.MethodGet, "/v1/resources?kind=session", nil, http.StatusOK)), &listed); err != nil {
		t.Fatal(err)
	}
	found := false
	for _, row := range listed.Resources {
		if row.ID == chat {
			found = row.Unavailable == api.ReasonSourceUnavailable && row.Label == ""
		}
	}
	if !found {
		t.Fatalf("the resource list does not carry the owner's chat marked %q: %+v", api.ReasonSourceUnavailable, listed.Resources)
	}
	// A reader who opens the chat reads a plain record.
	var plain api.OrgResource
	if err := json.Unmarshal([]byte(told("mia", http.MethodGet, resource, nil, http.StatusOK)), &plain); err != nil || plain.Unavailable != "" {
		t.Fatalf("a reader who opens the chat reads the record %+v (%v)", plain, err)
	}

	// LOWERING A ROLE IS CHANGING THE SHARING DOWNWARD. A client writes the
	// lower grant before it removes the higher one, so the lower grant for
	// someone who already holds more is let through, and nothing else is.
	lower := personGrant("mia", "view")
	told("santosh", http.MethodPost, resource+"/grants/preview", lower, http.StatusOK)
	var lowered acl.Grant
	if err := json.Unmarshal([]byte(told("santosh", http.MethodPost, resource+"/grants", lower, http.StatusCreated)), &lowered); err != nil || lowered.ID == "" {
		t.Fatalf("the lower grant = %+v (%v)", lowered, err)
	}
	closed(told("santosh", http.MethodPost, resource+"/grants", personGrant("mia", "full"), http.StatusForbidden), "raising a role")
	closed(told("santosh", http.MethodPost, resource+"/grants", personGrant("abir", "view"), http.StatusForbidden), "a grant to someone new, after a lowering")
	// A lower grant that would outlast the grant it stands under gives more time, not less.
	soon, later := rig.h.clock().Add(time.Hour), rig.h.clock().Add(48*time.Hour)
	if _, err := rig.st.AddGrantAtPolicy(acl.Grant{Subject: acl.Subject{Kind: "person", ID: "abir"}, Resource: Ref{Kind: store.SessionKind, ID: chat}, Role: "edit",
		GrantedBy: acl.Principal{Kind: "person", ID: "santosh"}, CreatedAt: rig.h.clock(), ExpiresAt: &soon}, rig.h.access().rules().Rev, rig.h.clock, nil); err != nil {
		t.Fatal(err)
	}
	closed(told("santosh", http.MethodPost, resource+"/grants", api.GrantNew{Subject: acl.Subject{Kind: "person", ID: "abir"}, Role: "view"}, http.StatusForbidden), "a lower grant with no end under one that ends")
	closed(told("santosh", http.MethodPost, resource+"/grants", api.GrantNew{Subject: acl.Subject{Kind: "person", ID: "abir"}, Role: "view", ExpiresAt: &later}, http.StatusForbidden), "a lower grant that ends later")
	told("santosh", http.MethodPost, resource+"/grants", api.GrantNew{Subject: acl.Subject{Kind: "person", ID: "abir"}, Role: "view", ExpiresAt: &soon}, http.StatusCreated)
	// The higher grant is then removed, and mia holds view alone.
	told("santosh", http.MethodDelete, resource+"/grants/"+toMia.ID, nil, http.StatusNoContent)
	var hers api.OrgResource
	if err := json.Unmarshal([]byte(told("mia", http.MethodGet, resource, nil, http.StatusOK)), &hers); err != nil || hers.MyRole != "view" {
		t.Fatalf("after her role was lowered mia holds %q (%v), want view", hers.MyRole, err)
	}
	toMia = lowered

	// Someone who holds manage on the chat and cannot open the source is in the owner's place.
	closed(told("owner", http.MethodGet, hostedSessionsPath+"/"+chat, nil, http.StatusForbidden), "the chat's read, for a manager")
	if grants := told("owner", http.MethodGet, resource+"/grants", nil, http.StatusOK); !strings.Contains(grants, toMia.ID) {
		t.Fatalf("a manager's list of grants leaves out mia's: %s", grants)
	}

	// He takes the chat out of its project (the project's people no longer
	// find it there), takes it back from mia, and then deletes it.
	told("santosh", http.MethodPost, hostedSessionsPath+"/"+chat+"/project", map[string]string{"project": ""}, http.StatusOK)
	if links, err := rig.st.HostedProjects(); err != nil || links[chat] != "" {
		t.Fatalf("the chat is still filed in %q (%v)", links[chat], err)
	}
	told("santosh", http.MethodDelete, resource+"/grants/"+toMia.ID, nil, http.StatusNoContent)
	if code := rig.send("mia", http.MethodGet, hostedSessionsPath+"/"+chat, nil, nil).Code; code != http.StatusNotFound {
		t.Fatalf("after the owner removed her grant mia opening the chat answered %d, want 404", code)
	}
	if w := rig.send("santosh", http.MethodDelete, hostedSessionsPath+"/"+chat, nil, nil); w.Code >= 300 {
		t.Fatalf("the owner deleting the chat answered %d %s", w.Code, w.Body)
	}
	if _, kept, err := rig.st.Resource(store.SessionKind, chat); err != nil || kept {
		t.Fatalf("the chat is still registered after its owner deleted it: %v %v", kept, err)
	}
}
