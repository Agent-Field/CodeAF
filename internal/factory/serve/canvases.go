package serve

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/acl"
	"github.com/Agent-Field/codeaf/internal/factory/api"
	"github.com/Agent-Field/codeaf/internal/factory/canvasrpc"
	"github.com/Agent-Field/codeaf/internal/factory/live"
	"github.com/Agent-Field/codeaf/internal/factory/store"
)

// ── AN ORGANIZATION'S CANVASES ─────────────────────────────────────────────
//
// An organization's canvases live on its server (api/canvases.go has the
// wire). The canvas itself — its frames and nodes, op log, versions, marks
// and assets — is a canvas-core directory under the store's canvas root,
// read and written ONLY through `canvas rpc` (factory/canvasrpc). This file
// decides who is asking and whether they may, and nothing else:
//
//   - WHO MAY is the access core (item_access.go): view reads; comment adds
//     marks and takes a hand on a frame; edit writes; full shares, hands it to
//     another owner, makes it private, trashes and deletes. One the caller
//     cannot view answers 404, exactly as one that does not exist.
//   - WHO WROTE IT is stamped here: every write goes in as person:<handle> of
//     the signed-in caller, never as anyone a request names.
//   - TWO PEOPLE NEVER WRITE ONE FRAME AT ONCE: canvas-core refuses a batch
//     that writes in, or takes a hand on, a frame another person's hand is on,
//     and the caller gets a 409 naming who and what they have not seen.
//
// A server with no `canvas` program keeps no canvases: the routes are left
// off and the engine does not say org_canvases, so the desk has no verb to
// fail with.

// canvasHandSecs is canvas-core's HAND_SECS: how long a person's hand on a
// frame lasts unless renewed. A lease op whose until is "hand" is given it.
const canvasHandSecs = 10

// canvasAssetMost bounds one asset's bytes, and canvasImportMost a whole
// import (its snapshot and every asset in base64).
const (
	canvasAssetMost  = 25 << 20
	canvasImportMost = 120 << 20
	canvasOpsMost    = 8 << 20
)

// canvasIDShape is canvas-core's id: cv_ and twelve letters or digits.
var canvasIDShape = regexp.MustCompile(`^cv_[a-z0-9]{12}$`)

// canvasSha is an asset's sha256, hex.
var canvasSha = regexp.MustCompile(`^[0-9a-f]{64}$`)

// The meta keys only canvas-core or this server write: a client's op that
// sets one is refused, because trashing is full's and the rest are a laptop's
// own bookkeeping (who leads it, which agent is invited).
var canvasReservedMeta = []string{"trashed", "lead", "schema", "created_at"}
var canvasReservedMetaPrefixes = []string{"invite:", "joined:", "workaf."}

func (h *Handler) canvasRoutes() {
	if h.config.Store == nil || h.config.Canvas == nil {
		return
	}
	h.route("/v1/canvases", map[string]http.HandlerFunc{http.MethodGet: h.listCanvases, http.MethodPost: h.createCanvas})
	h.route("/v1/canvases/import", map[string]http.HandlerFunc{http.MethodPost: h.importCanvas})
	h.route("/v1/canvases/{id}", map[string]http.HandlerFunc{http.MethodGet: h.getCanvas, http.MethodPatch: h.patchCanvas, http.MethodDelete: h.deleteCanvas})
	h.route("/v1/canvases/{id}/shares", map[string]http.HandlerFunc{http.MethodPut: h.setCanvasShares})
	h.canvasWriterRoutes()
	h.route("/v1/canvases/{id}/snapshot", map[string]http.HandlerFunc{http.MethodGet: h.canvasSnapshot})
	h.route("/v1/canvases/{id}/ops", map[string]http.HandlerFunc{http.MethodGet: h.canvasOps, http.MethodPost: h.applyCanvasOps})
	h.route("/v1/canvases/{id}/ops/checked", map[string]http.HandlerFunc{http.MethodPost: h.applyCheckedCanvasOps})
	h.route("/v1/canvases/{id}/versions", map[string]http.HandlerFunc{http.MethodGet: h.canvasVersions, http.MethodPost: h.createCanvasVersion})
	h.route("/v1/canvases/{id}/versions/{vid}/restore", map[string]http.HandlerFunc{http.MethodPost: h.restoreCanvas})
	h.route("/v1/canvases/{id}/marks", map[string]http.HandlerFunc{http.MethodGet: h.canvasMarks, http.MethodPost: h.createCanvasMark})
	h.route("/v1/canvases/{id}/assets/{sha}", map[string]http.HandlerFunc{http.MethodGet: h.canvasAsset, http.MethodPut: h.putCanvasAsset})
	if h.presenceKinds != nil {
		// Who is in a canvas, and on which frame (the presence part), reaches
		// exactly those who may view it.
		h.presenceKinds[api.PresenceCanvas] = h.canvasViewable
	}
	// The text inside a frame is a live document whose access is the
	// canvas's (canvas_docs.go).
	h.SetCanvasDocAccess(h.canvasDocAccess)
}

// canvasViewable is whether the caller of r may view canvas id; an id that
// names no canvas is false, with no error.
func (h *Handler) canvasViewable(r *http.Request, id string) (bool, error) {
	if !canvasIDShape.MatchString(id) {
		return false, nil
	}
	c, ok, err := h.config.Store.Canvas(id)
	if err != nil || !ok {
		return false, err
	}
	v, err := h.itemViewer(r)
	if err != nil {
		return false, err
	}
	return can(v, h.canvasItem(c), factory.RoleView), nil
}

// CanvasesServed is whether this server keeps canvases.
func (h *Handler) CanvasesServed() bool {
	return h.config.Store != nil && h.config.Canvas != nil
}

// canvasItem is c's access shape. A CANVAS IN A WORKSTREAM IS REACHED THE
// WAY THE WORKSTREAM IS: its owner, its shares and Private are the
// workstream's as they stand now, so a share added to the workstream later
// reaches its canvases too, and the canvas's own shares only add to them. A
// workstream that is gone, or cannot be read, leaves the canvas its own
// record, whose owner was the workstream's when it was made.
func (h *Handler) canvasItem(c factory.OrgCanvas) Item {
	var ws factory.OrgWorkstream
	if c.Workstream != "" && h.config.Store != nil {
		ws, _, _ = h.config.Store.Workstream(c.Workstream)
	}
	return canvasItemIn(c, ws)
}

func canvasItemIn(c factory.OrgCanvas, ws factory.OrgWorkstream) Item {
	it := Item{Kind: ItemCanvas, ID: c.ID, Owner: c.Owner, Shares: c.Shares, Private: c.Private}
	if ws.ID == "" {
		return it
	}
	it.Parent = workstreamResource(ws).ref
	it.Private = ws.Private || c.PolicyPrivate && c.Private
	it.Shares = append(slices.Clone(ws.Shares), c.Shares...)
	if c.AgentCreated {
		it.parentOwner = ws.Owner
	} else {
		it.Owner = ws.Owner
	}
	return it
}

