package serve

import (
	"net/http"
	"testing"

	"github.com/Agent-Field/codeaf/internal/factory/api"
)

// pageFormatRefused is a refusal's reason and words.
type pageFormatRefused struct {
	Error  string `json:"error"`
	Reason string `json:"reason"`
}

// pageFormatIn is one page's format as a reader of its workstream gets it.
func (o *wsOrg) pageFormatIn(t *testing.T, who, path, page string) int {
	t.Helper()
	var got api.Workstream
	o.do(t, who, http.MethodGet, path, -1, nil, 200, &got)
	for _, p := range got.Pages {
		if p.ID == page {
			return p.Format
		}
	}
	t.Fatalf("%s has no page %s", path, page)
	return 0
}

// A PAGE'S FORMAT ONLY RISES (api.FeatureOrgPageFormat): every page reads
// format 1 until someone who can edit raises it, a lower or equal format
// changes nothing, one the server does not know is refused, and a patch of
// the pages never moves it.
func TestAPageFormatOnlyRises(t *testing.T) {
	o, path, page := commentOrg(t, "comment")
	if f := o.pageFormatIn(t, "abir", path, page); f != 1 {
		t.Fatalf("a new page reads format %d", f)
	}
	at := path + "/pages/" + page + "/format"
	o.do(t, "abir", http.MethodPost, at, -1, api.PageFormatSet{Format: 2}, 403, nil)
	for _, bad := range []int{0, 3, -1} {
		o.do(t, "santosh", http.MethodPost, at, -1, api.PageFormatSet{Format: bad}, 422, nil)
	}
	o.do(t, "santosh", http.MethodPost, path+"/pages/pg_nope/format", -1, api.PageFormatSet{Format: 2}, 404, nil)
	var got api.PageFormat
	o.do(t, "santosh", http.MethodPost, at, -1, api.PageFormatSet{Format: 1}, 200, &got)
	if got.Format != 1 || got.PageID != page || got.WorkstreamID != path[len("/v1/workstreams/"):] {
		t.Fatalf("raising to 1 answered %+v", got)
	}
	var before api.Workstream
	o.do(t, "santosh", http.MethodGet, path, -1, nil, 200, &before)
	o.do(t, "santosh", http.MethodPost, at, -1, api.PageFormatSet{Format: 2}, 200, &got)
	if got.Format != 2 {
		t.Fatalf("raised %+v", got)
	}
	var lowered api.PageFormat
	o.do(t, "santosh", http.MethodPost, at, -1, api.PageFormatSet{Format: 1}, 200, &lowered)
	if lowered.Format != 2 {
		t.Fatalf("lowering answered %+v", lowered)
	}
	var after api.Workstream
	o.do(t, "abir", http.MethodGet, path, -1, nil, 200, &after)
	pg := after.Pages[len(after.Pages)-1]
	if pg.ID != page || pg.Format != 2 || pg.Rev != before.Pages[len(before.Pages)-1].Rev {
		t.Fatalf("after the raise the page reads %+v", pg)
	}

	// A patch of the pages that says format 1 (or none) keeps 2; a new page
	// may start at a format the server knows, and none other.
	pages := after.Pages
	pages[len(pages)-1].Format = 1
	pages[len(pages)-1].Title = "Launch plan, again"
	var patched api.Workstream
	o.do(t, "santosh", http.MethodPatch, path, after.Rev, map[string]any{"pages": pages}, 200, &patched)
	if f := o.pageFormatIn(t, "santosh", path, page); f != 2 {
		t.Fatalf("a patch moved the format to %d", f)
	}
	o.do(t, "santosh", http.MethodPatch, path, patched.Rev, map[string]any{"pages": append(patched.Pages, api.WorkstreamPage{Title: "Rich", Format: 3})}, 422, nil)
}

