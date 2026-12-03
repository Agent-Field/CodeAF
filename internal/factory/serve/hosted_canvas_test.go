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
	"testing"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
	"github.com/Agent-Field/codeaf/internal/factory/canvasrpc"
)

func TestHostedCanvasUsesEveryReadersAccess(t *testing.T) {
	bin := os.Getenv(canvasrpc.BinEnv)
	if bin == "" {
		t.Skip("set CODEAF_CANVAS_BIN to exercise hosted canvases with canvas-core")
	}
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
