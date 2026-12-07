package serve

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/acl"
	"github.com/Agent-Field/codeaf/internal/factory/api"
	"github.com/Agent-Field/codeaf/internal/factory/canvasrpc"
	"github.com/Agent-Field/codeaf/internal/factory/store"
)

// The original listing is the oracle for both the wire reply and read costs.
func (h *Handler) filesAsReadPerFile(ws factory.OrgWorkstream, viewer Viewer, files map[string]factory.WorkstreamFile, q string) (live, deleted []factory.WorkstreamFile, err error) {
	pages := map[string]factory.WorkstreamPage{}
	for _, p := range ws.Pages {
		pages[p.ID] = p
	}
	open, err := h.config.Store.OpenPageComments(ws.ID)
	if err != nil {
		return nil, nil, err
	}
	nameOf := h.personNames()
	q = strings.ToLower(strings.TrimSpace(q))
	for _, f := range files {
		// A canvas file follows the canvas's lifetime, keeping its links for Undo.
		if f.CanvasID != "" {
			canvas, exists, e := h.config.Store.Canvas(f.CanvasID)
			if e != nil {
				return nil, nil, e
			}
			if !exists || !can(viewer, h.canvasItem(canvas), acl.VerbView) {
				continue
			}
			if h.config.Canvas != nil {
				var summary struct {
					Trashed string `json:"trashed"`
				}
				if e := h.config.Canvas.Call(context.Background(), f.CanvasID, map[string]any{"cmd": "summary"}, &summary); e == nil && summary.Trashed != "" {
					continue
				}
			}
		}
		// Resolve names at the read boundary so imported files and renamed people stay current.
		if f.MadeBy.Kind == factory.MakerPerson && f.MadeBy.ID != "" {
			f.MadeBy.Name = nameOf(f.MadeBy.ID)
		}
		if p, ok := pages[f.PageID]; ok && f.Kind == factory.FileDocument {
			f.Name = firstNonEmpty(p.Title, f.Name)
			vs, err := h.config.Store.PageVersions(ws.ID, p.ID)
			if err != nil {
				return nil, nil, err
			}
			f.Versions = len(vs)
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

func (h *Handler) listWorkstreamFilesPerFile(w http.ResponseWriter, r *http.Request) {
	ws, v, ok := h.findWorkstream(w, r)
	if !ok {
		return
	}
	files, err := h.foldFiles(ws)
	if h.fileRefused(w, err) {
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
	out.Files, deleted, err = h.filesAsReadPerFile(ws, v, files, q)
	if h.failed(w, err) {
		return
	}
	if r.URL.Query().Get("deleted") == "1" {
		out.Deleted = nonNil(deleted)
	}
	// A child reads its parent's files, read-only, when the reader can see
	// the parent.
	parentID, err := h.config.Store.WorkstreamParent(ws.ID)
	if h.failed(w, err) {
		return
	}
	if parentID != "" {
		if parent, ok, err := h.config.Store.Workstream(parentID); err == nil && ok && v.canSee(parent) {
			pf, err := h.foldFiles(parent)
			if h.failed(w, err) {
				return
			}
			if fresh, ok, err := h.config.Store.Workstream(parent.ID); err == nil && ok {
				parent = fresh
			}
			from, _, err := h.filesAsReadPerFile(parent, v, pf, q)
			if h.failed(w, err) {
				return
			}
			out.From = &api.FilesFrom{ID: parent.ID, Name: parent.Name, Files: from}
		}
	}
	h.write(w, http.StatusOK, out)
}

func TestFilesListingBatchesReadsAcrossTheVisibleParent(t *testing.T) {
	for _, size := range []int{20, 100} {
		t.Run(fmt.Sprint(size), func(t *testing.T) {
			o := newWSOrg(t)
			installFilesSummaryFixture(t, o)
			parent, child := addListingFiles(t, o, size)
			path := "/v1/workstreams/" + child + "/files?deleted=1"
			readOracle := func(who string) *httptest.ResponseRecorder {
				r := authRequest(httptest.NewRequest("GET", path, nil))
				r.Header.Set("Authorization", "Bearer "+o.tokens[who])
				r.SetPathValue("id", child)
				w := httptest.NewRecorder()
				o.h.listWorkstreamFilesPerFile(w, r)
				return w
			}
			ops := []string{"Canvases", "PageVersions", "PageVersionCounts", "OpenPageComments", "Workstream", "CanvasWorkstreams", "GrantsOn", "GrantsOnMany"}
			var want *httptest.ResponseRecorder
			before := countStoreReads(func() { want = readOracle("santosh") }, ops...)
			oldCalls := readFilesSummaryCalls(t, o)
			unique := size / 4
			wantOld := map[string]int{"Canvases": size/2 + 4, "PageVersions": size/2 + 1, "PageVersionCounts": 0,
				"OpenPageComments": 2, "Workstream": size/2 + 6, "CanvasWorkstreams": 0, "GrantsOn": unique + 3, "GrantsOnMany": 0}
			if !reflect.DeepEqual(before, wantOld) {
				t.Fatalf("per-file metadata reads = %v, want %v", before, wantOld)
			}
			if len(oldCalls) != size/2-2 || countSummaryID(oldCalls, "cv_shared") != 3 {
				t.Fatalf("per-file summary calls = %v", oldCalls)
			}

			clearFilesSummaryCalls(t, o)
			var got *httptest.ResponseRecorder
			after := countStoreReads(func() {
				got = identityRequest(o.h, "GET", path, "", o.tokens["santosh"], nil)
			}, ops...)
			if got.Code != http.StatusOK || want.Code != got.Code || got.Body.String() != want.Body.String() {
				t.Fatalf("file listing differs from the per-file oracle (status %d vs %d, body lengths %d vs %d)", got.Code, want.Code, got.Body.Len(), want.Body.Len())
			}
			wantReads := map[string]int{"Canvases": 3, "PageVersions": 0, "PageVersionCounts": 2,
				"OpenPageComments": 2, "Workstream": 6, "CanvasWorkstreams": 2, "GrantsOn": 2, "GrantsOnMany": 2}
			if !reflect.DeepEqual(after, wantReads) {
				t.Fatalf("listing metadata reads = %v, want %v", after, wantReads)
			}
			calls := readFilesSummaryCalls(t, o)
			if len(calls) != unique-1 {
				t.Fatalf("summary calls = %v, want %d", calls, unique-1)
			}
			slices.Sort(calls)
			if len(slices.Compact(slices.Clone(calls))) != len(calls) || slices.Contains(calls, "cv_hidden") || slices.Contains(calls, "cv_missing") {
				t.Fatalf("duplicate or unreadable summaries: %v", calls)
			}

			var reply api.WorkstreamFiles
			if err := json.Unmarshal(got.Body.Bytes(), &reply); err != nil {
				t.Fatal(err)
			}
			doc := fileNamed(t, reply.Files, "Document 00")
			if doc.Versions != 2 || doc.OpenComments != 1 || doc.MadeBy.Name == "saved handle" ||
				len(reply.Deleted) != 1 || reply.From == nil || reply.From.ID != parent {
				t.Fatalf("file facts = %+v, deleted=%v, parent=%+v", doc, reply.Deleted, reply.From)
			}
			for _, id := range []string{"cv_hidden", "cv_missing", "cv_trashed"} {
				if slices.ContainsFunc(reply.Files, func(f factory.WorkstreamFile) bool { return f.CanvasID == id }) {
					t.Fatalf("listing disclosed %s", id)
				}
			}
			if !slices.ContainsFunc(reply.Files, func(f factory.WorkstreamFile) bool { return f.CanvasID == "cv_error" }) {
				t.Fatal("a summary failure hid its file")
			}

			got = identityRequest(o.h, "GET", path, "", o.tokens["abir"], nil)
			want = readOracle("abir")
			if got.Code != http.StatusOK || got.Body.String() != want.Body.String() || strings.Contains(got.Body.String(), `"from":`) {
				t.Fatalf("listing for the child's viewer got status %d and body %s", got.Code, got.Body)
			}
		})
	}
}

func TestFilesListingStopsWhenCanvasSummaryIsCanceled(t *testing.T) {
	for _, folded := range []bool{false, true} {
		t.Run(fmt.Sprint(folded), func(t *testing.T) {
			o := newWSOrg(t)
			installFilesSummaryFixture(t, o)
			ws := o.create(t, "santosh", api.WorkstreamNew{Name: "Project"}).ID
			addListingCanvas(t, o, ws, "cv_slow")
			root := o.st.CanvasRoot()
			if folded {
				if _, err := o.st.EditWorkstreamFiles(ws, o.now.Format(time.RFC3339Nano), func(files map[string]factory.WorkstreamFile) ([]string, bool, error) {
					files["f_slow"] = factory.WorkstreamFile{Kind: factory.FileCanvas, CanvasID: "cv_slow", Name: "Slow canvas"}
					return []string{"f_slow"}, true, nil
				}); err != nil {
					t.Fatal(err)
				}
			}

			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			r := httptest.NewRequest("GET", "/v1/workstreams/"+ws+"/files", nil).WithContext(ctx)
			r.Header.Set("Authorization", "Bearer "+o.tokens["santosh"])
			w := httptest.NewRecorder()
			done := make(chan struct{})
			go func() {
				defer close(done)
				o.h.ServeHTTP(w, r)
			}()
			t.Cleanup(func() {
				// Release the fixture even if the handler did not pass the context.
				_ = os.WriteFile(filepath.Join(root, "release"), nil, 0o600)
				select {
				case <-done:
				case <-time.After(3 * time.Second):
					t.Error("listing is still running after releasing the fixture")
				}
			})
			deadline := time.Now().Add(3 * time.Second)
			for {
				if _, err := os.Stat(filepath.Join(root, "slow-started")); err == nil {
					break
				}
				if time.Now().After(deadline) {
					t.Fatal("listing did not reach the slow canvas")
				}
				time.Sleep(10 * time.Millisecond)
			}
			cancel()
			select {
			case <-done:
			case <-time.After(time.Second):
				t.Fatal("listing remained blocked after the request was canceled")
			}
			if w.Body.Len() != 0 || w.Header().Get("Content-Type") != "" {
				t.Fatalf("canceled listing wrote an HTTP response: %s", w.Body)
			}
		})
	}
}

func addListingFiles(t *testing.T, o *wsOrg, size int) (parent, child string) {
	t.Helper()
	parent = o.create(t, "santosh", api.WorkstreamNew{Name: "Parent"}).ID
	child = o.create(t, "santosh", api.WorkstreamNew{Name: "Child"}).ID
	hidden := o.create(t, "mia", api.WorkstreamNew{Name: "Hidden"}).ID
	canvasNames := []string{"cv_shared", "cv_trashed", "cv_error", "cv_hidden", "cv_missing"}
	for i := len(canvasNames); i < size/4; i++ {
		canvasNames = append(canvasNames, fmt.Sprintf("cv_%02d", i))
	}
	buildFiles := func(ws string, docs int, names []string) ([]factory.WorkstreamPage, map[string]factory.WorkstreamFile) {
		t.Helper()
		var pages []factory.WorkstreamPage
		files := make(map[string]factory.WorkstreamFile)
		for i := range docs {
			id := fmt.Sprintf("page-%02d", i)
			page := factory.WorkstreamPage{ID: id, Title: fmt.Sprintf("Document %02d", i), Kind: "page"}
			pages = append(pages, page)
			f := factory.WorkstreamFile{Kind: factory.FileDocument, PageID: id, Name: "Old version of the title",
				MadeBy: factory.FileMaker{Kind: factory.MakerPerson, ID: "santosh", Name: "saved handle"}}
			if ws == child && i == docs-1 {
				f.DeletedAt = &o.now
			}
			files[fmt.Sprintf("d%02d", i)] = f
		}
		for i, id := range names {
			files[fmt.Sprintf("c%02d", i)] = factory.WorkstreamFile{Kind: factory.FileCanvas, CanvasID: id, Name: id}
		}
		return pages, files
	}
	var childCanvases []string
	for _, id := range canvasNames {
		childCanvases = append(childCanvases, id, id)
		if id == "cv_hidden" {
			addListingCanvas(t, o, hidden, id)
		} else if id != "cv_missing" {
			addListingCanvas(t, o, child, id)
		}
	}
	addListingCanvas(t, o, parent, "cv_parent")
	childPages, childFiles := buildFiles(child, size/2, childCanvases)
	parentPages, parentFiles := buildFiles(parent, 1, []string{"cv_parent", "cv_shared"})
	if _, err := o.st.EditWorkstreams(func(all factory.OrgWorkstreams) ([]string, error) {
		p, c, private := all[parent], all[child], all[hidden]
		p.Pages, c.Pages, c.Parent, private.Private = parentPages, childPages, parent, true
		all[parent], all[child], all[hidden] = p, c, private
		return []string{parent, child, hidden}, nil
	}); err != nil {
		t.Fatal(err)
	}
	// Direct grants can reach the child without giving the viewer its parent.
	o.do(t, "santosh", "POST", accessWorkstreamPath(child)+"/grants", -1, personGrant("abir", "view"), 201, nil)
	for ws, files := range map[string]map[string]factory.WorkstreamFile{child: childFiles, parent: parentFiles} {
		if _, err := o.st.EditWorkstreamFiles(ws, o.now.Format(time.RFC3339Nano), func(kept map[string]factory.WorkstreamFile) ([]string, bool, error) {
			ids := make([]string, 0, len(files))
			for id, file := range files {
				kept[id] = file
				ids = append(ids, id)
			}
			return ids, true, nil
		}); err != nil {
			t.Fatal(err)
		}
		for v := range 2 {
			_, _, err := o.st.AddPageVersion(ws, "page-00", store.PageVersion{BodyMD: fmt.Sprintf("Version %d", v)})
			if err != nil {
				t.Fatal(err)
			}
		}
		if err := o.st.EditPageComments(func(w store.PageCommentWrite) error {
			thread := factory.PageCommentThread{ID: ws + "-open-thread", WS: ws, PageID: "page-00"}
			if err := w.Add(thread); err != nil {
				return err
			}
			thread.ID, thread.Resolved = ws+"-resolved-thread", &factory.PageCommentResolved{}
			return w.Add(thread)
		}); err != nil {
			t.Fatal(err)
		}
	}
	return parent, child
}

func addListingCanvas(t *testing.T, o *wsOrg, ws, id string) {
	t.Helper()
	if _, err := o.st.EditCanvases(func(all factory.OrgCanvases) (bool, error) {
		all[id] = factory.OrgCanvas{ID: id, Workstream: ws, Owner: factory.WorkstreamOwner{Kind: "person", ID: "santosh"}, CreatedAt: o.now}
		return true, nil
	}); err != nil {
		t.Fatal(err)
	}
}

func installFilesSummaryFixture(t *testing.T, o *wsOrg) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the canvas response fixture uses a Unix shell")
	}
	sidecar := filepath.Join(t.TempDir(), "canvas")
	script := `#!/bin/sh
IFS= read -r request || :
case "$request" in
  *'"cmd":"summary"'*) ;;
  *) exit 1 ;;
esac
printf '%s\n' "$request" >> "$3/summary-calls"
case "$request" in
  *'"id":"cv_slow"'*)
    : > "$3/slow-started"
    while [ ! -f "$3/release" ]; do sleep .02; done
    ;;
  *'"id":"cv_trashed"'*) printf '%s\n' '{"trashed":"yesterday"}'; exit 0 ;;
  *'"id":"cv_error"'*) exit 1 ;;
esac
printf '%s\n' '{"title":"Canvas title"}'
`
	if err := os.WriteFile(sidecar, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	o.h.config.Canvas = canvasrpc.New(sidecar, o.st.CanvasRoot())
}

func readFilesSummaryCalls(t *testing.T, o *wsOrg) []string {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(o.st.CanvasRoot(), "summary-calls"))
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, line := range strings.Split(strings.TrimSpace(string(raw)), "\n") {
		var request struct {
			ID string `json:"id"`
		}
		if err := json.Unmarshal([]byte(line), &request); err != nil {
			t.Fatal(err)
		}
		ids = append(ids, request.ID)
	}
	return ids
}

func clearFilesSummaryCalls(t *testing.T, o *wsOrg) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(o.st.CanvasRoot(), "summary-calls"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
}

func countSummaryID(calls []string, id string) int {
	count := 0
	for _, call := range calls {
		if call == id {
			count++
		}
	}
	return count
}

func TestFilesListingCancelsWhileCanvasHasAnotherRequest(t *testing.T) {
	o := newWSOrg(t)
	installFilesSummaryFixture(t, o)
	ws := o.create(t, "santosh", api.WorkstreamNew{Name: "Project"}).ID
	addListingCanvas(t, o, ws, "cv_slow")
	if _, err := o.st.EditWorkstreamFiles(ws, o.now.Format(time.RFC3339Nano), func(files map[string]factory.WorkstreamFile) ([]string, bool, error) {
		files["f_slow"] = factory.WorkstreamFile{Kind: factory.FileCanvas, CanvasID: "cv_slow", Name: "Slow canvas"}
		return []string{"f_slow"}, true, nil
	}); err != nil {
		t.Fatal(err)
	}
	root := o.st.CanvasRoot()
	prior := make(chan error, 1)
	var listingDone <-chan struct{}
	go func() {
		prior <- o.h.config.Canvas.Call(context.Background(), "cv_slow", map[string]any{"cmd": "summary"}, nil)
	}()
	t.Cleanup(func() {
		if err := os.WriteFile(filepath.Join(root, "release"), nil, 0o600); err != nil {
			t.Error(err)
		}
		select {
		case err := <-prior:
			if err != nil {
				t.Error(err)
			}
		case <-time.After(3 * time.Second):
			t.Error("the earlier summary did not finish after release")
		}
		if listingDone != nil {
			select {
			case <-listingDone:
			case <-time.After(3 * time.Second):
				t.Error("the listing did not finish after release")
			}
		}
	})
	deadline := time.Now().Add(3 * time.Second)
	for {
		if _, err := os.Stat(filepath.Join(root, "slow-started")); err == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the earlier summary did not acquire its turn")
		}
		time.Sleep(10 * time.Millisecond)
	}

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	r := httptest.NewRequest("GET", "/v1/workstreams/"+ws+"/files", nil).WithContext(ctx)
	r.Header.Set("Authorization", "Bearer "+o.tokens["santosh"])
	w := httptest.NewRecorder()
	grants := make(chan struct{}, 1)
	stop := store.Observe(func(op string) {
		if op == "GrantsOnMany" {
			select {
			case grants <- struct{}{}:
			default:
			}
		}
	})
	defer stop()
	done := make(chan struct{})
	listingDone = done
	go func() {
		defer close(done)
		o.h.ServeHTTP(w, r)
	}()
	select {
	case <-grants:
	case <-time.After(3 * time.Second):
		t.Fatal("listing did not reach canvas sight")
	}
	select {
	case <-done:
		t.Fatal("listing returned before the earlier call released the canvas")
	case <-time.After(100 * time.Millisecond):
	}
	cancel()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("canceled listing waited for the earlier summary to finish")
	}
	if w.Body.Len() != 0 || w.Header().Get("Content-Type") != "" || len(readFilesSummaryCalls(t, o)) != 1 {
		t.Fatalf("canceled listing started a second summary or wrote a response: %s", w.Body)
	}
}
