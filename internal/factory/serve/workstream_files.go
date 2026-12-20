package serve

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log"
	"mime"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/Agent-Field/codeaf/internal/cell"
	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/acl"
	"github.com/Agent-Field/codeaf/internal/factory/api"
	"github.com/Agent-Field/codeaf/internal/factory/live"
	"github.com/Agent-Field/codeaf/internal/factory/store"
)

// ── A WORKSTREAM'S FILES ───────────────────────────────────────────────────
//
// Files is a workstream's shared drive (api/workstream_files.go has the wire,
// factory/workstream_file.go the shape). A file POINTS at what it holds — a
// page, a canvas, an upload's bytes, an address, another file — so the
// routes here keep only where it sits, what it is called and who made it.
// The rules are the workstream's: you read the files of one you can see, and
// you change the files of one you can write and that is not archived.
//
// THE FOLD. A workstream made before Files existed kept pages, sources and
// canvases. The first read of its files folds every one of them in as a file
// pointing at it, and gives a workstream with no decisions page a Decisions
// document; nothing is copied and nothing is lost. Every later read folds in
// a page, source or canvas an older client added through its own route, so
// the two kinds of client never see different drives.

// The most an upload may be, and the most a request carrying one may be once
// base64 and JSON have grown it.
const (
	uploadMost     = 25 << 20
	uploadBodyMost = 36 << 20
	fileNameMost   = 300
)

var (
	errFileFolder   = workstreamInvalid("that folder is not one of this workstream's folders")
	errFileUnder    = workstreamInvalid("a folder cannot move into itself or a folder inside it")
	errFileNotGone  = workstreamInvalid("that file is not in Recently deleted")
	errFileKind     = workstreamInvalid("kind is one of folder, document, canvas, upload, link, repo or shortcut")
	errFileTarget   = workstreamInvalid("a shortcut names a file in a workstream you can see")
	errFileCanvas   = workstreamInvalid("canvas_id names a canvas made inside this workstream")
	errUploadTooBig = workstreamInvalid("an upload may be at most 25 MiB")
)

func (h *Handler) workstreamFileRoutes() {
	h.route("/v1/workstreams/{id}/files", map[string]http.HandlerFunc{http.MethodGet: h.listWorkstreamFiles, http.MethodPost: h.createWorkstreamFile})
	h.route("/v1/workstreams/{id}/files/organize", map[string]http.HandlerFunc{http.MethodPost: h.organizeWorkstreamFiles})
	h.route("/v1/workstreams/{id}/files/move", map[string]http.HandlerFunc{http.MethodPost: h.moveWorkstreamFiles})
	h.route("/v1/workstreams/{id}/files/{fid}", map[string]http.HandlerFunc{http.MethodPatch: h.patchWorkstreamFile, http.MethodDelete: h.deleteWorkstreamFile})
	h.route("/v1/workstreams/{id}/files/{fid}/restore", map[string]http.HandlerFunc{http.MethodPost: h.restoreWorkstreamFile})
	h.read("/v1/workstreams/{id}/files/{fid}/output", h.resolveOrganizedOutput)
	h.route("/v1/workstreams/{id}/files/{fid}/content", map[string]http.HandlerFunc{http.MethodGet: h.workstreamFileContent})
}

// fileForClient removes job task links the viewer cannot follow.
func (h *Handler) fileForClient(r *http.Request, file factory.WorkstreamFile) factory.WorkstreamFile {
	if h.mode() == api.FactorySolo {
		return file
	}
	r = h.withJobSight(r)
	if job, ok := factory.IsJobTask(file.FromTask); ok && !h.jobIDReadable(r, job) {
		file.FromTask = ""
	}
	file.UsedBy = slices.DeleteFunc(slices.Clone(file.UsedBy), func(id string) bool {
		job, ok := factory.IsJobTask(id)
		return ok && !h.jobIDReadable(r, job)
	})
	return file
}

func (h *Handler) filesForClient(r *http.Request, files []factory.WorkstreamFile) []factory.WorkstreamFile {
	r = h.withJobSight(r)
	out := slices.Clone(files)
	for i, file := range out {
		out[i] = h.fileForClient(r, file)
	}
	return out
}

func (h *Handler) filesBodyForClient(r *http.Request, out api.WorkstreamFiles) api.WorkstreamFiles {
	r = h.withJobSight(r)
	out.Files = h.filesForClient(r, out.Files)
	out.Deleted = h.filesForClient(r, out.Deleted)
	if out.From != nil {
		from := *out.From
		from.Files = h.filesForClient(r, from.Files)
		out.From = &from
	}
	return out
}

// fileRefused writes the refusal a file change ended with.
func (h *Handler) fileRefused(w http.ResponseWriter, err error) bool {
	switch {
	case errors.Is(err, store.ErrFileStale):
		h.fail(w, http.StatusPreconditionFailed, err.Error())
	case errors.Is(err, store.ErrFileGone):
		h.fail(w, http.StatusNotFound, err.Error())
	default:
		return h.partRefused(w, err)
	}
	return true
}

// ── the fold ──

// foldFiles is ws's files with everything it kept before Files folded in,
// and anything deleted longer ago than [factory.FileKeptDeleted] let go.
func (h *Handler) foldFiles(ws factory.OrgWorkstream) (map[string]factory.WorkstreamFile, error) {
	return h.foldFilesWithCanvasTitle(ws, func(id string) (string, error) { return h.canvasTitle(id), nil })
}

func (h *Handler) foldListingFiles(ctx context.Context, ws factory.OrgWorkstream, listing *fileListing) (map[string]factory.WorkstreamFile, error) {
	return h.foldFilesWithCanvasTitle(ws, func(id string) (string, error) {
		summary := h.fileSummary(ctx, listing, id)
		return summary.title, ctx.Err()
	})
}

