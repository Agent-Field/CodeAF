package serve

import (
	"net/http"
	"sync/atomic"
	"testing"

	"github.com/Agent-Field/codeaf/internal/factory/api"
	"github.com/Agent-Field/codeaf/internal/factory/store"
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

// A PAGE DOCUMENT'S FORMAT COMES WITH ITS ACCESS: a live update reads the
// workstream once to open the document and once in the store's transaction,
// where the access check answers the page's format too, and a read or a
// snapshot reads it once. A second read for the format alone would decode the
// whole workstream again on every keystroke anyone sends.
func TestAPageDocumentReadsItsWorkstreamOncePerCheck(t *testing.T) {
	o, path, page := commentOrg(t, "edit")
	doc := "/v1/docs/ws/" + path[len("/v1/workstreams/"):] + "/page/" + page
	o.do(t, "abir", http.MethodPost, doc+"/updates", -1, api.DocUpdatePost{Update: b64("seed"), Seed: true}, 200, nil)
	var reads atomic.Int64
	stop := store.Observe(func(op string) {
		if op == "Workstream" {
			reads.Add(1)
		}
	})
	defer stop()
	count := func(what string, want int64, send func()) {
		t.Helper()
		reads.Store(0)
		send()
		if got := reads.Load(); got != want {
			t.Errorf("%s read the workstream %d times, want %d", what, got, want)
		}
	}
	count("an update", 2, func() {
		o.do(t, "abir", http.MethodPost, doc+"/updates", -1, api.DocUpdatePost{BaseSeq: 1, Update: b64("more")}, 200, nil)
	})
	count("a read", 1, func() { o.do(t, "abir", http.MethodGet, doc, -1, nil, 200, nil) })
	count("a snapshot", 1, func() {
		o.do(t, "abir", http.MethodPut, doc+"/snapshot", -1, api.DocSnapshotPut{Seq: 2, State: b64("S")}, 200, nil)
	})
}

// WHAT ONLY THE RICH SET KEEPS asks for the newest format: bold, italic,
// strike, a divider, a table and a callout, but not headings, lists, code,
// links, a plain quote or emphasis inside code.
func TestMarkdownNeedsTheRichFormatOnlyForTheRichSet(t *testing.T) {
	for md, want := range map[string]int{
		"":                             1,
		"# Plan\n\nWe ship on Friday.": 1,
		"- one\n- two\n\n1. first":     1,
		"Run `go **test**` and see [the doc](https://example.com).": 1,
		"```\n**not bold** | a | b |\n```":                          1,
		"> a plain quote":                                           1,
		"We ship **on Friday**.":                                    2,
		"We ship _soon_.":                                           2,
		"We ship ~~Thursday~~ Friday.":                              2,
		"Before\n\n---\n\nAfter":                                    2,
		"| Venue | Price |\n| --- | --- |\n| Lakeway | $1,050 |":    2,
		"> [!WARNING]\n> The venue holds 12.":                       2,
	} {
		if got := markdownPageFormat(md); got != want {
			t.Errorf("markdownPageFormat(%q) = %d, want %d", md, got, want)
		}
	}
}

// A SEED IS REFUSED BELOW WHAT THE PAGE'S MARKDOWN HOLDS. A document Afi
// wrote with a table is still format 1 until a desk opens it; an older
// editor's seed (declaring nothing) would make the table's stripped copy the
// page, so its read answers can_edit false and a seed it sends anyway is
// refused with reason page_format, while a seed declaring the rich format is
// taken, and a plain document reads and seeds as before.
func TestASeedBelowWhatThePagesMarkdownHoldsIsRefused(t *testing.T) {
	o, path, _ := commentOrg(t, "edit")
	document := func(name, md string) string {
		t.Helper()
		var f api.WorkstreamFile
		o.do(t, "santosh", http.MethodPost, path+"/files", -1, api.FileNew{Kind: "document", Name: name, BodyMD: md}, 201, &f)
		if f.PageID == "" {
			t.Fatalf("the document %q has no page: %+v", name, f)
		}
		return "/v1/docs/ws/" + path[len("/v1/workstreams/"):] + "/page/" + f.PageID
	}
	rich := document("Venues", "| Venue | Price |\n| --- | --- |\n| Lakeway | $1,050 |")
	canEdit := func(doc, format string) bool {
		t.Helper()
		var st api.DocState
		o.do(t, "abir", http.MethodGet, doc+format, -1, nil, 200, &st)
		return st.CanEdit
	}
	if canEdit(rich, "") || !canEdit(rich, "?format=2") {
		t.Fatalf("before its seed, a rich page must be read-only to an older editor and editable to a current one")
	}
	var why pageFormatRefused
	o.do(t, "abir", http.MethodPost, rich+"/updates", -1, api.DocUpdatePost{Update: b64("stripped"), Seed: true}, 403, &why)
	if why.Reason != api.DocReasonPageFormat {
		t.Fatalf("an older editor's seed was refused with %+v", why)
	}
	o.do(t, "abir", http.MethodPost, rich+"/updates", -1, api.DocUpdatePost{Update: b64("whole"), Seed: true, Format: 2}, 200, nil)

	plain := document("Notes", "# Notes\n\nWe ship on Friday.")
	if !canEdit(plain, "") {
		t.Fatalf("a plain page must stay editable to an older editor")
	}
	o.do(t, "abir", http.MethodPost, plain+"/updates", -1, api.DocUpdatePost{Update: b64("seed"), Seed: true}, 200, nil)
}