// A WRITER BELOW THE PAGE'S FORMAT IS REFUSED, AND READS GO ON: once a page
// is raised, an update, snapshot, version save or restore that declares an
// older format (or none) is refused 403 page_format with the words to
// update, and a read declaring none answers can_edit false; declaring the
// page's format writes as before. Before the raise nothing changes for a
// client that declares nothing.
func TestAWriterBelowThePageFormatIsRefused(t *testing.T) {
	o, path, page := commentOrg(t, "edit")
	doc := "/v1/docs/ws/" + path[len("/v1/workstreams/"):] + "/page/" + page
	base := path + "/pages/" + page
	o.do(t, "abir", http.MethodPost, doc+"/updates", -1, api.DocUpdatePost{Update: b64("seed"), Seed: true}, 200, nil)
	o.do(t, "abir", http.MethodPost, base+"/versions", -1, api.PageVersionNew{BodyMD: "Launch", Reason: "manual"}, 201, nil)
	var st api.DocState
	o.do(t, "abir", http.MethodGet, doc, -1, nil, 200, &st)
	if !st.CanEdit || st.Format != 1 {
		t.Fatalf("before the raise abir reads %+v", st)
	}

	o.do(t, "santosh", http.MethodPost, base+"/format", -1, api.PageFormatSet{Format: 2}, 200, nil)
	refused := func(method, at string, body any) {
		t.Helper()
		var why pageFormatRefused
		o.do(t, "abir", method, at, -1, body, 403, &why)
		if why.Reason != api.DocReasonPageFormat || why.Error != "Update WorkAF to edit this page." {
			t.Fatalf("%s %s refused with %+v", method, at, why)
		}
	}
	refused(http.MethodPost, doc+"/updates", api.DocUpdatePost{BaseSeq: 1, Update: b64("strip")})
	refused(http.MethodPost, doc+"/updates", api.DocUpdatePost{BaseSeq: 1, Update: b64("strip"), Format: 1})
	refused(http.MethodPut, doc+"/snapshot", api.DocSnapshotPut{Seq: 1, State: b64("S")})
	refused(http.MethodPost, base+"/versions", api.PageVersionNew{BodyMD: "Stripped", Reason: "idle"})
	refused(http.MethodPost, base+"/restore", api.PageRestore{Version: 1})
	o.do(t, "abir", http.MethodPost, doc+"/updates", -1, map[string]any{"base_seq": 1, "update": b64("x"), "format": -1}, 422, nil)

	// Reading and following go on; the editor that knows less may not edit.
	o.do(t, "abir", http.MethodGet, doc, -1, nil, 200, &st)
	if st.CanEdit || st.Compact || st.Format != 2 || st.Seq != 1 || len(st.Updates) != 1 {
		t.Fatalf("an older reader reads %+v", st)
	}
	o.do(t, "abir", http.MethodGet, doc+"?format=1", -1, nil, 200, &st)
	if st.CanEdit {
		t.Fatalf("format 1 may edit %+v", st)
	}
	o.do(t, "abir", http.MethodGet, doc+"?format=x", -1, nil, 422, nil)
	o.do(t, "abir", http.MethodGet, doc+"?format=2", -1, nil, 200, &st)
	if !st.CanEdit || st.Format != 2 {
		t.Fatalf("format 2 reads %+v", st)
	}
	var viewer api.DocState
	o.do(t, "santosh", http.MethodGet, doc+"?format=3", -1, nil, 200, &viewer)
	if !viewer.CanEdit || viewer.Format != 2 {
		t.Fatalf("a newer editor reads %+v", viewer)
	}

	// Declaring the page's format writes as before.
	var up api.DocUpdated
	o.do(t, "abir", http.MethodPost, doc+"/updates", -1, api.DocUpdatePost{BaseSeq: 1, Update: b64("table"), Format: 2}, 200, &up)
	if up.Seq != 2 {
		t.Fatalf("stamped %+v", up)
	}
	o.do(t, "abir", http.MethodPut, doc+"/snapshot", -1, api.DocSnapshotPut{Seq: 2, State: b64("S2"), Format: 2}, 200, nil)
	var saved api.PageVersion
	o.do(t, "abir", http.MethodPost, base+"/versions", -1, api.PageVersionNew{BodyMD: "Launch, with a table", Reason: "manual", Format: 2}, 201, &saved)
	if saved.Format != 2 {
		t.Fatalf("saved %+v", saved)
	}
	var restored api.PageVersion
	o.do(t, "abir", http.MethodPost, base+"/restore", -1, api.PageRestore{Version: 1, Format: 2}, 201, &restored)
	if restored.Format != 2 || restored.RestoredFrom != 1 {
		t.Fatalf("restored %+v", restored)
	}
	var versions api.PageVersions
	o.do(t, "abir", http.MethodGet, base+"/versions", -1, nil, 200, &versions)
	if versions.Format != 2 || len(versions.Versions) != 3 {
		t.Fatalf("versions %+v", versions)
	}
	var one api.PageVersion
	o.do(t, "abir", http.MethodGet, base+"/versions/1", -1, nil, 200, &one)
	if one.Format != 2 {
		t.Fatalf("version 1 %+v", one)
	}
}