func (h *Handler) foldFilesWithCanvasTitle(ws factory.OrgWorkstream, titleOf func(string) (string, error)) (map[string]factory.WorkstreamFile, error) {
	st := h.config.Store
	now := h.clock().UTC()
	seeded, err := st.FilesSeeded(ws.ID)
	if err != nil {
		return nil, err
	}
	// It makes NO Decisions document. The decisions are the workstream's own
	// kept list, drawn as its Decisions row (screen 12); a second, empty page
	// of that name was one more thing called Decisions that every chat opened
	// and found blank (live E6b, B4).

	var purged []factory.WorkstreamFile
	files, err := st.EditWorkstreamFiles(ws.ID, now.Format(time.RFC3339Nano), func(files map[string]factory.WorkstreamFile) ([]string, bool, error) {
		// Use the backing records current under the file writer lock. A
		// concurrent fold can never recreate a file Organize just moved.
		current, ok, err := st.Workstream(ws.ID)
		if err != nil {
			return nil, false, err
		}
		if !ok {
			return nil, false, errWorkstreamGone
		}
		ws = current
		all, err := st.Canvases()
		if err != nil {
			return nil, false, err
		}
		var canvases []factory.OrgCanvas
		for _, c := range all {
			if c.Workstream == ws.ID {
				canvases = append(canvases, c)
			}
		}
		slices.SortFunc(canvases, func(a, b factory.OrgCanvas) int { return a.CreatedAt.Compare(b.CreatedAt) })

		var changed []string
		pages, sources, canvasRefs := map[string]bool{}, map[string]bool{}, map[string]bool{}
		for id, f := range files {
			if f.DeletedAt != nil && now.Sub(*f.DeletedAt) > factory.FileKeptDeleted {
				purged = append(purged, f)
				delete(files, id)
				changed = append(changed, id)
				continue
			}
			pages[f.PageID], sources[f.Source], canvasRefs[f.CanvasID] = true, true, true
		}
		for _, f := range purged {
			// A purged document's page goes with it below; it must not be
			// folded back in by this same read.
			pages[f.PageID] = true
		}
		add := func(f factory.WorkstreamFile) {
			if _, ok := files[f.ID]; ok {
				return
			}
			f.WS = ws.ID
			if f.CreatedAt.IsZero() {
				f.CreatedAt = f.ChangedAt
			}
			files[f.ID] = f
			changed = append(changed, f.ID)
		}
		// Pages that hold pages become folders, so the nesting is kept.
		hasChildren := map[string]bool{}
		for _, p := range ws.Pages {
			if p.Parent != "" {
				hasChildren[p.Parent] = true
			}
		}
		byID := map[string]factory.WorkstreamPage{}
		for _, p := range ws.Pages {
			byID[p.ID] = p
		}
		folderOf := func(p factory.WorkstreamPage) string {
			if p.Parent != "" && byID[p.Parent].ID != "" {
				return "fd_" + p.Parent
			}
			return ""
		}
		for _, p := range ws.Pages {
			if pages[p.ID] {
				continue
			}
			// An Overview nobody has written is not a file yet (walkthrough
			// #10, #62): a new project read "Files 1", an empty page credited
			// "Made by you". The project's Overview tab still offers it.
			if p.Kind == "overview" && strings.TrimSpace(p.BodyMD) == "" && !hasChildren[p.ID] {
				continue
			}
			at := pageTime(p.UpdatedAt, ws.CreatedAt)
			by := firstNonEmpty(p.UpdatedBy, ws.CreatedBy)
			doc := factory.WorkstreamFile{
				ID: "fl_" + p.ID, Kind: factory.FileDocument, Name: firstNonEmpty(p.Title, "Untitled"), Folder: folderOf(p),
				MadeBy: factory.FileMaker{Kind: factory.MakerPerson, ID: by, Name: by}, ChangedAt: at, ChangedBy: by, PageID: p.ID,
			}
			if hasChildren[p.ID] {
				add(factory.WorkstreamFile{
					ID: "fd_" + p.ID, Kind: factory.FileFolder, Name: doc.Name, Folder: folderOf(p),
					MadeBy: doc.MadeBy, ChangedAt: at, ChangedBy: by,
				})
				doc.Folder = "fd_" + p.ID
			}
			add(doc)
		}
		for _, s := range ws.Sources {
			if sources[s.ID] {
				continue
			}
			f := factory.WorkstreamFile{
				ID: "fl_" + s.ID, Name: firstNonEmpty(s.Title, s.Ref), Source: s.ID,
				MadeBy:    factory.FileMaker{Kind: factory.MakerPerson, ID: ws.CreatedBy, Name: ws.CreatedBy},
				ChangedAt: ws.CreatedAt, ChangedBy: ws.CreatedBy,
			}
			switch s.Kind {
			case "repo":
				f.Kind, f.Repo = factory.FileRepo, s.Ref
			case "file":
				// A file source named a path before uploads existed; it is
				// kept as an upload with no bytes, its path as its address.
				f.Kind, f.URL, f.Upload = factory.FileUpload, s.Ref, &factory.UploadBlob{}
			default:
				f.Kind, f.URL = factory.FileLink, s.Ref
			}
			add(f)
		}
		for _, c := range canvases {
			if canvasRefs[c.ID] {
				continue
			}
			title, err := titleOf(c.ID)
			if err != nil {
				return nil, false, err
			}
			by := firstNonEmpty(c.CreatedBy, ws.CreatedBy)
			add(factory.WorkstreamFile{
				ID: "fl_" + c.ID, Kind: factory.FileCanvas, Name: title, CanvasID: c.ID,
				MadeBy: factory.FileMaker{Kind: factory.MakerPerson, ID: by, Name: by}, ChangedAt: c.CreatedAt, ChangedBy: c.UpdatedBy,
			})
		}
		return changed, !seeded, nil
	})
	if err != nil {
		return nil, err
	}
	for _, f := range purged {
		h.letGo(ws.ID, f)
	}
	return files, nil
}

// letGo drops what a purged file pointed at that nothing else holds: a
// document's page, its versions and its live document, and an upload's bytes
// when no other file names them. One left behind is unreachable, never wrong.
func (h *Handler) letGo(ws string, f factory.WorkstreamFile) {
	st := h.config.Store
	if f.Kind == factory.FileDocument && f.PageID != "" {
		_, _ = st.MirrorWorkstreams(func(all factory.OrgWorkstreams) ([]string, error) {
			cur, ok := all[ws]
			if !ok {
				return nil, nil
			}
			at := slices.IndexFunc(cur.Pages, func(p factory.WorkstreamPage) bool { return p.ID == f.PageID })
			if at < 0 {
				return nil, nil
			}
			cur.Pages = slices.Delete(slices.Clone(cur.Pages), at, at+1)
			all[ws] = cur
			return []string{ws}, nil
		})
		_ = st.DropPageVersions(ws, f.PageID)
		_ = h.dropDoc("ws/" + ws + "/page/" + f.PageID)
	}
	if f.Upload != nil && f.Upload.Blob != "" {
		_ = st.DropUnusedBlob(f.Upload.Blob)
	}
}

const canvasFileNameFallback = "Canvas"

// canvasTitle is a canvas's own title, "Canvas" when canvas-core is not
// running or does not answer.
func (h *Handler) canvasTitle(id string) string {
	if h.config.Canvas == nil {
		return canvasFileNameFallback
	}
	raw, err := h.config.Canvas.Raw(context.Background(), id, map[string]any{"cmd": "summary"})
	if err != nil {
		return canvasFileNameFallback
	}
	return canvasTitleFrom(raw)
}

func canvasTitleFrom(raw json.RawMessage) string {
	var s struct {
		Title string `json:"title"`
	}
	if json.Unmarshal(raw, &s) != nil || strings.TrimSpace(s.Title) == "" {
		return canvasFileNameFallback
	}
	return s.Title
}

func pageTime(at string, fallback time.Time) time.Time {
	if t, err := time.Parse(time.RFC3339Nano, at); err == nil {
		return t
	}
	return fallback
}