func canvasActor(v Viewer) string {
	return "person:" + v.Handle
}

// ── who wrote a mark ──
//
// THE SERVER SAYS WHO WROTE A MARK, NEVER THE REQUEST. canvas-core reads a
// mark's writer from the shape's "by", so a "by" the client sent would sign a
// pin, a reply or a resolution as anybody, and one that is not a string made
// the canvas's marks unreadable for everyone. Every route that writes a mark
// therefore does two things with the caller it authenticated:
//
//   - it sends them to canvas-core as the request's own "author" (the same
//     `person:<handle>` it sends as "actor"), which canvas-core takes the
//     writer from, and
//   - it writes that same value over any "by" in the mark's shape, and refuses
//     a "by" that is not a string, so a canvas-core that still reads the shape
//     reads the truth too.
//
// A shape that carries no "by" is left without one, and a shape that is not
// an object cannot carry one.

// errCanvasMarkAuthor refuses a mark whose shape carries a "by" that is not a string.
var errCanvasMarkAuthor = invalidf("a comment's author is set by the server: send no `by`, or send it as text")

// ownCanvasMarkAuthor writes author over the "by" of a mark's decoded shape.
// changed says the shape was rewritten.
func ownCanvasMarkAuthor(shape map[string]any, author string) (changed bool, err error) {
	sent, has := shape["by"]
	if !has {
		return false, nil
	}
	if _, text := sent.(string); !text {
		return false, errCanvasMarkAuthor
	}
	shape["by"] = author
	return true, nil
}

// ownCanvasMarkShape is ownCanvasMarkAuthor for a shape still in its bytes.
func ownCanvasMarkShape(raw json.RawMessage, author string) (json.RawMessage, error) {
	var shape map[string]any
	if len(raw) == 0 || json.Unmarshal(raw, &shape) != nil || shape == nil {
		return raw, nil
	}
	changed, err := ownCanvasMarkAuthor(shape, author)
	if err != nil || !changed {
		return raw, err
	}
	return json.Marshal(shape)
}

// ── who is asking ──

// findCanvas is the canvas the path names when the caller may do verb to it.
// It has already answered when ok is false: 404 when they may not view it,
// 403 when they may view it but not do verb.
func (h *Handler) findCanvas(w http.ResponseWriter, r *http.Request, verb string) (factory.OrgCanvas, Viewer, bool) {
	id := r.PathValue("id")
	v, err := h.itemViewer(r)
	if h.failed(w, err) {
		return factory.OrgCanvas{}, v, false
	}
	if !canvasIDShape.MatchString(id) {
		h.fail(w, http.StatusNotFound, "canvas not found")
		return factory.OrgCanvas{}, v, false
	}
	c, ok, err := h.config.Store.Canvas(id)
	if h.failed(w, err) {
		return c, v, false
	}
	if !ok || !can(v, h.canvasItem(c), factory.RoleView) {
		h.fail(w, http.StatusNotFound, "canvas not found")
		return c, v, false
	}
	if !can(v, h.canvasItem(c), verb) {
		h.refuse(w, http.StatusForbidden, canvasRefusal(verb), "role", "", nil, "")
		return c, v, false
	}
	if verb != factory.RoleView && v.Handle == "" {
		// A write is stamped with the writer's handle; a caller with none
		// (a token on a team server with no signed-in person) cannot write.
		h.fail(w, http.StatusForbidden, "sign in to change a canvas")
		return c, v, false
	}
	return c, v, true
}

func canvasRefusal(verb string) string {
	switch verb {
	case factory.RoleComment:
		return "you can view this canvas but not comment on it"
	case factory.RoleEdit:
		return "you can view this canvas but not change it"
	}
	return "only its owner, or someone it is shared with in full, can do that"
}

// canvasFailed answers a sidecar error: canvas-core's refusals with their
// meaning kept, anything else as the server's own failure.
func (h *Handler) canvasFailed(w http.ResponseWriter, err error) bool {
	if err == nil {
		return false
	}
	var e *canvasrpc.Error
	if !errors.As(err, &e) {
		return h.failed(w, err)
	}
	switch e.Code {
	case "invalid", "usage":
		h.refuse(w, http.StatusBadRequest, e.Message, "invalid", "", nil, "")
	case "not_found":
		h.refuse(w, http.StatusNotFound, e.Message, "not_found", "", nil, "")
	case "stale", "exists", "leased":
		h.refuse(w, http.StatusConflict, e.Message, e.Code, "", nil, "")
	case "role", "not_member":
		h.refuse(w, http.StatusForbidden, e.Message, "role", "", nil, "")
	default:
		h.refuse(w, http.StatusInternalServerError, e.Message, e.Code, "", nil, "")
	}
	return true
}

func (h *Handler) rpc(ctx context.Context, id string, req map[string]any, out any) error {
	return h.config.Canvas.Call(ctx, id, req, out)
}

// ── rows ──

// canvasRow is c as v sees it in a list, read from canvas-core.
func (h *Handler) canvasRow(ctx context.Context, c factory.OrgCanvas, v Viewer) (api.CanvasRow, error) {
	it := h.canvasItem(c)
	row := api.CanvasRow{ID: c.ID, Owner: it.Owner, Shares: nonNil(c.Shares), Private: it.Private, MyRole: roleOf(v, it), UpdatedBy: c.UpdatedBy, Workstream: c.Workstream}
	raw, err := h.config.Canvas.Raw(ctx, c.ID, map[string]any{"cmd": "summary"})
	if err != nil {
		return row, err
	}
	var s struct {
		Title string `json:"title"`
		Seq   int64  `json:"seq"`
	}
	if err := json.Unmarshal(raw, &s); err != nil {
		return row, err
	}
	row.Title, row.Seq, row.Summary = s.Title, s.Seq, raw
	return row, nil
}

func (h *Handler) writeCanvas(w http.ResponseWriter, r *http.Request, status int, c factory.OrgCanvas, v Viewer) {
	row, err := h.canvasRow(r.Context(), c, v)
	if h.canvasFailed(w, err) {
		return
	}
	h.write(w, status, row)
}

// ── reads ──

func (h *Handler) listCanvases(w http.ResponseWriter, r *http.Request) {
	v, err := h.itemViewer(r)
	if h.failed(w, err) {
		return
	}
	all, err := h.config.Store.Canvases()
	if h.failed(w, err) {
		return
	}
	out := api.CanvasList{Canvases: []api.CanvasRow{}}
	updated := map[string]string{}
	for _, c := range all {
		it := h.canvasItem(c)
		if !can(v, it, factory.RoleView) {
			continue
		}
		row, err := h.canvasRow(r.Context(), c, v)
		if err != nil {
			// One canvas that cannot be read does not hide the others.
			continue
		}
		var s struct {
			Updated string `json:"updated"`
		}
		_ = json.Unmarshal(row.Summary, &s)
		updated[c.ID] = s.Updated
		out.Canvases = append(out.Canvases, row)
	}
	sort.Slice(out.Canvases, func(i, j int) bool {
		a, b := out.Canvases[i], out.Canvases[j]
		if updated[a.ID] != updated[b.ID] {
			return updated[a.ID] > updated[b.ID]
		}
		return a.ID > b.ID
	})
	h.write(w, http.StatusOK, out)
}

