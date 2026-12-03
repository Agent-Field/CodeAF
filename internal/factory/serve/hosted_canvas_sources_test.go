package serve

import (
	"net/http"
	"strings"
	"testing"

	"github.com/Agent-Field/codeaf/internal/factory"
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