func firstNonEmpty(s ...string) string {
	for _, v := range s {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}

// ── reads ──

// checkCanvasFileView protects direct file addresses and shortcuts as well as listings.
func (h *Handler) checkCanvasFileView(v Viewer, f factory.WorkstreamFile) error {
	if f.CanvasID == "" {
		return nil
	}
	c, ok, err := h.config.Store.Canvas(f.CanvasID)
	if err != nil {
		return err
	}
	if !ok || !can(v, h.canvasItem(c), acl.VerbView) {
		return store.ErrFileGone
	}
	return nil
}

// checkShortcutFileView hides a shortcut whose target project (or target
// canvas) the viewer cannot see, matching checkCanvasFileView.
func (h *Handler) checkShortcutFileView(v Viewer, f factory.WorkstreamFile) error {
	if f.Kind != factory.FileShortcut || f.Target == nil {
		return nil
	}
	target, ok, err := h.config.Store.Workstream(f.Target.WS)
	if err != nil {
		return err
	}
	if !ok || !v.canSee(target) {
		return store.ErrFileGone
	}
	files, err := h.config.Store.WorkstreamFiles(target.ID)
	if err != nil {
		return err
	}
	if tf, ok := files[f.Target.File]; ok && tf.CanvasID != "" {
		return h.checkCanvasFileView(v, tf)
	}
	return nil
}

// checkFileView protects direct file addresses and mutations against both
// hidden canvases and shortcuts to hidden projects.
func (h *Handler) checkFileView(v Viewer, f factory.WorkstreamFile) error {
	if err := h.checkCanvasFileView(v, f); err != nil {
		return err
	}
	return h.checkShortcutFileView(v, f)
}

// fileListing shares the canvas index and summary results with the visible
// parent and with files first materialized during this listing.
type fileListing struct {
	canvases    factory.OrgCanvases
	summaries   map[string]fileCanvasSummary
	visible     map[string]bool
	targetWS    map[string]bool
	targetFiles map[string]map[string]factory.WorkstreamFile
}

// shortcutTargetVisible reports whether viewer may see the target project (and,
// when applicable, backing canvas) referenced by a shortcut.
func (h *Handler) shortcutTargetVisible(ctx context.Context, viewer Viewer, listing *fileListing, target factory.FileTarget) (bool, error) {
	if err := ctx.Err(); err != nil {
		return false, err
	}
	if listing.targetWS == nil {
		listing.targetWS = make(map[string]bool)
	}
	wsVisible, checked := listing.targetWS[target.WS]
	if !checked {
		tws, ok, err := h.config.Store.Workstream(target.WS)
		if err != nil {
			return false, err
		}
		wsVisible = ok && viewer.canSee(tws)
		listing.targetWS[target.WS] = wsVisible
	}
	if !wsVisible {
		return false, nil
	}
	if listing.targetFiles == nil {
		listing.targetFiles = make(map[string]map[string]factory.WorkstreamFile)
	}
	files, loaded := listing.targetFiles[target.WS]
	if !loaded {
		var err error
		files, err = h.config.Store.WorkstreamFiles(target.WS)
		if err != nil {
			return false, err
		}
		listing.targetFiles[target.WS] = files
	}
	if tf, ok := files[target.File]; ok && tf.CanvasID != "" {
		if err := h.checkCanvasFileView(viewer, tf); err != nil {
			if errors.Is(err, store.ErrFileGone) {
				return false, nil
			}
			return false, err
		}
	}
	return true, nil
}

type fileCanvasSummary struct {
	title   string
	trashed bool
}

func (h *Handler) fileSummary(ctx context.Context, listing *fileListing, id string) fileCanvasSummary {
	if summary, seen := listing.summaries[id]; seen {
		return summary
	}
	summary := fileCanvasSummary{title: canvasFileNameFallback}
	if h.config.Canvas == nil {
		return summary
	}
	var raw json.RawMessage
	if err := h.config.Canvas.Call(ctx, id, map[string]any{"cmd": "summary"}, &raw); err == nil {
		// The fold and the listing used to decode these fields independently,
		// so a malformed field must not discard the other field's answer.
		summary.title = canvasTitleFrom(raw)
		var state struct {
			Trashed string `json:"trashed"`
		}
		summary.trashed = json.Unmarshal(raw, &state) == nil && state.Trashed != ""
	}
	if listing.summaries == nil {
		listing.summaries = make(map[string]fileCanvasSummary)
	}
	listing.summaries[id] = summary
	return summary
}

// fileCanvasItems loads backing projects and grants together so checking
// canvas sight doesn't exchange one metadata read per file for another.
func (h *Handler) fileCanvasItems(ctx context.Context, viewer Viewer, listing *fileListing, files map[string]factory.WorkstreamFile) (map[string]Item, error) {
	ids := map[string]bool{}
	for _, f := range files {
		if _, checked := listing.visible[f.CanvasID]; f.CanvasID != "" && !checked {
			ids[f.CanvasID] = true
		}
	}
	if len(ids) == 0 {
		return nil, nil
	}
	if listing.canvases == nil {
		var err error
		listing.canvases, err = h.config.Store.Canvases()
		if err != nil {
			return nil, err
		}
	}
	if listing.visible == nil {
		listing.visible = make(map[string]bool)
	}
	seen := map[string]bool{}
	var projectIDs []string
	for id := range ids {
		if c, exists := listing.canvases[id]; exists && c.Workstream != "" && !seen[c.Workstream] {
			seen[c.Workstream] = true
			projectIDs = append(projectIDs, c.Workstream)
		}
	}
	projects, err := h.config.Store.CanvasWorkstreams(ctx, projectIDs)
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	items := make(map[string]Item, len(ids))
	resources := make([]accessResource, 0, len(ids))
	for id := range ids {
		c, exists := listing.canvases[id]
		if !exists {
			continue
		}
		item := canvasItemIn(c, projects[c.Workstream])
		if err != nil {
			item = h.canvasItem(c)
		}
		items[id] = item
		resources = append(resources, accessResource{ref: Ref{Kind: item.Kind, ID: item.ID}, item: item})
	}
	if viewer.acc != nil && viewer.acc.prefetch != nil {
		viewer.acc.prefetchResources(resources)
	}
	return items, nil
}

// filesAsRead are ws's files the way a reader sees them: a document named by
// its page's title and counting its versions and open comment threads, a
// shortcut named after what it shows when it has no name of its own.
func (h *Handler) filesAsRead(ctx context.Context, ws factory.OrgWorkstream, viewer Viewer, files map[string]factory.WorkstreamFile, q string, listing *fileListing) (live, deleted []factory.WorkstreamFile, err error) {
	pages := map[string]factory.WorkstreamPage{}
	for _, p := range ws.Pages {
		pages[p.ID] = p
	}
	open, err := h.config.Store.OpenPageComments(ws.ID)
	if err != nil {
		return nil, nil, err
	}
	canvasItems, err := h.fileCanvasItems(ctx, viewer, listing, files)
	if err != nil {
		return nil, nil, err
	}
	var counts map[string]int
	var countsErr error
	var counted bool
	nameOf := h.personNames()
	q = strings.ToLower(strings.TrimSpace(q))
	call, _ := ctx.Value(agentCallKey{}).(agentCall)
	for _, f := range files {
		if err := ctx.Err(); err != nil {
			return nil, nil, err
		}
		if call.taskContext && taskPageRestricted(pages[f.PageID]) {
			continue
		}
		// A canvas file follows the canvas's lifetime, keeping its links for Undo.
		if f.CanvasID != "" {
			visible, checked := listing.visible[f.CanvasID]
			if !checked {
				item, exists := canvasItems[f.CanvasID]
				visible = exists && can(viewer, item, acl.VerbView) && !h.fileSummary(ctx, listing, f.CanvasID).trashed
				if err := ctx.Err(); err != nil {
					return nil, nil, err
				}
				listing.visible[f.CanvasID] = visible
			}
			if !visible {
				continue
			}
		}
		// A shortcut stores its target's name and ids, so omit it when the
		// viewer cannot see the target project (or its backing canvas),
		// matching how canvas files and restricted pages are hidden above.
		if f.Kind == factory.FileShortcut && f.Target != nil {
			visible, err := h.shortcutTargetVisible(ctx, viewer, listing, *f.Target)
			if err != nil {
				return nil, nil, err
			}
			if !visible {
				continue
			}
		}
		// Resolve names at the read boundary so imported files and renamed people stay current.
		if f.MadeBy.Kind == factory.MakerPerson && f.MadeBy.ID != "" {
			f.MadeBy.Name = nameOf(f.MadeBy.ID)
		}
		if p, ok := pages[f.PageID]; ok && f.Kind == factory.FileDocument {
			f.Name = firstNonEmpty(p.Title, f.Name)
			if !counted {
				counts, countsErr = h.config.Store.PageVersionCounts(ctx, ws.ID)
				if err := ctx.Err(); err != nil {
					return nil, nil, err
				}
				counted = true
			}
			f.Versions = counts[p.ID]
			if countsErr != nil {
				vs, err := h.config.Store.PageVersions(ws.ID, p.ID)
				if err != nil {
					return nil, nil, err
				}
				f.Versions = len(vs)
			}
			f.OpenComments = open[p.ID]
		}
		if q != "" && !fileMatches(f, pages[f.PageID], q) && !h.uploadSays(f, q) {
			continue
		}
		if f.DeletedAt != nil {
			deleted = append(deleted, f)
		} else {
			live = append(live, f)
		}
	}
	store.SortFiles(live)
	slices.SortFunc(deleted, func(a, b factory.WorkstreamFile) int { return b.DeletedAt.Compare(*a.DeletedAt) })
	return nonNil(live), deleted, nil
}

// fileMatches is whether f answers a search, by its name or by what it says.
func fileMatches(f factory.WorkstreamFile, page factory.WorkstreamPage, q string) bool {
	for _, s := range []string{f.Name, f.URL, f.Repo, page.BodyMD} {
		if strings.Contains(strings.ToLower(s), q) {
			return true
		}
	}
	return false
}

func (h *Handler) listWorkstreamFiles(w http.ResponseWriter, r *http.Request) {
	ws, v, ok := h.findWorkstream(w, r)
	if !ok {
		return
	}
	ctx := r.Context()
	listing := &fileListing{}
	files, err := h.foldListingFiles(ctx, ws, listing)
	if ctx.Err() != nil || h.fileRefused(w, err) {
		return
	}
	// The fold may have added the Decisions page; read the pages again so
	// the document is named by it.
	if fresh, ok, err := h.config.Store.Workstream(ws.ID); err == nil && ok {
		ws = fresh
	}
	q := r.URL.Query().Get("q")
	out := api.WorkstreamFiles{}
	var deleted []factory.WorkstreamFile
	out.Files, deleted, err = h.filesAsRead(ctx, ws, v, files, q, listing)
	if ctx.Err() != nil || h.failed(w, err) {
		return
	}
	if r.URL.Query().Get("deleted") == "1" {
		out.Deleted = nonNil(deleted)
	}
	// A child reads its parent's files, read-only, when the reader can see
	// the parent.
	parentID, err := h.config.Store.WorkstreamParent(ws.ID)
	if ctx.Err() != nil || h.failed(w, err) {
		return
	}
	if parentID != "" {
		if parent, ok, err := h.config.Store.Workstream(parentID); err == nil && ok && v.canSee(parent) {
			pf, err := h.foldListingFiles(ctx, parent, listing)
			if ctx.Err() != nil || h.failed(w, err) {
				return
			}
			if fresh, ok, err := h.config.Store.Workstream(parent.ID); err == nil && ok {
				parent = fresh
			}
			from, _, err := h.filesAsRead(ctx, parent, v, pf, q, listing)
			if ctx.Err() != nil || h.failed(w, err) {
				return
			}
			out.From = &api.FilesFrom{ID: parent.ID, Name: parent.Name, Files: from}
		}
	}
	if ctx.Err() == nil {
		h.write(w, http.StatusOK, h.filesBodyForClient(r, out))
	}
}

// workstreamFileContent answers an upload's bytes.
func (h *Handler) workstreamFileContent(w http.ResponseWriter, r *http.Request) {
	ws, _, ok := h.findWorkstream(w, r)
	if !ok {
		return
	}
	files, err := h.config.Store.WorkstreamFiles(ws.ID)
	if h.failed(w, err) {
		return
	}
	f, ok := files[r.PathValue("fid")]
	if !ok || f.Upload == nil || f.Upload.Blob == "" {
		h.fail(w, http.StatusNotFound, store.ErrFileGone.Error())
		return
	}
	data, err := h.config.Store.Blob(f.Upload.Blob)
	if h.fileRefused(w, err) {
		return
	}
	typ := f.Upload.Mime
	if typ == "" {
		typ = "application/octet-stream"
	}
	w.Header().Set("Content-Type", typ)
	w.Header().Set("Content-Length", strconv.Itoa(len(data)))
	w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": f.Name}))
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(data)
}

// ── writes ──

// liveFolder is whether id names a live folder among files ("" is the top).
func liveFolder(files map[string]factory.WorkstreamFile, id string) bool {
	if id == "" {
		return true
	}
	f, ok := files[id]
	return ok && f.Kind == factory.FileFolder && f.DeletedAt == nil
}

// under is whether folder is id or sits somewhere under it.
func under(files map[string]factory.WorkstreamFile, folder, id string) bool {
	for seen := 0; folder != "" && seen <= len(files); seen++ {
		if folder == id {
			return true
		}
		folder = files[folder].Folder
	}
	return false
}

// readFileJSON decodes a file-bearing request, whose upload bytes may make
// it larger than the usual JSON body.
func (h *Handler) readFileJSON(w http.ResponseWriter, r *http.Request, out any) bool {
	data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, uploadBodyMost))
	if err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			h.fail(w, http.StatusRequestEntityTooLarge, errUploadTooBig.Error())
		} else {
			h.fail(w, http.StatusUnprocessableEntity, "could not read JSON body")
		}
		return false
	}
	d := json.NewDecoder(bytes.NewReader(bytes.TrimSpace(data)))
	d.DisallowUnknownFields()
	if err := d.Decode(out); err != nil {
		h.fail(w, http.StatusUnprocessableEntity, "invalid JSON body: "+err.Error())
		return false
	}
	if d.Decode(new(any)) != io.EOF {
		h.fail(w, http.StatusUnprocessableEntity, "body must contain one JSON object")
		return false
	}
	return true
}

