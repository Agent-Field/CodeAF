package serve

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"image"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
	"github.com/Agent-Field/codeaf/internal/factory/canvasrpc"
)

func TestHostedCanvasUsesEveryReadersAccess(t *testing.T) {
	bin := canvasProgram(t)
	rig := newHostedRig(t)
	rig.cfg.Canvas = canvasrpc.New(bin, rig.st.CanvasRoot())
	rig.configure(t, func(*HostedConfig) {})
	if got := rig.h.config.Hosted.state.credentialFields("session-token")["canvas_url"]; got != "http://codeaf.test"+hostedCanvasPath {
		t.Fatalf("a server with canvas support advertises its read route, got %v", got)
	}
	makeCanvas := func(title string, shared bool) string {
		t.Helper()
		params := api.CanvasNew{Title: title, Private: !shared}
		if shared {
			params.Shares = []factory.Share{{Kind: "person", ID: "mia", Role: "view"}}
		}
		var out api.CanvasRow
		rig.do(t, "santosh", http.MethodPost, "/v1/canvases", -1, params, http.StatusCreated, &out)
		return out.ID
	}
	private := makeCanvas("Private sprites", false)
	shared := makeCanvas("Shared sprites", true)
	const frame = "f_launch00000a"
	rig.do(t, "santosh", http.MethodPost, "/v1/canvases/"+shared+"/ops", -1, ops(
		`{"t":"put","id":"f_launch00000a","type":"frame","props":{"kind":"board","name":"Sprites"}}`,
		`{"t":"put","id":"n_launch00000a","parent":"f_launch00000a","type":"text","props":{"text":"The berry","w":100,"h":40}}`,
	), http.StatusOK, nil)
	// A comment thread on the frame, in the desk's shapes: a pin, a reply to
	// it and its resolution.
	var pin struct{ ID string }
	comment := func(shape map[string]any, words string, out any) {
		t.Helper()
		rig.do(t, "santosh", http.MethodPost, "/v1/canvases/"+shared+"/marks", -1, map[string]any{"frame": frame, "shape": shape, "text": words}, http.StatusCreated, out)
	}
	comment(map[string]any{"x": 1, "y": 2}, "The berry is too dark.", &pin)
	comment(map[string]any{"doc": "reply", "thread": pin.ID}, "Lightened it.", nil)
	comment(map[string]any{"doc": "resolved", "thread": pin.ID}, "Resolved", nil)
	data := []byte("sprite asset")
	sum := sha256.Sum256(data)
	sha := hex.EncodeToString(sum[:])
	if _, err := rig.h.storeCanvasAsset(context.Background(), shared, api.CanvasAsset{Sha: sha, Name: "sprite.txt", Type: "text/plain", Data: data}); err != nil {
		t.Fatal(err)
	}
	// An asset a node shows is what the session lists and saves.
	rig.do(t, "santosh", http.MethodPost, "/v1/canvases/"+shared+"/ops", -1, ops(
		`{"t":"put","id":"n_launch00000b","parent":"f_launch00000a","type":"image","props":{"asset":"`+sha+`","x":0,"y":0,"w":10,"h":10}}`,
	), http.StatusOK, nil)
	// A picture try is its author's until shared or used: the session, read by
	// everyone it is shared with, neither lists nor saves it.
	var draft bytes.Buffer
	if err := png.Encode(&draft, image.NewRGBA(image.Rect(0, 0, 256, 256))); err != nil {
		t.Fatal(err)
	}
	draftSum := sha256.Sum256(draft.Bytes())
	draftSha := hex.EncodeToString(draftSum[:])
	if _, err := rig.h.storeCanvasAsset(context.Background(), shared, api.CanvasAsset{Sha: draftSha, Name: "try.png", Type: "image/png", Data: draft.Bytes()}); err != nil {
		t.Fatal(err)
	}
	rig.do(t, "santosh", http.MethodPost, "/v1/canvases/"+shared+"/ops", -1, ops(
		`{"t":"put","id":"f_picture00000a","type":"frame","props":{"kind":"picture","name":"Hero","w":256,"h":256}}`,
		`{"t":"put","id":"v_picture00000a","parent":"f_picture00000a","type":"version","props":{"asset":"`+draftSha+`","recipe":{"how":"generate","prompt":"draft recipe","model":"image-model"},"state":"offered","ai":true}}`,
	), http.StatusOK, nil)
	bearer := func(id string) map[string]string {
		t.Helper()
		token, err := rig.h.config.Hosted.state.bearers.mint(id, "santosh", rig.h.clock())
		if err != nil {
			t.Fatal(err)
		}
		return map[string]string{"Authorization": "Bearer " + token}
	}
	read := func(token map[string]string, query string, status int) *httptest.ResponseRecorder {
		t.Helper()
		w := rig.send("", http.MethodGet, hostedCanvasPath+query, nil, token)
		if w.Code != status {
			t.Fatalf("canvas request %s: HTTP %d %s", query, w.Code, w.Body)
		}
		return w
	}
	read(nil, "", http.StatusUnauthorized)
	w := rig.send("santosh", http.MethodGet, hostedCanvasPath, nil, nil)
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("a member bearer is not a session bearer: %d", w.Code)
	}

	own := rig.create(t, "santosh")
	read(bearer(own), "?id="+private, http.StatusOK)
	hostedGrant(t, rig, "santosh", own, "mia", "view")
	w = rig.send("mia", http.MethodGet, "/v1/hosted/sessions/"+own, nil, nil)
	if w.Code != http.StatusNotFound {
		t.Fatalf("a later share cannot expose a session using a private canvas: %d", w.Code)
	}

	id := rig.create(t, "santosh")
	hostedGrant(t, rig, "santosh", id, "mia", "view")
	token := bearer(id)
	w = read(token, "?query=sprites", http.StatusOK)
	body := w.Body.String()
	if !strings.Contains(body, shared) || strings.Contains(body, private) || strings.Contains(body, "Private sprites") {
		t.Fatalf("shared search must hide inaccessible canvases: %s", body)
	}
	read(token, "?id="+private, http.StatusNotFound)
	read(token, "?id="+private+"&sha="+sha, http.StatusNotFound)
	w = read(token, "?id="+shared+"&frame="+frame, http.StatusOK)
	if !strings.Contains(w.Body.String(), "The berry") || !strings.Contains(w.Body.String(), "workaf://canvas/"+shared+"#"+frame) || !strings.Contains(w.Body.String(), sha) {
		t.Fatalf("frame content, link and available asset: %s", w.Body)
	}
	if strings.Contains(w.Body.String(), draftSha) {
		t.Fatalf("a private picture try was listed to the session: %s", w.Body)
	}
	// The session is told the frame's comments as threads: who wrote the
	// first comment and each reply, and that the thread was resolved.
	var told struct {
		Comments []canvasThread `json:"comments"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &told); err != nil {
		t.Fatal(err)
	}
	if len(told.Comments) != 1 || told.Comments[0].ID != pin.ID || told.Comments[0].By != "person:santosh" || told.Comments[0].Text != "The berry is too dark." ||
		!told.Comments[0].Resolved || len(told.Comments[0].Replies) != 1 || told.Comments[0].Replies[0].By != "person:santosh" || told.Comments[0].Replies[0].Text != "Lightened it." {
		t.Fatalf("the frame's comment thread as the session reads it: %+v in %s", told.Comments, w.Body)
	}
	w = read(token, "?id="+shared+"&frame=f_picture00000a", http.StatusOK)
	if strings.Contains(w.Body.String(), "draft recipe") || strings.Contains(w.Body.String(), draftSha) {
		t.Fatalf("a private picture try was read by the session: %s", w.Body)
	}
	read(token, "?id="+shared+"&sha="+draftSha, http.StatusNotFound)
	w = rig.send("mia", http.MethodGet, "/v1/hosted/sessions/"+id, nil, nil)
	if w.Code != http.StatusOK {
		t.Fatalf("a reader who can see all sources still opens the shared session: %d", w.Code)
	}
	w = read(token, "?id="+shared+"&sha="+sha, http.StatusOK)
	if w.Body.String() != string(data) || w.Header().Get("Cache-Control") != "private, no-store" {
		t.Fatalf("asset: %s", w.Body)
	}
	rig.do(t, "santosh", http.MethodPut, "/v1/canvases/"+shared+"/shares", -1, api.CanvasSharesPut{Shares: []factory.Share{}}, http.StatusOK, nil)
	read(token, "?id="+shared+"&sha="+sha, http.StatusNotFound)
	w = rig.send("mia", http.MethodGet, "/v1/hosted/sessions/"+id, nil, nil)
	if w.Code != http.StatusNotFound {
		t.Fatalf("revoking a source closes subsequent reads of the shared session: %d", w.Code)
	}
	w = read(token, "?query=sprites", http.StatusOK)
	var search struct{ Canvases []hostedCanvasSummary }
	if err := json.Unmarshal(w.Body.Bytes(), &search); err != nil || len(search.Canvases) != 0 {
		t.Fatalf("revoked sources must vanish from search: %s", w.Body)
	}
}

// hostedAssetScene is a canvas santosh shares with mia, with an asset a node
// shows and a picture try nobody else is shown, read by santosh's chat that is
// shared with mia. The chat has no canvas source yet.
type hostedAssetScene struct {
	rig    *hostedRig
	canvas string
	chat   string
	token  map[string]string
}

func newHostedAssetScene(t *testing.T) *hostedAssetScene {
	t.Helper()
	bin := canvasProgram(t)
	rig := newHostedRig(t)
	rig.cfg.Canvas = canvasrpc.New(bin, rig.st.CanvasRoot())
	rig.configure(t, func(*HostedConfig) {})
	var out api.CanvasRow
	rig.do(t, "santosh", http.MethodPost, "/v1/canvases", -1, api.CanvasNew{Title: "Shared sprites",
		Shares: []factory.Share{{Kind: "person", ID: "mia", Role: "view"}}}, http.StatusCreated, &out)
	rig.do(t, "santosh", http.MethodPost, "/v1/canvases/"+out.ID+"/ops", -1, ops(
		`{"t":"put","id":"f_assets00000a","type":"frame","props":{"kind":"board","name":"Sprites"}}`,
	), http.StatusOK, nil)
	sc := &hostedAssetScene{rig: rig, canvas: out.ID, chat: rig.create(t, "santosh")}
	hostedGrant(t, rig, "santosh", sc.chat, "mia", "view")
	token, err := rig.h.config.Hosted.state.bearers.mint(sc.chat, "santosh", rig.h.clock())
	if err != nil {
		t.Fatal(err)
	}
	sc.token = map[string]string{"Authorization": "Bearer " + token}
	return sc
}

// another is the scene with a second chat of santosh's, shared with mia, in
// place of the first.
func (sc *hostedAssetScene) another(t *testing.T) *hostedAssetScene {
	t.Helper()
	next := &hostedAssetScene{rig: sc.rig, canvas: sc.canvas, chat: sc.rig.create(t, "santosh")}
	hostedGrant(t, sc.rig, "santosh", next.chat, "mia", "view")
	token, err := sc.rig.h.config.Hosted.state.bearers.mint(next.chat, "santosh", sc.rig.h.clock())
	if err != nil {
		t.Fatal(err)
	}
	next.token = map[string]string{"Authorization": "Bearer " + token}
	return next
}

// shown stores data as an asset an image node of the canvas shows, and
// answers its sha.
func (sc *hostedAssetScene) shown(t *testing.T, node string, data []byte) string {
	t.Helper()
	sum := sha256.Sum256(data)
	sha := hex.EncodeToString(sum[:])
	if _, err := sc.rig.h.storeCanvasAsset(context.Background(), sc.canvas, api.CanvasAsset{Sha: sha, Name: node + ".txt", Type: "text/plain", Data: data}); err != nil {
		t.Fatal(err)
	}
	sc.rig.do(t, "santosh", http.MethodPost, "/v1/canvases/"+sc.canvas+"/ops", -1, ops(
		`{"t":"put","id":"`+node+`","parent":"f_assets00000a","type":"image","props":{"asset":"`+sha+`","x":0,"y":0,"w":10,"h":10}}`,
	), http.StatusOK, nil)
	return sha
}

// file is the path canvas-core keeps the asset sha's bytes at.
func (sc *hostedAssetScene) file(t *testing.T, sha string) string {
	t.Helper()
	var a struct {
		Path string `json:"path"`
	}
	if err := sc.rig.h.rpc(context.Background(), sc.canvas, map[string]any{"cmd": "viewer_asset", "viewer": "person:santosh", "sha": sha}, &a); err != nil || a.Path == "" {
		t.Fatalf("the asset's file: %q %v", a.Path, err)
	}
	return a.Path
}

func (sc *hostedAssetScene) fetch(sha string) *httptest.ResponseRecorder {
	return sc.rig.send("", http.MethodGet, hostedCanvasPath+"?id="+sc.canvas+"&sha="+sha, nil, sc.token)
}

func (sc *hostedAssetScene) sources(t *testing.T) []string {
	t.Helper()
	ids, err := sc.rig.st.SessionCanvases(sc.chat)
	if err != nil {
		t.Fatal(err)
	}
	return ids
}

func (sc *hostedAssetScene) opens(who string) int {
	return sc.rig.send(who, http.MethodGet, hostedSessionsPath+"/"+sc.chat, nil, nil).Code
}

// AN ASSET THAT IS NOT DELIVERED IS NOT A SOURCE. The asset route used to
// record the canvas as the chat's source before it asked canvas-core for the
// viewer's asset or opened its file, so an asset canvas-core does not have,
// one the session's viewer is not shown, and one whose file cannot be opened
// each made the canvas a source with no byte delivered: once the canvas was
// taken from mia the chat closed to her for what it never held. Each is
// refused now with nothing recorded, and the chat stays as it was.
func TestAHostedAssetThatIsNotDeliveredRecordsNoSource(t *testing.T) {
	sc := newHostedAssetScene(t)
	// A picture try is its author's until shared or used: the session's
	// viewer is not shown it.
	var draft bytes.Buffer
	if err := png.Encode(&draft, image.NewRGBA(image.Rect(0, 0, 256, 256))); err != nil {
		t.Fatal(err)
	}
	draftSum := sha256.Sum256(draft.Bytes())
	denied := hex.EncodeToString(draftSum[:])
	if _, err := sc.rig.h.storeCanvasAsset(context.Background(), sc.canvas, api.CanvasAsset{Sha: denied, Name: "try.png", Type: "image/png", Data: draft.Bytes()}); err != nil {
		t.Fatal(err)
	}
	sc.rig.do(t, "santosh", http.MethodPost, "/v1/canvases/"+sc.canvas+"/ops", -1, ops(
		`{"t":"put","id":"f_picture00000a","type":"frame","props":{"kind":"picture","name":"Hero","w":256,"h":256}}`,
		`{"t":"put","id":"v_picture00000a","parent":"f_picture00000a","type":"version","props":{"asset":"`+denied+`","recipe":{"how":"generate","prompt":"draft recipe","model":"image-model"},"state":"offered","ai":true}}`,
	), http.StatusOK, nil)
	// An asset whose file is gone, and one whose file cannot be read.
	gone := sc.shown(t, "n_gone0000000a", []byte("gone asset"))
	if err := os.Remove(sc.file(t, gone)); err != nil {
		t.Fatal(err)
	}
	locked := sc.shown(t, "n_locked00000a", []byte("locked asset"))
	lockedFile := sc.file(t, locked)
	if err := os.Chmod(lockedFile, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(lockedFile, 0o600) })
	// One whose file is not a file.
	folder := sc.shown(t, "n_folder00000a", []byte("folder asset"))
	folderFile := sc.file(t, folder)
	if err := os.Remove(folderFile); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(folderFile, 0o700); err != nil {
		t.Fatal(err)
	}
	absent := strings.Repeat("ab", 32)

	cases := []struct {
		name, sha string
		status    int
		chat      *hostedAssetScene
	}{
		{"absent", absent, http.StatusNotFound, nil}, {"viewer-denied", denied, http.StatusNotFound, nil},
		{"file gone", gone, http.StatusNotFound, nil}, {"file unreadable", locked, http.StatusInternalServerError, nil},
		{"not a file", folder, http.StatusNotFound, nil},
	}
	// Each case asks from a chat of its own, shared with mia.
	for i := range cases {
		cases[i].chat = sc.another(t)
		c := cases[i]
		w := c.chat.fetch(c.sha)
		if w.Code != c.status || strings.Contains(w.Body.String(), "/"+sc.canvas+"/") {
			t.Errorf("%s asset: HTTP %d %s, want %d naming no server path", c.name, w.Code, w.Body, c.status)
		}
		if got := c.chat.sources(t); len(got) != 0 {
			t.Errorf("%s asset (HTTP %d) recorded %v as the chat's sources, want none", c.name, w.Code, got)
		}
		if code := c.chat.opens("mia"); code != http.StatusOK {
			t.Errorf("mia opens the chat after the %s asset was refused: %d, want 200", c.name, code)
		}
	}
	// Taking the canvas from mia does not close a chat it never reached.
	sc.rig.do(t, "santosh", http.MethodPut, "/v1/canvases/"+sc.canvas+"/shares", -1, api.CanvasSharesPut{Shares: []factory.Share{}}, http.StatusOK, nil)
	for _, c := range cases {
		if code := c.chat.opens("mia"); code != http.StatusOK {
			t.Errorf("losing a canvas the chat was never given (%s asset) closed it to mia: %d, want 200", c.name, code)
		}
	}
}

// A DELIVERED ASSET IS A SOURCE FROM BEFORE ITS FIRST BYTE. The asset's canvas
// is recorded when it is answered, so when the canvas is later taken from mia
// the chat closes to her with it, and its owner, who keeps the canvas, keeps
// the chat.
func TestAHostedAssetDeliveredStillProtectsTheChatAfterRevocation(t *testing.T) {
	sc := newHostedAssetScene(t)
	data := []byte("sprite asset")
	sha := sc.shown(t, "n_sprite00000a", data)
	w := sc.fetch(sha)
	if w.Code != http.StatusOK || w.Body.String() != string(data) || w.Header().Get("Cache-Control") != "private, no-store" {
		t.Fatalf("the asset: HTTP %d %q %v", w.Code, w.Body, w.Header())
	}
	if got := sc.sources(t); len(got) != 1 || got[0] != sc.canvas {
		t.Fatalf("a delivered asset recorded %v, want %s", got, sc.canvas)
	}
	sc.rig.do(t, "santosh", http.MethodPut, "/v1/canvases/"+sc.canvas+"/shares", -1, api.CanvasSharesPut{Shares: []factory.Share{}}, http.StatusOK, nil)
	if code := sc.opens("mia"); code != http.StatusNotFound {
		t.Fatalf("mia still opens a chat that was given an asset of a canvas she lost: %d, want 404", code)
	}
	if code := sc.opens("santosh"); code != http.StatusOK {
		t.Fatalf("the owner, who keeps the canvas, lost the chat: %d", code)
	}
}

// AN ASSET WHOSE CANVAS CLOSES AFTER IT OPENED IS NOT DELIVERED. The canvas is
// taken from mia after the asset's file was opened and before its last access
// check: nothing of the asset is sent and nothing is recorded, so mia keeps
// the chat she was given nothing new in.
func TestAHostedAssetRefusedAtItsLastCheckSendsAndRecordsNothing(t *testing.T) {
	sc := newHostedAssetScene(t)
	data := []byte("sprite asset")
	sha := sc.shown(t, "n_sprite00000a", data)
	var once atomic.Bool
	sc.rig.h.config.Hosted.state.beforeCanvasSources = func() {
		if once.CompareAndSwap(false, true) {
			sc.rig.do(t, "santosh", http.MethodPut, "/v1/canvases/"+sc.canvas+"/shares", -1, api.CanvasSharesPut{Shares: []factory.Share{}}, http.StatusOK, nil)
		}
	}
	w := sc.fetch(sha)
	if !once.Load() || w.Code != http.StatusNotFound || strings.Contains(w.Body.String(), string(data)) || w.Header().Get("X-Canvas-Asset-Name") != "" {
		t.Fatalf("an asset whose canvas closed before its last check: HTTP %d %q %v, want a refusal", w.Code, w.Body, w.Header())
	}
	if got := sc.sources(t); len(got) != 0 {
		t.Fatalf("a refused asset recorded %v as the chat's sources, want none", got)
	}
	if code := sc.opens("mia"); code != http.StatusOK {
		t.Fatalf("a refused asset closed the chat to mia: %d, want 200", code)
	}
}