func (h *Handler) getCanvas(w http.ResponseWriter, r *http.Request) {
	c, v, ok := h.findCanvas(w, r, factory.RoleView)
	if !ok {
		return
	}
	h.writeCanvas(w, r, http.StatusOK, c, v)
}

func (h *Handler) canvasSnapshot(w http.ResponseWriter, r *http.Request) {
	c, v, ok := h.findCanvas(w, r, factory.RoleView)
	if !ok {
		return
	}
	raw, err := h.config.Canvas.Raw(r.Context(), c.ID, map[string]any{"cmd": "viewer_snapshot", "viewer": canvasActor(v)})
	if h.canvasFailed(w, err) {
		return
	}
	h.write(w, http.StatusOK, raw)
}

func (h *Handler) canvasOps(w http.ResponseWriter, r *http.Request) {
	c, v, ok := h.findCanvas(w, r, factory.RoleView)
	if !ok {
		return
	}
	since := int64(0)
	if s := r.URL.Query().Get("since"); s != "" {
		n, err := strconv.ParseInt(s, 10, 64)
		if err != nil || n < 0 {
			h.fail(w, http.StatusBadRequest, "since is the seq you have read up to, a whole number")
			return
		}
		since = n
	}
	var out api.CanvasOps
	if h.canvasFailed(w, h.rpc(r.Context(), c.ID, map[string]any{"cmd": "viewer_ops", "viewer": canvasActor(v), "since": since}, &out)) {
		return
	}
	out.Ops = nonNil(out.Ops)
	h.write(w, http.StatusOK, out)
}

func (h *Handler) canvasVersions(w http.ResponseWriter, r *http.Request) {
	c, _, ok := h.findCanvas(w, r, factory.RoleView)
	if !ok {
		return
	}
	raw, err := h.config.Canvas.Raw(r.Context(), c.ID, map[string]any{"cmd": "versions"})
	if h.canvasFailed(w, err) {
		return
	}
	h.write(w, http.StatusOK, raw)
}

func (h *Handler) canvasMarks(w http.ResponseWriter, r *http.Request) {
	c, v, ok := h.findCanvas(w, r, factory.RoleView)
	if !ok {
		return
	}
	raw, err := h.config.Canvas.Raw(r.Context(), c.ID, map[string]any{"cmd": "viewer_marks", "viewer": canvasActor(v)})
	if h.canvasFailed(w, err) {
		return
	}
	h.write(w, http.StatusOK, raw)
}

func (h *Handler) canvasAsset(w http.ResponseWriter, r *http.Request) {
	c, v, ok := h.findCanvas(w, r, factory.RoleView)
	if !ok {
		return
	}
	if a, ok := h.openCanvasAsset(w, r, c, r.PathValue("sha"), canvasActor(v)); ok {
		a.serve(w)
	}
}

// canvasAssetFile is one asset opened for a viewer and not yet answered: whoever
// holds it either serves it or closes it.
type canvasAssetFile struct {
	f          *os.File
	mime, name string
}

// openCanvasAsset opens one asset as viewer sees the canvas: a picture try its
// author has neither shared nor used is not found for anyone else
// (canvas-core's privacy rule, asked through viewer_asset). It has already
// answered, and opened nothing, when ok is false; nothing is written when ok
// is true, so a caller can still refuse (the hosted route records the canvas
// as the session's source between the two, hosted_canvas.go).
func (h *Handler) openCanvasAsset(w http.ResponseWriter, r *http.Request, c factory.OrgCanvas, sha, viewer string) (*canvasAssetFile, bool) {
	if !canvasSha.MatchString(sha) {
		h.fail(w, http.StatusNotFound, "asset not found")
		return nil, false
	}
	var a struct {
		Mime string `json:"mime"`
		Name string `json:"name"`
		Path string `json:"path"`
	}
	if h.canvasFailed(w, h.rpc(r.Context(), c.ID, map[string]any{"cmd": "viewer_asset", "viewer": viewer, "sha": sha}, &a)) {
		return nil, false
	}
	// The path canvas-core answers is inside this canvas's own folder; one
	// that is not is never served.
	dir := filepath.Join(h.config.Canvas.Root, c.ID) + string(filepath.Separator)
	if !strings.HasPrefix(filepath.Clean(a.Path), dir) {
		h.fail(w, http.StatusNotFound, "asset not found")
		return nil, false
	}
	f, err := os.Open(a.Path)
	if errors.Is(err, fs.ErrNotExist) {
		h.fail(w, http.StatusNotFound, "asset not found")
		return nil, false
	}
	if err != nil {
		// The error names the file's path on this server, which is not
		// the viewer's to read.
		h.fail(w, http.StatusInternalServerError, "the asset could not be opened")
		return nil, false
	}
	if info, err := f.Stat(); err != nil || !info.Mode().IsRegular() {
		f.Close()
		h.fail(w, http.StatusNotFound, "asset not found")
		return nil, false
	}
	return &canvasAssetFile{f: f, mime: a.Mime, name: a.Name}, true
}

// serve answers the opened asset's bytes and closes it.
func (a *canvasAssetFile) serve(w http.ResponseWriter) {
	defer a.f.Close()
	w.Header().Set("Content-Type", a.mime)
	w.Header().Set("X-Canvas-Asset-Name", a.name)
	// What a viewer may fetch depends on whose picture tries are shared, so
	// the answer is never kept.
	w.Header().Set("Cache-Control", "private, no-store")
	w.WriteHeader(http.StatusOK)
	_, _ = io.Copy(w, a.f)
}

// ── writes ──

// readCanvasBody decodes a JSON body of at most most bytes into out.
func (h *Handler) readCanvasBody(w http.ResponseWriter, r *http.Request, most int64, out any) bool {
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, most))
	if err := dec.Decode(out); err != nil {
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			h.fail(w, http.StatusRequestEntityTooLarge, "that is more than one request may carry")
			return false
		}
		h.fail(w, http.StatusBadRequest, "the body is not the JSON this route takes")
		return false
	}
	return true
}