func (h *Handler) createWorkstreamFile(w http.ResponseWriter, r *http.Request) {
	ws, v, ok := h.writablePart(w, r)
	if !ok {
		return
	}
	var body api.FileNew
	if !h.readFileJSON(w, r, &body) {
		return
	}
	desk, ok := h.deskAfiTurn(w, r, body.AfiTurnRef, body.MadeBy != nil && body.MadeBy.Kind == factory.MakerAfi)
	if !ok {
		return
	}
	// Fold first, so a canvas or page made a moment ago through its own
	// route is the file this one names rather than a second one.
	folded, err := h.foldFiles(ws)
	if h.fileRefused(w, err) {
		return
	}
	// The folder is checked before a document's page is made, so a refused
	// document never leaves a page behind.
	if !liveFolder(folded, body.Folder) {
		h.fail(w, http.StatusUnprocessableEntity, errFileFolder.Error())
		return
	}
	now := h.clock().UTC()
	id, err := cell.NewID(now)
	if h.failed(w, err) {
		return
	}
	maker := factory.FileMaker{Kind: factory.MakerPerson, ID: v.Handle, Name: h.personNames()(v.Handle)}
	if body.MadeBy != nil && (body.MadeBy.Kind == factory.MakerAfi || body.MadeBy.Kind == factory.MakerChat) {
		// An agent's file is stamped with the person whose agent made it;
		// the name is the agent's own.
		maker = factory.FileMaker{Kind: body.MadeBy.Kind, ID: body.MadeBy.ID, Name: firstNonEmpty(strings.TrimSpace(body.MadeBy.Name), "Afi"), For: v.Handle}
	}
	f := factory.WorkstreamFile{
		ID: "fl_" + id, Kind: body.Kind, Name: strings.TrimSpace(body.Name), Folder: body.Folder, FromTask: body.FromTask, FromChat: body.FromChat,
		MadeBy: maker, CreatedAt: now, ChangedAt: now, ChangedBy: v.Handle,
	}
	if !slices.Contains(factory.FileKinds, f.Kind) {
		h.fail(w, http.StatusUnprocessableEntity, errFileKind.Error())
		return
	}
	switch f.Kind {
	case factory.FileLink:
		u, err := url.Parse(strings.TrimSpace(body.URL))
		if err != nil || u.Scheme == "" || u.Host == "" {
			h.fail(w, http.StatusUnprocessableEntity, "url is a web address, https://…")
			return
		}
		f.URL = u.String()
		f.Name = firstNonEmpty(f.Name, u.Host+u.Path)
	case factory.FileRepo:
		f.Repo = strings.TrimSpace(body.Repo)
		if !strings.Contains(f.Repo, "/") {
			h.fail(w, http.StatusUnprocessableEntity, `repo is "owner/name"`)
			return
		}
		f.Name = firstNonEmpty(f.Name, f.Repo)
	case factory.FileUpload:
		if len(body.Data) > uploadMost {
			h.fail(w, http.StatusRequestEntityTooLarge, errUploadTooBig.Error())
			return
		}
		sha, err := h.config.Store.PutBlob(body.Data)
		if h.failed(w, err) {
			return
		}
		f.Upload = &factory.UploadBlob{Size: int64(len(body.Data)), Mime: body.Mime, Blob: sha}
	case factory.FileShortcut:
		if body.Target == nil {
			h.fail(w, http.StatusUnprocessableEntity, errFileTarget.Error())
			return
		}
		target, ok, err := h.config.Store.Workstream(body.Target.WS)
		if h.failed(w, err) {
			return
		}
		if !ok || !v.canSee(target) {
			h.fail(w, http.StatusUnprocessableEntity, errFileTarget.Error())
			return
		}
		tf, err := h.foldFiles(target)
		if h.failed(w, err) {
			return
		}
		t, ok := tf[body.Target.File]
		if !ok || t.DeletedAt != nil {
			h.fail(w, http.StatusUnprocessableEntity, errFileTarget.Error())
			return
		}
		if h.fileRefused(w, h.checkFileView(v, t)) {
			return
		}
		f.Target = &factory.FileTarget{WS: target.ID, File: t.ID}
		f.Name = firstNonEmpty(f.Name, t.Name)
	case factory.FileCanvas:
		c, ok, err := h.config.Store.Canvas(body.CanvasID)
		if h.failed(w, err) {
			return
		}
		if !ok || c.Workstream != ws.ID || !can(v, canvasItemIn(c, ws), acl.VerbView) {
			h.fail(w, http.StatusUnprocessableEntity, errFileCanvas.Error())
			return
		}
		f.CanvasID = c.ID
	}
	if err := plainWords("name", f.Name, 1, fileNameMost); err != nil {
		h.fail(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	var documentVersion *int
	if f.Kind == factory.FileDocument {
		// A document is a page: its words live in the page's live document,
		// its versions are the page's versions.
		pid, err := cell.NewID(now)
		if h.failed(w, err) {
			return
		}
		page := factory.WorkstreamPage{ID: "pg_" + pid, Title: f.Name, Kind: "page", BodyMD: body.BodyMD,
			UpdatedAt: now.Format(time.RFC3339Nano), UpdatedBy: v.Handle, Rev: 1}
		saved, err := h.editPartPages(ws.ID, v, now, page)
		if h.partRefused(w, err) {
			return
		}
		ws = saved
		f.PageID = page.ID
		// A DOCUMENT'S FIRST WORDS ARE ITS FIRST VERSION. Without one, a
		// document Afi wrote opened History to nothing, and "Show versions"
		// showed nothing either (L3 F-21); the first save is the one every
		// later version is compared with.
		initial := 0
		if strings.TrimSpace(page.BodyMD) != "" {
			version, _, err := h.config.Store.AddPageVersion(ws.ID, page.ID, store.PageVersion{At: page.UpdatedAt, By: v.Handle, Title: page.Title, BodyMD: page.BodyMD, Reason: "manual"})
			if err == nil && version.Version == 1 {
				documentVersion = &version.Version
			}
		} else {
			documentVersion = &initial
		}
	}
	status := http.StatusCreated
	var receipt *store.FileCreationReceipt
	if call, ok := afiCallOf(r); ok && call.agent == "afi" && call.turn != "" {
		receipt = &store.FileCreationReceipt{Person: v.Handle, Chat: call.chat, Turn: call.turn, UndoUntil: now.Add(taskDeleteUndo), DocumentVersion: documentVersion}
	} else if desk != nil {
		receipt = &store.FileCreationReceipt{Person: v.Handle, Chat: desk.chat, Turn: desk.turn, UndoUntil: now.Add(taskDeleteUndo), DocumentVersion: documentVersion}
	}
	files, err := h.config.Store.EditWorkstreamFilesWithReceipt(ws.ID, now.Format(time.RFC3339Nano), receipt, func(files map[string]factory.WorkstreamFile) ([]string, bool, error) {
		if !liveFolder(files, f.Folder) {
			return nil, false, errFileFolder
		}
		if f.CanvasID != "" {
			// The fold already made a file for this canvas: name and place
			// that one rather than keeping two.
			for cid, cur := range files {
				if cur.CanvasID == f.CanvasID {
					cur.Name, cur.Folder, cur.FromTask, cur.MadeBy = f.Name, f.Folder, firstNonEmpty(f.FromTask, cur.FromTask), f.MadeBy
					files[cid] = cur
					f.ID, status = cid, http.StatusOK
					return []string{cid}, false, nil
				}
			}
		}
		files[f.ID] = f
		return []string{f.ID}, false, nil
	})
	if h.fileRefused(w, err) {
		return
	}
	saved := files[f.ID]
	if saved.CanvasID == "" {
		h.recordWorkstream(r, ws.ID, "added file", saved.ID)
	}
	h.publishFileChange(ws, saved, h.orgActor(r), false, false)
	h.write(w, status, h.fileForClient(r, saved))
}

// editPartPages adds page to the workstream id, the way a page made through
// its own route is added.
func (h *Handler) editPartPages(id string, v wsViewer, now time.Time, page factory.WorkstreamPage) (factory.OrgWorkstream, error) {
	_, saved, err := h.editPart(id, v, func(cur *factory.OrgWorkstream, _ factory.OrgWorkstreams) (bool, error) {
		cur.Pages = append(cur.Pages, page)
		cur.UpdatedAt = now
		return true, nil
	})
	return saved, err
}

func (h *Handler) patchWorkstreamFile(w http.ResponseWriter, r *http.Request) {
	ws, v, ok := h.writablePart(w, r)
	if !ok {
		return
	}
	rev, ok := h.ifMatch(w, r)
	if !ok {
		return
	}
	var body api.FilePatch
	if !h.decode(w, r, &body, false) {
		return
	}
	if body.Edited != "" && body.Edited != "person" && body.Edited != "agent" {
		h.fail(w, http.StatusUnprocessableEntity, `edited is "person" or "agent"`)
		return
	}
	if body.Name != nil {
		if err := plainWords("name", strings.TrimSpace(*body.Name), 1, fileNameMost); err != nil {
			h.fail(w, http.StatusUnprocessableEntity, err.Error())
			return
		}
	}
	fid := r.PathValue("fid")
	now := h.clock().UTC()
	files, err := h.config.Store.EditWorkstreamFiles(ws.ID, now.Format(time.RFC3339Nano), func(files map[string]factory.WorkstreamFile) ([]string, bool, error) {
		f, ok := files[fid]
		if !ok || f.DeletedAt != nil {
			return nil, false, store.ErrFileGone
		}
		if err := h.checkFileView(v, f); err != nil {
			return nil, false, err
		}
		if f.Rev != rev {
			return nil, false, store.ErrFileStale
		}
		if body.Name != nil {
			f.Name = strings.TrimSpace(*body.Name)
		}
		if body.FromTask != nil {
			f.FromTask = *body.FromTask
		}
		if body.UsedBy != nil {
			f.UsedBy = slices.Compact(slices.Sorted(slices.Values(*body.UsedBy)))
		}
		if body.Edited == "person" {
			f.PersonEdited = true
		}
		f.ChangedAt, f.ChangedBy = now, v.Handle
		files[fid] = f
		return []string{fid}, false, nil
	})
	if h.fileRefused(w, err) {
		return
	}
	saved := files[fid]
	if body.Name != nil && saved.Kind == factory.FileDocument && saved.PageID != "" {
		// A document is named by its page: the page takes the new name too,
		// so every client that still reads pages sees it.
		_, _, _ = h.editPart(ws.ID, v, func(cur *factory.OrgWorkstream, _ factory.OrgWorkstreams) (bool, error) {
			at := slices.IndexFunc(cur.Pages, func(p factory.WorkstreamPage) bool { return p.ID == saved.PageID })
			if at < 0 || cur.Pages[at].Title == saved.Name {
				return false, nil
			}
			cur.Pages[at].Title, cur.Pages[at].Rev = saved.Name, cur.Pages[at].Rev+1
			cur.Pages[at].UpdatedAt, cur.Pages[at].UpdatedBy = now.Format(time.RFC3339Nano), v.Handle
			return true, nil
		})
	}
	verb := "changed file"
	if body.Name != nil {
		verb = "renamed file"
	}
	if saved.CanvasID == "" {
		h.recordWorkstream(r, ws.ID, verb, fid)
	}
	h.publishFileChange(ws, saved, h.orgActor(r), body.Edited != "", false)
	if body.Edited != "" {
		h.flagTasksOfFile(r, ws, saved, h.orgActor(r))
	}
	h.write(w, http.StatusOK, h.fileForClient(r, saved))
}

// publishFileChange records one change to one file. A change to its
// CONTENTS flags the tasks that use it: the event names them, so a task
// still running learns that what its agent read has moved under it.
func (h *Handler) publishFileChange(ws factory.OrgWorkstream, f factory.WorkstreamFile, by string, contents, deleted bool) {
	e := workstreamLive{WorkstreamEvent: api.WorkstreamEvent{
		Kind: api.EventWorkstreamChanged, ID: ws.ID, Part: api.PartFiles, PartID: f.ID, By: by, Rev: f.Rev, Deleted: deleted,
	}, itemAudience: h.audienceOf(workstreamItem(ws))}
	if f.CanvasID != "" {
		canvas, ok, err := h.config.Store.Canvas(f.CanvasID)
		if err != nil || !ok {
			return
		}
		audience := h.audienceOf(h.canvasItem(canvas))
		e.CanvasAudience = &audience
	}
	if contents {
		e.Flagged = f.UsedBy
	}
	_ = live.Append(h.eventRoot(), live.New(api.EventWorkstreamChanged, 0, e))
}

func (h *Handler) moveWorkstreamFiles(w http.ResponseWriter, r *http.Request) {
	ws, v, ok := h.writablePart(w, r)
	if !ok {
		return
	}
	var body api.FilesMove
	if !h.decode(w, r, &body, false) {
		return
	}
	if len(body.Files) == 0 {
		h.fail(w, http.StatusUnprocessableEntity, "files names at least one file to move")
		return
	}
	if body.To != "" && body.To != ws.ID {
		h.moveFilesAcross(w, r, ws, v, body, nil)
		return
	}
	now := h.clock().UTC()
	ids := slices.Compact(slices.Sorted(slices.Values(body.Files)))
	files, err := h.config.Store.EditWorkstreamFiles(ws.ID, now.Format(time.RFC3339Nano), func(files map[string]factory.WorkstreamFile) ([]string, bool, error) {
		if !liveFolder(files, body.Folder) {
			return nil, false, errFileFolder
		}
		var changed []string
		for _, id := range ids {
			f, ok := files[id]
			if !ok || f.DeletedAt != nil {
				return nil, false, store.ErrFileGone
			}
			if err := h.checkFileView(v, f); err != nil {
				return nil, false, err
			}
			if f.Kind == factory.FileFolder && under(files, body.Folder, id) {
				return nil, false, errFileUnder
			}
			if f.Folder == body.Folder {
				continue
			}
			f.Folder, f.ChangedAt, f.ChangedBy = body.Folder, now, v.Handle
			files[id] = f
			changed = append(changed, id)
		}
		return changed, false, nil
	})
	if h.fileRefused(w, err) {
		return
	}
	out := api.WorkstreamFiles{Files: []factory.WorkstreamFile{}}
	var recorded []string
	for _, id := range ids {
		f := files[id]
		out.Files = append(out.Files, f)
		if f.CanvasID == "" {
			recorded = append(recorded, id)
		}
		h.publishFileChange(ws, f, h.orgActor(r), false, false)
	}
	if len(recorded) > 0 {
		h.recordWorkstream(r, ws.ID, "moved files", strings.Join(recorded, " "))
	}
	h.write(w, http.StatusOK, h.filesBodyForClient(r, out))
}

func (h *Handler) organizeWorkstreamFiles(w http.ResponseWriter, r *http.Request) {
	ws, v, ok := h.writablePart(w, r)
	if !ok {
		return
	}
	var body api.OrganizeFiles
	if !h.decode(w, r, &body, false) {
		return
	}
	if body.To == ws.ID || body.SourceRev <= 0 || len(body.Files) == 0 || len(body.Files) > 100 ||
		len(body.Files) != len(body.Revisions) || body.Confirmed && body.To == "" || body.To != "" && body.DestinationRev <= 0 {
		h.fail(w, http.StatusUnprocessableEntity, "name a different destination and current revisions for both workstreams and every file")
		return
	}
	for _, id := range body.Files {
		if body.Revisions[id] <= 0 {
			h.fail(w, http.StatusUnprocessableEntity, "each file needs its current revision")
			return
		}
	}
	if body.To == "" {
		if body.Folder != "" {
			h.fail(w, http.StatusUnprocessableEntity, "choose the destination before naming a folder")
			return
		}
		suggested, ok, err := h.suggestFileDestination(ws, v, body.Files)
		if h.fileRefused(w, err) {
			return
		}
		if !ok {
			h.fail(w, http.StatusUnprocessableEntity, "choose the destination for these files")
			return
		}
		body.To, body.DestinationRev = suggested.ID, suggested.Rev
	}
	guard := &store.FileMoveGuard{SourceRev: body.SourceRev, DestinationRev: body.DestinationRev,
		Revisions: body.Revisions, Preview: !body.Confirmed}
	h.moveFilesAcross(w, r, ws, v, body.FilesMove, guard)
}

// A free suggestion uses names alone. It only proposes a visible, writable
// project whose entire name occurs in each reviewed file name.
func (h *Handler) suggestFileDestination(source factory.OrgWorkstream, v wsViewer, ids []string) (factory.OrgWorkstream, bool, error) {
	files, err := h.config.Store.WorkstreamFiles(source.ID)
	if err != nil {
		return factory.OrgWorkstream{}, false, err
	}
	words := func(s string) string {
		return strings.Join(strings.FieldsFunc(strings.ToLower(s), func(r rune) bool {
			return !unicode.IsLetter(r) && !unicode.IsNumber(r)
		}), " ")
	}
	names := make([]string, 0, len(ids))
	for _, id := range ids {
		f, ok := files[id]
		if !ok || f.DeletedAt != nil {
			return factory.OrgWorkstream{}, false, store.ErrFileGone
		}
		if err := h.checkFileView(v, f); err != nil {
			return factory.OrgWorkstream{}, false, err
		}
		names = append(names, " "+words(f.Name)+" ")
	}
	all, err := h.config.Store.Workstreams()
	if err != nil {
		return factory.OrgWorkstream{}, false, err
	}
	var chosen factory.OrgWorkstream
	best := 0
	tied := false
	for _, project := range all {
		if project.ID == source.ID || project.Space || project.ArchivedAt != nil || !v.canSee(project) || !v.canWrite(project) {
			continue
		}
		name := words(project.Name)
		if len(name) < best || name == "" || slices.ContainsFunc(names, func(file string) bool {
			return !strings.Contains(file, " "+name+" ")
		}) {
			continue
		}
		if len(name) == best {
			tied = true
			continue
		}
		chosen, best, tied = project, len(name), false
	}
	return chosen, best > 0 && !tied, nil
}

// errFileNotMover refuses a move between workstreams by someone who neither
// looks after the workstream the files leave nor made them.
var errMoveBackLate = errors.New("moving a file back to your space once its Undo has gone needs whoever looks after this workstream")

var errFileMovePermissions = errors.New("moving files needs current access to both workstreams")
var errCanvasFileNotMover = errors.New("you need permission to manage this canvas to move it")
var errPrivateCanvasMove = errors.New("moving this private canvas would change its owner or privacy")

var errFileNotMover = errors.New("only whoever looks after this workstream, or the person who made a file, can move it to another workstream")

// moveFilesAcross sends files to another workstream's Files (Bring along:
// what a chat made lands in the new workstream once). It asks what a task's
// move asks (factory.MayStop): edit on both workstreams, and the caller
// either looks after this one or made the file, a chat or Afi's file
// counting as made for the person it was made for. A document's live text
// follows its page.
func (h *Handler) moveFilesAcross(w http.ResponseWriter, r *http.Request, ws factory.OrgWorkstream, v wsViewer, body api.FilesMove, guard *store.FileMoveGuard) {
	other, found, err := h.config.Store.Workstream(body.To)
	if h.failed(w, err) {
		return
	}
	if !found || !v.canSee(other) {
		h.fail(w, http.StatusNotFound, errWorkstreamGone.Error())
		return
	}
	if !v.canWrite(other) || other.ArchivedAt != nil {
		h.fail(w, http.StatusForbidden, "moving a file needs edit on the workstream it moves to")
		return
	}
	// Both sides folded first, so a fold that runs later never makes a second
	// copy of a page that moved.
	if guard == nil || !guard.Preview {
		if _, err := h.foldFiles(ws); h.failed(w, err) {
			return
		}
		if _, err := h.foldFiles(other); h.failed(w, err) {
			return
		}
	}
	ids := slices.Compact(slices.Sorted(slices.Values(body.Files)))
	have, err := h.config.Store.WorkstreamFiles(ws.ID)
	if h.failed(w, err) {
		return
	}
	for _, id := range ids {
		f, ok := have[id]
		if !ok || f.DeletedAt != nil {
			h.fileRefused(w, store.ErrFileGone)
			return
		}
		if h.fileRefused(w, h.checkFileView(v, f)) {
			return
		}
		if !v.canGovern(ws) && !madeBy(f, v.Handle) {
			h.fail(w, http.StatusForbidden, errFileNotMover.Error())
			return
		}
	}
	now := h.clock().UTC()
	// BACK TO MY SPACE ONLY WHILE ITS UNDO STANDS (org-space DESIGN §2.2): a
	// person takes back what they moved in from their space for a short while;
	// after that, a file leaves a workstream for anyone's space only by whoever
	// looks after the workstream.
	undo := -1
	if other.Space && !ws.Space {
		undo = factory.UndoableMove(ws.Decisions, v.Handle, ids, now)
		if undo < 0 && !v.canGovern(ws) {
			h.fail(w, http.StatusForbidden, errMoveBackLate.Error())
			return
		}
	}
	var moved []factory.WorkstreamFile
	canvasAudiences := map[string]itemAudience{}
	privateCanvases := map[string]bool{}
	stamp := now.Format(time.RFC3339Nano)
	if guard == nil {
		moved, err = h.config.Store.MoveWorkstreamFiles(ws.ID, other.ID, ids, body.Folder, stamp, v.Handle)
	} else {
		var current Viewer
		var grantsErr error
		var from, to factory.OrgWorkstream
		guard.CheckMove = func(access store.FileMoveAccess, source, destination factory.OrgWorkstream, files map[string]factory.WorkstreamFile) error {
			from, to = source, destination
			current = v
			current.Teams = map[string]bool{}
			for _, team := range access.Teams {
				if slices.Contains(team.Members, current.Handle) {
					current.Teams[team.ID] = true
				}
			}
			at := h.clock()
			current.acc = h.accessAt(at, &accessSnapshot{policy: access.Policy, grants: func(kind, id string) []acl.Grant {
				ref := canonicalGrantRef(Ref{Kind: kind, ID: id})
				rows, err := access.Grants(ref.Kind, ref.ID)
				if err != nil {
					grantsErr = err
				}
				return rows
			}})
			if from.ArchivedAt != nil || to.ArchivedAt != nil ||
				!current.canSee(from) || !current.canWrite(from) || !current.canSee(to) || !current.canWrite(to) {
				return errFileMovePermissions
			}
			governs := current.canGovern(from)
			if to.Space && !from.Space && !governs && factory.UndoableMove(from.Decisions, current.Handle, ids, at) < 0 {
				return errMoveBackLate
			}
			for _, id := range ids {
				if f, ok := files[id]; ok && !governs && !madeBy(f, current.Handle) {
					return errFileNotMover
				}
			}
			return grantsErr
		}
		guard.CheckCanvas = func(c factory.OrgCanvas) error {
			item := canvasItemIn(c, from)
			if !can(current, item, acl.VerbView) || !can(current, item, acl.VerbManage) {
				return errCanvasFileNotMover
			}
			target := canvasItemIn(c, to)
			if item.Private && (!target.Private || item.Owner != target.Owner) {
				return errPrivateCanvasMove
			}
			privateCanvases[c.ID] = item.Private || target.Private
			canvasAudiences[c.ID] = current.acc.audienceOf(item)
			return grantsErr
		}
		moved, err = h.config.Store.OrganizeWorkstreamFiles(ws.ID, other.ID, ids, body.Folder, stamp, v.Handle, *guard)
	}
	switch {
	case errors.Is(err, errCanvasFileNotMover), errors.Is(err, errPrivateCanvasMove), errors.Is(err, errFileMovePermissions), errors.Is(err, errFileNotMover), errors.Is(err, errMoveBackLate):
		h.fail(w, http.StatusForbidden, err.Error())
		return
	case errors.Is(err, store.ErrFileFolderMove), errors.Is(err, store.ErrCanvasNeedsOrganize), errors.Is(err, store.ErrImportedFileNeedsOrganize), errors.Is(err, store.ErrFileNoFolder), errors.Is(err, store.ErrFileIDTaken):
		h.fail(w, http.StatusUnprocessableEntity, err.Error())
		return
	case h.fileRefused(w, err):
		return
	}
	if guard != nil && guard.Preview {
		h.write(w, http.StatusOK, api.OrganizeFilesPreview{Source: ws.ID, To: other.ID, SourceRev: guard.SourceRev,
			DestinationRev: guard.DestinationRev, Folder: body.Folder, Files: h.filesForClient(r, moved)})
		return
	}
	for _, f := range moved {
		if f.Kind == factory.FileDocument && f.PageID != "" {
			if ds, err := h.docStore(); err == nil {
				from := "ws/" + ws.ID + "/page/" + f.PageID
				if ds.Rename(from, "ws/"+other.ID+"/page/"+f.PageID) == nil {
					h.docs.hub.Remove(from)
				}
			}
		}
	}
	destinationCanvasAudiences := map[string]itemAudience{}
	for id, before := range canvasAudiences {
		if movedCanvas, ok, err := h.config.Store.Canvas(id); err == nil && ok {
			after := h.audienceOf(h.canvasItem(movedCanvas))
			destinationCanvasAudiences[id] = after
			h.publishCanvasAudience(r.Context(), api.EventCanvasChanged, id, v.Handle, acl.Union(before, after))
		}
	}
	out := api.WorkstreamFiles{Files: []factory.WorkstreamFile{}}
	actor := h.orgActor(r)
	var spaceMoves []factory.WorkstreamFile
	var movedIDs, received []string
	for _, f := range moved {
		out.Files = append(out.Files, f)
		if f.CanvasID == "" {
			received = append(received, f.ID)
		}
		if !f.OutputLink || slices.Contains(ids, f.ID) {
			if !privateCanvases[f.CanvasID] {
				spaceMoves = append(spaceMoves, f)
			}
			if f.CanvasID == "" {
				movedIDs = append(movedIDs, f.ID)
				h.publishWorkstreamPart(ws, api.PartFiles, f.ID, actor, f.Rev, true)
			} else if before, ok := canvasAudiences[f.CanvasID]; ok {
				h.publishWorkstreamPartTo(ws, api.PartFiles, f.ID, actor, f.Rev, true, &before)
			}
		}
		if f.CanvasID == "" {
			h.publishWorkstreamPart(other, api.PartFiles, f.ID, actor, f.Rev, false)
		} else if after, ok := destinationCanvasAudiences[f.CanvasID]; ok {
			h.publishWorkstreamPartTo(other, api.PartFiles, f.ID, actor, f.Rev, false, &after)
		}
	}
	if len(movedIDs) > 0 {
		h.recordWorkstream(r, ws.ID, "moved files out", "to "+other.ID+": "+strings.Join(movedIDs, " "))
	}
	if len(received) > 0 {
		detail := strings.Join(received, " ")
		if len(movedIDs) == len(received) {
			detail = "from " + ws.ID + ": " + detail
		}
		h.recordWorkstream(r, other.ID, "received files", detail)
	}
	if len(spaceMoves) > 0 {
		h.recordSpaceMove(r, ws, other, v, spaceMoves, undo, now)
	}
	if guard != nil {
		result := api.OrganizeFilesResult{WorkstreamFiles: h.filesBodyForClient(r, out), Receipts: make([]api.OrganizedFileReceipt, 0, len(ids))}
		for i, f := range out.Files {
			action := "moved"
			if f.ID != ids[i] {
				action = "linked"
			}
			result.Receipts = append(result.Receipts, api.OrganizedFileReceipt{SourceFile: ids[i], File: f.ID, Rev: f.Rev, Action: action})
		}
		h.write(w, http.StatusOK, result)
		return
	}
	h.write(w, http.StatusOK, h.filesBodyForClient(r, out))
}

// resolveOrganizedOutput reveals a source address only to a current reader
// of both workstreams. Opening a source file still uses its usual read route.
func (h *Handler) resolveOrganizedOutput(w http.ResponseWriter, r *http.Request) {
	ws, v, ok := h.findWorkstream(w, r)
	if !ok {
		return
	}
	files, err := h.config.Store.WorkstreamFiles(ws.ID)
	if h.failed(w, err) {
		return
	}
	file, ok := files[r.PathValue("fid")]
	if !ok || !file.OutputLink || file.DeletedAt != nil {
		h.fileRefused(w, store.ErrFileGone)
		return
	}
	target, err := h.config.Store.WorkstreamOutputTarget(file.ID)
	if h.fileRefused(w, err) {
		return
	}
	source, ok, err := h.config.Store.Workstream(target.WS)
	if h.failed(w, err) {
		return
	}
	if !ok || !v.canSee(source) {
		h.fileRefused(w, store.ErrFileGone)
		return
	}
	files, err = h.config.Store.WorkstreamFiles(source.ID)
	if h.failed(w, err) {
		return
	}
	original, ok := files[target.File]
	if !ok || original.DeletedAt != nil {
		h.fileRefused(w, store.ErrFileGone)
		return
	}
	if h.fileRefused(w, h.checkFileView(v, original)) {
		return
	}
	h.write(w, http.StatusOK, target)
}

// recordSpaceMove keeps the one Decisions line a move in from My space leaves
// in the workstream ("Priya moved “Launch canvas” in from their space"), and
// withdraws it when an Undo takes the files back.
func (h *Handler) recordSpaceMove(r *http.Request, from, to factory.OrgWorkstream, v wsViewer, moved []factory.WorkstreamFile, undo int, now time.Time) {
	who := factory.PersonRef{ID: v.Handle, Name: h.personNames()(v.Handle)}
	switch {
	case from.Space && !to.Space:
		names, files := make([]string, 0, len(moved)), make([]string, 0, len(moved))
		for _, f := range moved {
			if f.Folder == "" || !slices.ContainsFunc(moved, func(p factory.WorkstreamFile) bool { return p.ID == f.Folder }) {
				names = append(names, f.Name)
			}
			files = append(files, f.ID)
		}
		if d, ok := factory.MoveDecision(names, files, who, "dc_"+h.newTaskID("")(), now); ok {
			h.keepDecisions(r, to.ID, v, []factory.WorkstreamDecision{d})
		}
	case to.Space && undo >= 0:
		id := from.Decisions[undo].ID
		_, saved, err := h.editPart(from.ID, v, func(cur *factory.OrgWorkstream, _ factory.OrgWorkstreams) (bool, error) {
			i := slices.IndexFunc(cur.Decisions, func(d factory.WorkstreamDecision) bool { return d.ID == id && d.State == factory.DecisionKept })
			if i < 0 {
				return false, nil
			}
			cur.Decisions = slices.Clone(cur.Decisions)
			cur.Decisions[i].State, cur.Decisions[i].ChangedBy, cur.Decisions[i].ChangedAt = factory.DecisionWithdrawn, &who, now.Format(time.RFC3339Nano)
			cur.UpdatedAt = now
			return true, nil
		})
		if err != nil {
			log.Printf("factory: workstream %s: an undone move's decision was not withdrawn: %v", from.ID, err)
			return
		}
		h.publishWorkstreamPart(saved, api.PartWorkstream, "", h.orgActor(r), saved.Rev, false)
	}
}

// madeBy is whether handle made f: a person's own file, or one a chat or Afi
// made for them.
func madeBy(f factory.WorkstreamFile, handle string) bool {
	if handle == "" {
		return false
	}
	h := factory.NormalizeHandle(handle)
	if f.MadeBy.Kind == factory.MakerPerson {
		return factory.NormalizeHandle(firstNonEmpty(f.MadeBy.ID, f.MadeBy.Name)) == h
	}
	return f.MadeBy.For != "" && factory.NormalizeHandle(f.MadeBy.For) == h
}

func (h *Handler) deleteWorkstreamFile(w http.ResponseWriter, r *http.Request) {
	h.deleteWorkstreamFileBefore(w, r, 0, time.Time{})
}

func (h *Handler) deleteWorkstreamFileBefore(w http.ResponseWriter, r *http.Request, rev int, deadline time.Time) {
	ws, v, ok := h.writablePart(w, r)
	if !ok {
		return
	}
	fid := r.PathValue("fid")
	now := h.clock().UTC()
	files, err := h.config.Store.EditWorkstreamFiles(ws.ID, now.Format(time.RFC3339Nano), func(files map[string]factory.WorkstreamFile) ([]string, bool, error) {
		f, ok := files[fid]
		if !ok || f.DeletedAt != nil {
			return nil, false, store.ErrFileGone
		}
		if err := h.checkFileView(v, f); err != nil {
			return nil, false, err
		}
		if !deadline.IsZero() {
			if f.Rev != rev {
				return nil, false, store.ErrFileStale
			}
			tasks, err := h.config.Store.WorkstreamTasks(ws.ID)
			if err != nil {
				return nil, false, err
			}
			if !h.clock().Before(deadline) || !undoableTurnFile(f, files, tasks) {
				return nil, false, errTurnUndoUnavailable
			}
		}
		f.DeletedAt, f.DeletedWith, f.ChangedAt, f.ChangedBy = &now, "", now, v.Handle
		files[fid] = f
		changed := []string{fid}
		if f.Kind == factory.FileFolder {
			for id, c := range files {
				if id != fid && c.DeletedAt == nil && under(files, c.Folder, fid) {
					c.DeletedAt, c.DeletedWith = &now, fid
					files[id] = c
					changed = append(changed, id)
				}
			}
		}
		return changed, false, nil
	})
	if errors.Is(err, errTurnUndoUnavailable) {
		h.fail(w, http.StatusConflict, err.Error())
		return
	}
	if h.fileRefused(w, err) {
		return
	}
	if files[fid].CanvasID == "" {
		h.recordWorkstream(r, ws.ID, "deleted file", fid)
	}
	h.publishFileChange(ws, files[fid], h.orgActor(r), false, true)
	h.write(w, http.StatusOK, h.fileForClient(r, files[fid]))
}

func (h *Handler) restoreWorkstreamFile(w http.ResponseWriter, r *http.Request) {
	ws, v, ok := h.writablePart(w, r)
	if !ok {
		return
	}
	fid := r.PathValue("fid")
	now := h.clock().UTC()
	files, err := h.config.Store.EditWorkstreamFiles(ws.ID, now.Format(time.RFC3339Nano), func(files map[string]factory.WorkstreamFile) ([]string, bool, error) {
		f, ok := files[fid]
		if !ok {
			return nil, false, store.ErrFileGone
		}
		if err := h.checkFileView(v, f); err != nil {
			return nil, false, err
		}
		if f.DeletedAt == nil {
			return nil, false, errFileNotGone
		}
		if f.PageID != "" {
			current, found, err := h.config.Store.Workstream(ws.ID)
			if err != nil {
				return nil, false, err
			}
			if !found || !slices.ContainsFunc(current.Pages, func(page factory.WorkstreamPage) bool { return page.ID == f.PageID }) {
				return nil, false, store.ErrFileGone
			}
		}
		// Back where it was, unless that folder is itself gone: then at the
		// top, so a restore never lands somewhere nobody can see.
		if !liveFolder(files, f.Folder) {
			f.Folder = ""
		}
		f.DeletedAt, f.DeletedWith, f.ChangedAt, f.ChangedBy = nil, "", now, v.Handle
		files[fid] = f
		changed := []string{fid}
		for id, c := range files {
			if c.DeletedWith == fid {
				c.DeletedAt, c.DeletedWith = nil, ""
				files[id] = c
				changed = append(changed, id)
			}
		}
		return changed, false, nil
	})
	if h.fileRefused(w, err) {
		return
	}
	if files[fid].CanvasID == "" {
		h.recordWorkstream(r, ws.ID, "restored file", fid)
	}
	h.publishFileChange(ws, files[fid], h.orgActor(r), false, false)
	h.write(w, http.StatusOK, h.fileForClient(r, files[fid]))
}