func (h *Handler) createCanvas(w http.ResponseWriter, r *http.Request) {
	v, err := h.itemViewer(r)
	if h.failed(w, err) {
		return
	}
	if !h.mayCreateResource(w, v) {
		return
	}
	if v.Handle == "" {
		h.fail(w, http.StatusForbidden, "sign in to make a canvas")
		return
	}
	var input struct {
		api.CanvasNew
		Private json.RawMessage `json:"private"`
	}
	if !h.readCanvasBody(w, r, 64<<10, &input) {
		return
	}
	body := input.CanvasNew
	if !h.readCreatePrivacy(w, input.Private, &body.Private, http.StatusBadRequest) {
		return
	}
	visibility := acl.Owner
	if input.Private == nil {
		visibility = v.acc.rules().Visibility(ItemCanvas)
	}
	if err := plainWords("title", body.Title, 1, workstreamNameMost); h.workstreamRefused(w, err) {
		return
	}
	var c factory.OrgCanvas
	if body.Workstream != "" {
		if body.Owner != nil || len(body.Shares) > 0 || body.Private {
			h.fail(w, http.StatusBadRequest, "a canvas made in a workstream is owned and shared the way the workstream is, so send no owner, shares or private with it")
			return
		}
		ws, ok := h.canvasWorkstream(w, r, v, body.Workstream)
		if !ok {
			return
		}
		c = factory.OrgCanvas{Owner: ws.Owner, Workstream: ws.ID, CreatedBy: v.Handle, CreatedAt: h.now().UTC(), UpdatedBy: v.Handle}
		c.Private, c.PolicyPrivate = visibility == acl.Private, visibility == acl.Private
	} else {
		var ok bool
		if c, ok = h.newCanvasRecord(w, v, body.Owner, body.Shares, body.Private || visibility == acl.Private); !ok {
			return
		}
	}
	if v.Agent != nil {
		c.Owner = factory.WorkstreamOwner{Kind: "person", ID: v.Handle}
		c.AgentCreated = true
	}
	if isBotCall(r) && (!can(v, h.canvasItem(c), factory.RoleEdit) || len(c.Shares) > 0) {
		h.fail(w, http.StatusForbidden, "a bot needs edit permission to make a canvas and can only share it after creation")
		return
	}
	var created struct {
		ID string `json:"id"`
	}
	if h.canvasFailed(w, h.rpc(r.Context(), "", map[string]any{"cmd": "create", "title": strings.TrimSpace(body.Title), "actor": canvasActor(v)}, &created)) {
		return
	}
	c.ID = created.ID
	h.saveNewCanvas(w, r, c, v, http.StatusCreated, visibility, strings.TrimSpace(body.Title))
}

// canvasWorkstream is the organization workstream id names when v may put a
// canvas in it. A PERSON PUTS A CANVAS IN A WORKSTREAM ONLY WHEN THEY CAN EDIT
// THE WORKSTREAM: everyone it is shared with will reach the canvas, so viewing
// it is not enough. It has already answered when ok is false: 404 when v may
// not even view the workstream (as one that does not exist), 403 when they may
// view but not edit it, 409 when it is archived.
func (h *Handler) canvasWorkstream(w http.ResponseWriter, r *http.Request, v Viewer, id string) (factory.OrgWorkstream, bool) {
	ws, found, err := h.config.Store.Workstream(strings.TrimSpace(id))
	if h.failed(w, err) {
		return ws, false
	}
	if !found || !can(v, workstreamItem(ws), factory.RoleView) {
		h.fail(w, http.StatusNotFound, "workstream not found")
		return ws, false
	}
	if !can(v, workstreamItem(ws), factory.RoleEdit) {
		h.refuse(w, http.StatusForbidden, "you can view this workstream but not change it, so a canvas cannot be added to it", "role", "", nil, "")
		return ws, false
	}
	if ws.ArchivedAt != nil {
		h.refuse(w, http.StatusConflict, "this workstream is archived, so a canvas cannot be added to it", "archived", "", nil, "")
		return ws, false
	}
	return ws, true
}

// newCanvasRecord is the record of a canvas v is making, owned by owner (v
// when nil) and shared as asked. Making one for a team needs being in it.
func (h *Handler) newCanvasRecord(w http.ResponseWriter, v Viewer, owner *api.WorkstreamOwner, shares []factory.Share, private bool) (factory.OrgCanvas, bool) {
	o := api.WorkstreamOwner{Kind: api.OwnerPerson, ID: v.Handle}
	if owner != nil {
		var err error
		if o, err = h.cleanOwner(*owner); h.workstreamRefused(w, err) {
			return factory.OrgCanvas{}, false
		}
		if !v.Solo && !(o.Kind == api.OwnerPerson && o.ID == v.Handle) && !(o.Kind == api.OwnerTeam && v.Teams[o.ID]) {
			h.refuse(w, http.StatusForbidden, "you can make a canvas for yourself or for a team you are in", "role", "", nil, "")
			return factory.OrgCanvas{}, false
		}
	}
	clean, err := h.cleanShares(shares, o)
	if h.workstreamRefused(w, err) {
		return factory.OrgCanvas{}, false
	}
	return factory.OrgCanvas{Owner: o, Shares: clean, Private: private, CreatedBy: v.Handle, CreatedAt: h.now().UTC(), UpdatedBy: v.Handle}, true
}

func (h *Handler) saveNewCanvas(w http.ResponseWriter, r *http.Request, c factory.OrgCanvas, v Viewer, status int, visibility, label string) {
	st, p := h.config.Store, v.acc.rules()
	var err error
	if visibility == acl.Org || c.AgentCreated {
		row := store.Resource{Resource: Ref{Kind: ItemCanvas, ID: c.ID}, Parent: h.canvasItem(c).Parent,
			Owner: accessSubject(c.Owner.Kind, c.Owner.ID), CreatedBy: accessPrincipal(v), Label: label,
			Visibility: visibility, CreatedAt: c.CreatedAt}
		if c.Private {
			row.Visibility = acl.Private
		}
		var grant *acl.Grant
		if visibility == acl.Org {
			grant = orgDefaultGrant(p, row.Resource, row.CreatedAt)
		}
		err = st.RegisterCanvas(c, row, grant, p.Rev)
	} else {
		_, err = st.EditCanvases(func(all factory.OrgCanvases) (bool, error) {
			all[c.ID] = c
			return true, nil
		})
	}
	if h.accessFailed(w, err) {
		if _, exists, lookupErr := st.Canvas(c.ID); lookupErr == nil && !exists && canvasIDShape.MatchString(c.ID) {
			_ = os.RemoveAll(filepath.Join(h.config.Canvas.Root, c.ID))
		}
		return
	}
	h.publishCanvas(r.Context(), api.EventCanvasChanged, nil, c, v.Handle)
	if visibility == acl.Org {
		v.acc = h.access()
	}
	h.writeCanvas(w, r, status, c, v)
}

func (h *Handler) patchCanvas(w http.ResponseWriter, r *http.Request) {
	var body api.CanvasPatch
	if !h.readCanvasBody(w, r, 64<<10, &body) {
		return
	}
	verb := factory.RoleEdit
	if body.Workstream != nil {
		verb = acl.VerbShare
	}
	if body.Trashed != nil {
		verb = acl.VerbManage
	}
	c, v, ok := h.findCanvas(w, r, verb)
	if !ok {
		return
	}
	if body.Workstream != nil && strings.TrimSpace(*body.Workstream) != c.Workstream {
		if !can(v, h.canvasItem(c), acl.VerbShare) {
			h.refuse(w, http.StatusForbidden, canvasRefusal(acl.VerbShare), "role", "", nil, "")
			return
		}
		if c, ok = h.moveCanvasWorkstream(w, r, c, v, strings.TrimSpace(*body.Workstream)); !ok {
			return
		}
	}
	var ops []map[string]any
	if body.Title != nil {
		if err := plainWords("title", *body.Title, 1, workstreamNameMost); h.workstreamRefused(w, err) {
			return
		}
		ops = append(ops, map[string]any{"t": "meta", "key": "title", "value": strings.TrimSpace(*body.Title)})
	}
	if body.Trashed != nil {
		value := ""
		if *body.Trashed {
			value = h.now().UTC().Format("2006-01-02T15:04:05.000Z")
		}
		ops = append(ops, map[string]any{"t": "meta", "key": "trashed", "value": value})
	}
	if len(ops) > 0 {
		var out api.CanvasOps
		if h.canvasFailed(w, h.rpc(r.Context(), c.ID, map[string]any{"cmd": "apply", "actor": canvasActor(v), "ops": ops}, &out)) {
			return
		}
		c = h.touchCanvas(c, v)
		h.publishCanvasSeq(api.EventCanvasChanged, c, v.Handle, out.Seq)
	}
	if body.Trashed != nil {
		h.publishCanvasFiles(c, v.Handle, *body.Trashed)
	}
	h.writeCanvas(w, r, http.StatusOK, c, v)
}

// moveCanvasWorkstream puts c in workstream id, or takes it out of the one it
// is in when id is "". Taking it out leaves it owned by the workstream's
// owner, as it was made, with only its own shares.
func (h *Handler) moveCanvasWorkstream(w http.ResponseWriter, r *http.Request, c factory.OrgCanvas, v Viewer, id string) (factory.OrgCanvas, bool) {
	before := c
	owner := c.Owner
	if id != "" {
		ws, ok := h.canvasWorkstream(w, r, v, id)
		if !ok {
			return c, false
		}
		owner = ws.Owner
	} else if it := h.canvasItem(c); c.Workstream != "" {
		owner = it.Owner
	}
	saved, err := h.config.Store.EditCanvases(func(all factory.OrgCanvases) (bool, error) {
		cur, ok := all[c.ID]
		if !ok {
			return false, os.ErrNotExist
		}
		cur.Workstream, cur.Owner, cur.UpdatedBy = id, owner, v.Handle
		if id != "" {
			cur.Private = false
		}
		all[c.ID] = cur
		return true, nil
	})
	if h.failed(w, err) {
		return c, false
	}
	c = saved[c.ID]
	h.publishCanvas(r.Context(), api.EventCanvasChanged, &before, c, v.Handle)
	return c, true
}

func (h *Handler) deleteCanvas(w http.ResponseWriter, r *http.Request) {
	c, v, ok := h.findCanvas(w, r, acl.VerbManage)
	if !ok {
		return
	}
	nodes := h.nodesBeforeRemoval(r.Context(), c.ID)
	_, err := h.config.Store.EditCanvases(func(all factory.OrgCanvases) (bool, error) {
		delete(all, c.ID)
		return true, nil
	})
	if h.failed(w, err) {
		return
	}
	// The record is gone first, so nobody can reach the folder while it is
	// being removed; a folder that cannot be removed is only disk.
	_ = os.RemoveAll(filepath.Join(h.config.Canvas.Root, c.ID))
	h.dropCanvasDocs(c.ID, nodes, nil)
	h.publishCanvasAudience(r.Context(), api.EventCanvasRemoved, c.ID, v.Handle, v.acc.audienceOf(h.canvasItem(c)))
	h.publishCanvasFiles(c, v.Handle, true)
	w.WriteHeader(http.StatusNoContent)
}

// setCanvasShares sets a canvas's owner, shares and private in one save.
// With expect (api.FeatureOrgSharesExpect) the save is held to the canvas's
// stored grants in its own transaction, as setWorkstreamShares is: a hand-over
// that takes away a share a grant replaced lands only while that exact grant
// stands, else 412 and nothing is saved.
func (h *Handler) setCanvasShares(w http.ResponseWriter, r *http.Request) {
	var body api.CanvasSharesPut
	// A share list fits in 64 KiB; expect may name every grant the canvas
	// holds (the engine relays up to api.AccessBatchRowsMost ids, 28 bytes
	// each), so the body may be as large as any JSON route's.
	if !h.readCanvasBody(w, r, 1<<20, &body) {
		return
	}
	c, v, ok := h.findCanvas(w, r, acl.VerbShare)
	if !ok {
		return
	}
	it := h.canvasItem(c)
	if v.acc.rules().Sharing.Who == acl.OwnerOnly && !v.owns(it) && !v.Solo {
		h.fail(w, http.StatusForbidden, "only the owner can share this canvas")
		return
	}
	present, exactly, ok := h.readGrantExpects(w, body.Expect, false)
	if !ok {
		return
	}
	before := v.acc.audienceOf(it)
	owner := c.Owner
	if body.Owner != nil {
		var err error
		if owner, err = h.cleanOwner(*body.Owner); h.workstreamRefused(w, err) {
			return
		}
	}
	shares, err := h.cleanShares(body.Shares, owner)
	if h.workstreamRefused(w, err) {
		return
	}
	edit := func(all factory.OrgCanvases) (bool, error) {
		cur, ok := all[c.ID]
		if !ok {
			return false, os.ErrNotExist
		}
		cur.Owner, cur.Shares, cur.UpdatedBy = owner, shares, v.Handle
		if body.Private != nil {
			cur.Private = *body.Private
		}
		all[c.ID] = cur
		return true, nil
	}
	var saved factory.OrgCanvases
	if len(body.Expect) > 0 {
		held := store.AccessBatch{Resource: Ref{Kind: ItemCanvas, ID: c.ID}, PolicyRev: v.acc.rules().Rev, Now: h.clock, Present: present, Exactly: exactly}
		saved, err = h.config.Store.EditCanvasesExpecting(held, edit)
	} else {
		saved, err = h.config.Store.EditCanvases(edit)
	}
	if h.expectRefused(w, err) || h.failed(w, err) {
		return
	}
	c = saved[c.ID]
	audience := acl.Union(before, h.audienceOf(h.canvasItem(c)))
	h.publishCanvasAudience(r.Context(), api.EventCanvasChanged, c.ID, v.Handle, audience)
	v.acc = h.access()
	if !can(v, h.canvasItem(c), factory.RoleView) {
		// They gave it away and kept nothing: it is gone for them.
		h.publishCanvasAudience(r.Context(), api.EventCanvasRemoved, c.ID, v.Handle, before)
		w.WriteHeader(http.StatusNoContent)
		return
	}
	h.writeCanvas(w, r, http.StatusOK, c, v)
}

// cleanCanvasOps checks a client's batch and stamps it as v: an op that only
// canvas-core or this server may write is refused, and a hand (a lease) is
// always the caller's own. handsOnly is whether every op takes or lets go of
// a hand, which a commenter may do.
func cleanCanvasOps(raw []json.RawMessage, v Viewer, now time.Time) (ops []map[string]any, handsOnly bool, err error) {
	if len(raw) == 0 {
		return nil, false, invalidf("send at least one op")
	}
	if len(raw) > 2000 {
		return nil, false, invalidf("send at most 2000 ops at a time")
	}
	handsOnly = true
	me := canvasActor(v)
	for i, one := range raw {
		var op map[string]any
		if err := json.Unmarshal(one, &op); err != nil || op == nil {
			return nil, false, invalidf("op %d is not a JSON object", i+1)
		}
		t, _ := op["t"].(string)
		switch t {
		case "put", "patch", "move", "del", "token", "version", "mark", "item", "cells":
			handsOnly = false
			if props, ok := op["props"].(map[string]any); ok && t == "put" && op["type"] == "version" {
				props["by"] = me
			}
			if shape, ok := op["shape"].(map[string]any); ok && t == "mark" {
				if _, err := ownCanvasMarkAuthor(shape, me); err != nil {
					return nil, false, invalidf("op %d: %s", i+1, err.Error())
				}
			}
		case "meta":
			handsOnly = false
			key, _ := op["key"].(string)
			if key == "picture-tries-shared" {
				value, ok := op["value"].(string)
				if !ok || (value != "" && value != "on") {
					return nil, false, invalidf("op %d: picture tries sharing is on or off", i+1)
				}
				op["key"] = "picture-tries-shared:" + me
			}
			if slicesContains(canvasReservedMeta, key) || hasAnyPrefix(key, canvasReservedMetaPrefixes) {
				return nil, false, invalidf("op %d: %q is not a key a person sets on a canvas", i+1, key)
			}
		case "lease":
			if a, _ := op["actor"].(string); a != "" && a != me {
				return nil, false, invalidf("op %d: a hand is your own; leave actor empty", i+1)
			}
			op["actor"] = me
			if until, _ := op["until"].(string); until == "hand" {
				op["until"] = now.Add(canvasHandSecs * time.Second).UTC().Format("2006-01-02T15:04:05.000Z")
			}
		default:
			// member, wait, proposal and suggest are agents' and canvas-core's
			// own: who is on a canvas is its owner and shares, here.
			return nil, false, invalidf("op %d: %q is not an op a person sends", i+1, t)
		}
		ops = append(ops, op)
	}
	return ops, handsOnly, nil
}

// deletesNodes is whether a cleaned batch deletes any node.
func deletesNodes(ops []map[string]any) bool {
	for _, op := range ops {
		if op["t"] == "del" {
			return true
		}
	}
	return false
}

func slicesContains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

func hasAnyPrefix(s string, prefixes []string) bool {
	for _, p := range prefixes {
		if strings.HasPrefix(s, p) {
			return true
		}
	}
	return false
}

func (h *Handler) applyCanvasOps(w http.ResponseWriter, r *http.Request) {
	h.writeCanvasOps(w, r, false)
}

func (h *Handler) applyCheckedCanvasOps(w http.ResponseWriter, r *http.Request) {
	h.writeCanvasOps(w, r, true)
}

func (h *Handler) writeCanvasOps(w http.ResponseWriter, r *http.Request, checked bool) {
	var body struct {
		BaseSeq        *int64            `json:"base_seq"`
		Ops            []json.RawMessage `json:"ops"`
		ExpectedSigner string            `json:"expected_signer"`
	}
	if !h.readCanvasBody(w, r, canvasOpsMost, &body) {
		return
	}
	// The role a batch needs depends on what is in it; view is checked
	// first so an unseen canvas answers 404 whatever was sent.
	c, v, ok := h.findCanvas(w, r, factory.RoleView)
	if !ok {
		return
	}
	// A hand's until is read by canvas-core against the wall clock, so it is
	// stamped from the wall clock too, never the server's test clock.
	ops, handsOnly, err := cleanCanvasOps(body.Ops, v, time.Now())
	if h.workstreamRefused(w, err) {
		return
	}
	verb := factory.RoleEdit
	if handsOnly && !checked {
		verb = factory.RoleComment
	}
	item := h.canvasItem(c)
	if !can(v, item, verb) {
		h.refuse(w, http.StatusForbidden, canvasRefusal(verb), "role", "", nil, "")
		return
	}
	hasComments := slices.ContainsFunc(ops, func(op map[string]any) bool { return op["t"] == "mark" })
	if hasComments && !can(v, item, factory.RoleComment) {
		h.refuse(w, http.StatusForbidden, canvasRefusal(factory.RoleComment), "role", "", nil, "")
		return
	}
	if v.Handle == "" {
		h.fail(w, http.StatusForbidden, "sign in to change a canvas")
		return
	}
	if checked && body.ExpectedSigner != "" && body.ExpectedSigner != v.Handle {
		h.refuse(w, http.StatusConflict, "The signed-in account changed. Draft the edit again.", "caller_changed", "", nil, "")
		return
	}
	if checked && (body.BaseSeq == nil || *body.BaseSeq < 0) {
		h.fail(w, http.StatusBadRequest, "send the reviewed base_seq, zero or more")
		return
	}
	var baseSeq int64
	if body.BaseSeq != nil {
		baseSeq = *body.BaseSeq
	}
	var out struct {
		api.CanvasOps
		Conflict *struct {
			Message string            `json:"message"`
			Frame   string            `json:"frame"`
			Holder  string            `json:"holder"`
			Seq     int64             `json:"seq"`
			Ops     []json.RawMessage `json:"ops"`
		} `json:"conflict"`
	}
	var before map[string]bool
	if deletesNodes(ops) {
		before = h.nodesBeforeRemoval(r.Context(), c.ID)
	}
	apply := map[string]any{"cmd": "viewer_apply", "viewer": canvasActor(v), "actor": canvasActor(v), "base_seq": baseSeq, "ops": ops}
	if checked {
		apply["cmd"] = "viewer_apply_checked"
	}
	if hasComments {
		// Who wrote the batch's marks, said by the server (ownCanvasMarkAuthor).
		apply["author"] = canvasActor(v)
	}
	err = h.rpc(r.Context(), c.ID, apply, &out)
	var rpcError *canvasrpc.Error
	if checked && errors.As(err, &rpcError) && rpcError.Code == "usage" && strings.HasPrefix(rpcError.Message, "rpc has no cmd ") {
		h.refuse(w, http.StatusConflict, "Update the organization’s Canvas service to apply reviewed edits.", api.CanvasCheckedUnsupported, "", nil, "")
		return
	}
	if h.canvasFailed(w, err) {
		return
	}
	if k := out.Conflict; k != nil {
		h.write(w, http.StatusConflict, api.CanvasConflict{Error: k.Message, Reason: "conflict", Frame: k.Frame, Holder: k.Holder, Seq: k.Seq, Ops: nonNil(k.Ops), RequestID: requestID()})
		return
	}
	if !handsOnly {
		c = h.touchCanvas(c, v)
	}
	if hasComments {
		h.keepCanvasOpComments(c, v, out.Ops)
	}
	h.publishCanvasSeq(api.EventCanvasChanged, c, v.Handle, out.Seq)
	h.dropRemovedNodes(r.Context(), c.ID, before)
	out.Ops = nonNil(out.Ops)
	h.write(w, http.StatusOK, out.CanvasOps)
}

// touchCanvas records v as the canvas's last writer. A record that cannot be
// saved loses only that name: the change itself is in the canvas.
func (h *Handler) touchCanvas(c factory.OrgCanvas, v Viewer) factory.OrgCanvas {
	if c.UpdatedBy == v.Handle {
		return c
	}
	saved, err := h.config.Store.EditCanvases(func(all factory.OrgCanvases) (bool, error) {
		cur, ok := all[c.ID]
		if !ok {
			return false, nil
		}
		cur.UpdatedBy = v.Handle
		all[c.ID] = cur
		return true, nil
	})
	if err == nil {
		if cur, ok := saved[c.ID]; ok {
			return cur
		}
	}
	return c
}

func (h *Handler) createCanvasVersion(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Label string `json:"label"`
	}
	if r.ContentLength != 0 && !h.readCanvasBody(w, r, 16<<10, &body) {
		return
	}
	c, v, ok := h.findCanvas(w, r, factory.RoleEdit)
	if !ok {
		return
	}
	if err := plainWords("label", body.Label, 0, workstreamNameMost); h.workstreamRefused(w, err) {
		return
	}
	raw, err := h.config.Canvas.Raw(r.Context(), c.ID, map[string]any{"cmd": "version", "actor": canvasActor(v), "label": strings.TrimSpace(body.Label)})
	if h.canvasFailed(w, err) {
		return
	}
	var ver struct {
		Seq int64 `json:"seq"`
	}
	_ = json.Unmarshal(raw, &ver)
	h.publishCanvasSeq(api.EventCanvasChanged, c, v.Handle, ver.Seq)
	h.write(w, http.StatusCreated, raw)
}

func (h *Handler) restoreCanvas(w http.ResponseWriter, r *http.Request) {
	c, v, ok := h.findCanvas(w, r, factory.RoleEdit)
	if !ok {
		return
	}
	var out api.CanvasOps
	before := h.nodesBeforeRemoval(r.Context(), c.ID)
	if h.canvasFailed(w, h.rpc(r.Context(), c.ID, map[string]any{"cmd": "viewer_restore", "viewer": canvasActor(v), "actor": canvasActor(v), "version": r.PathValue("vid")}, &out)) {
		return
	}
	c = h.touchCanvas(c, v)
	h.publishCanvasSeq(api.EventCanvasChanged, c, v.Handle, out.Seq)
	h.dropRemovedNodes(r.Context(), c.ID, before)
	out.Ops = nonNil(out.Ops)
	h.write(w, http.StatusOK, out)
}

func (h *Handler) createCanvasMark(w http.ResponseWriter, r *http.Request) {
	var mark struct {
		Frame *string         `json:"frame,omitempty"`
		Node  *string         `json:"node,omitempty"`
		Shape json.RawMessage `json:"shape,omitempty"`
		Text  string          `json:"text"`
	}
	if !h.readCanvasBody(w, r, 256<<10, &mark) {
		return
	}
	c, v, ok := h.findCanvas(w, r, factory.RoleComment)
	if !ok {
		return
	}
	// A thread is resolved by a mark that may carry no words of its own
	// (canvas_comments.go); every other mark made here is a comment.
	if part, thread, _ := canvasCommentOf(mark.Shape); strings.TrimSpace(mark.Text) == "" && (part != canvasCommentResolved || thread == "") {
		h.fail(w, http.StatusBadRequest, "a comment needs words")
		return
	}
	if v.Handle == "" {
		h.fail(w, http.StatusForbidden, "sign in to comment on a canvas")
		return
	}
	var err error
	if mark.Shape, err = ownCanvasMarkShape(mark.Shape, canvasActor(v)); h.workstreamRefused(w, err) {
		return
	}
	raw, err := h.config.Canvas.Raw(r.Context(), c.ID, h.canvasMarkRequest(v, c, mark))
	if h.canvasFailed(w, err) {
		return
	}
	var saved canvasMark
	if json.Unmarshal(raw, &saved) == nil {
		h.keepCanvasComments(c, v, []canvasMark{saved})
	}
	h.publishCanvasSeq(api.EventCanvasChanged, c, v.Handle, 0)
	h.write(w, http.StatusCreated, raw)
}

// canvasMarkRequest is the canvas-core request that writes mark on c as v.
//
// "author" is who wrote it, from the caller this server authenticated
// (ownCanvasMarkAuthor). "commenter" says the caller may comment on the canvas
// and not change it: canvas-core then lets them resolve a thread they started
// and nobody else's, where someone who can change the canvas resolves any. It
// is left out for a caller who can change the canvas.
func (h *Handler) canvasMarkRequest(v Viewer, c factory.OrgCanvas, mark any) map[string]any {
	req := map[string]any{"cmd": "viewer_mark", "viewer": canvasActor(v), "actor": canvasActor(v), "author": canvasActor(v), "mark": mark}
	if !can(v, h.canvasItem(c), factory.RoleEdit) {
		req["commenter"] = true
	}
	return req
}

func (h *Handler) putCanvasAsset(w http.ResponseWriter, r *http.Request) {
	c, v, ok := h.findCanvas(w, r, factory.RoleEdit)
	if !ok {
		return
	}
	sha := r.PathValue("sha")
	if !canvasSha.MatchString(sha) {
		h.fail(w, http.StatusBadRequest, "an asset is named by the sha256 of its bytes, hex")
		return
	}
	data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, canvasAssetMost))
	if err != nil {
		h.fail(w, http.StatusRequestEntityTooLarge, "an asset is at most 25 MB")
		return
	}
	mimeType, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
	raw, err := h.storeCanvasAsset(r.Context(), c.ID, api.CanvasAsset{Sha: sha, Data: data, Type: mimeType, Name: r.URL.Query().Get("name")})
	if h.canvasFailed(w, err) {
		return
	}
	h.publishCanvasSeq(api.EventCanvasChanged, c, v.Handle, 0)
	h.write(w, http.StatusOK, raw)
}

// storeCanvasAsset hands a's bytes to canvas-core through a file in the
// canvas root (rpc takes paths, never bytes), checked against its sha.
func (h *Handler) storeCanvasAsset(ctx context.Context, id string, a api.CanvasAsset) (json.RawMessage, error) {
	path, done, err := h.canvasTemp(a)
	if err != nil {
		return nil, err
	}
	defer done()
	return h.config.Canvas.Raw(ctx, id, map[string]any{"cmd": "asset_put", "path": path, "sha": a.Sha, "name": a.Name, "mime": a.Type})
}

// canvasTemp writes a's bytes to a file canvas-core can read, after checking
// they are what a.Sha says. done removes it.
func (h *Handler) canvasTemp(a api.CanvasAsset) (string, func(), error) {
	sum := sha256.Sum256(a.Data)
	if a.Sha != "" && hex.EncodeToString(sum[:]) != a.Sha {
		return "", nil, &canvasrpc.Error{Code: "invalid", Message: "the asset's bytes do not hash to its sha; send it again"}
	}
	dir := filepath.Join(h.config.Canvas.Root, ".incoming")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", nil, err
	}
	f, err := os.CreateTemp(dir, "asset-*")
	if err != nil {
		return "", nil, err
	}
	_, werr := f.Write(a.Data)
	cerr := f.Close()
	done := func() { _ = os.Remove(f.Name()) }
	if werr != nil || cerr != nil {
		done()
		return "", nil, errors.Join(werr, cerr)
	}
	return f.Name(), done, nil
}

// importCanvas moves a Personal canvas in: canvas-core makes a new canvas of
// its snapshot, written by the importer, with its assets stored first. The
// same laptop canvas moved twice by the same person answers the first.
func (h *Handler) importCanvas(w http.ResponseWriter, r *http.Request) {
	v, err := h.itemViewer(r)
	if h.failed(w, err) {
		return
	}
	if v.Handle == "" {
		h.fail(w, http.StatusForbidden, "sign in to move a canvas in")
		return
	}
	var body api.CanvasImport
	if !h.readCanvasBody(w, r, canvasImportMost, &body) {
		return
	}
	local := strings.TrimSpace(body.FromLocalID)
	if local == "" || len(local) > 128 {
		h.fail(w, http.StatusBadRequest, "from_local_id is the canvas's id on your computer")
		return
	}
	if len(body.Snapshot) == 0 || body.Snapshot[0] != '{' {
		h.fail(w, http.StatusBadRequest, "snapshot is the canvas as canvas-core shows it")
		return
	}
	if body.Title != "" {
		if err := plainWords("title", body.Title, 1, workstreamNameMost); h.workstreamRefused(w, err) {
			return
		}
	}
	from := v.Handle + "/" + local
	all, err := h.config.Store.Canvases()
	if h.failed(w, err) {
		return
	}
	for _, c := range all {
		if c.FromLocal == from && can(v, h.canvasItem(c), factory.RoleView) {
			h.writeCanvas(w, r, http.StatusOK, c, v)
			return
		}
	}
	c, ok := h.newCanvasRecord(w, v, body.Owner, body.Shares, body.Private)
	if !ok {
		return
	}
	c.FromLocal = from
	// Never null: canvas-core reads "assets" as a list, and a canvas with no
	// pictures (most of them) was refused as "bad JSON … expected a sequence".
	assets := make([]map[string]any, 0, len(body.Assets))
	for _, a := range body.Assets {
		if !canvasSha.MatchString(a.Sha) || len(a.Data) > canvasAssetMost {
			h.fail(w, http.StatusBadRequest, "each asset is its sha256 and at most 25 MB of bytes")
			return
		}
		path, done, err := h.canvasTemp(a)
		if h.canvasFailed(w, err) {
			return
		}
		defer done()
		assets = append(assets, map[string]any{"path": path, "name": a.Name, "mime": a.Type})
	}
	var created struct {
		ID string `json:"id"`
	}
	req := map[string]any{"cmd": "import", "actor": canvasActor(v), "title": strings.TrimSpace(body.Title), "snapshot": body.Snapshot, "assets": assets}
	if h.canvasFailed(w, h.rpc(r.Context(), "", req, &created)) {
		return
	}
	c.ID = created.ID
	h.saveNewCanvas(w, r, c, v, http.StatusCreated, acl.Owner, "")
}

// ── events ──

// canvasLive is a canvas event as kept: what is sent, and who may hear it.
type canvasLive struct {
	api.CanvasEvent
	itemAudience
}

// publishCanvas records one canvas event at its current seq. before, when
// given, joins its audience, so someone a change took the canvas from still
// hears to drop it.
func (h *Handler) publishCanvas(ctx context.Context, kind string, before *factory.OrgCanvas, after factory.OrgCanvas, by string) {
	items := []Item{h.canvasItem(after)}
	if before != nil {
		items = append(items, h.canvasItem(*before))
	}
	h.publishCanvasAudience(ctx, kind, after.ID, by, h.audienceOf(items...))
}

func (h *Handler) publishCanvasAudience(ctx context.Context, kind, id, by string, audience itemAudience) {
	var seq int64
	if kind != api.EventCanvasRemoved && h.config.Canvas != nil {
		var s struct {
			Seq int64 `json:"seq"`
		}
		if h.config.Canvas.Call(ctx, id, map[string]any{"cmd": "summary"}, &s) == nil {
			seq = s.Seq
		}
	}
	h.canvasFrames.forget(id)
	e := canvasLive{CanvasEvent: api.CanvasEvent{Kind: kind, ID: id, Seq: seq, By: by}, itemAudience: audience}
	_ = live.Append(h.eventRoot(), live.New(kind, 0, e))
}

// publishCanvasSeq is publishCanvas for a write that already knows its seq
// (0 reads it).
func (h *Handler) publishCanvasSeq(kind string, c factory.OrgCanvas, by string, seq int64) {
	if seq == 0 {
		h.publishCanvas(context.Background(), kind, nil, c, by)
		return
	}
	h.canvasFrames.forget(c.ID)
	e := canvasLive{CanvasEvent: api.CanvasEvent{Kind: kind, ID: c.ID, Seq: seq, By: by}, itemAudience: h.audienceOf(h.canvasItem(c))}
	_ = live.Append(h.eventRoot(), live.New(kind, 0, e))
}

// canvasEventForViewer is a canvas event when this caller could view the
// canvas before or after the change, sent without its audience.
func (h *Handler) canvasEventForViewer(r *http.Request, e live.Event) (live.Event, bool) {
	var stored canvasLive
	if json.Unmarshal(e.Data, &stored) != nil || stored.ID == "" {
		return e, false
	}
	v, err := h.itemViewer(r)
	if err != nil || !v.hears(stored.itemAudience) {
		return e, false
	}
	data, err := json.Marshal(stored.CanvasEvent)
	if err != nil {
		return e, false
	}
	e.Data = data
	return e, true
}

// publishCanvasFiles tells an open Files list to read its canvas links again
// after trash, restore or permanent removal, without changing those links.
func (h *Handler) publishCanvasFiles(c factory.OrgCanvas, by string, gone bool) {
	if c.Workstream == "" {
		return
	}
	ws, ok, err := h.config.Store.Workstream(c.Workstream)
	if err != nil || !ok {
		return
	}
	files, err := h.config.Store.WorkstreamFiles(ws.ID)
	if err != nil {
		return
	}
	audience := h.audienceOf(canvasItemIn(c, ws))
	for _, f := range files {
		if f.CanvasID == c.ID {
			h.publishWorkstreamPartTo(ws, api.PartFiles, f.ID, by, f.Rev, gone, &audience)
		}
	}
}
