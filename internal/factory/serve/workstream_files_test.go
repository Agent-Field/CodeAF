package serve

import (
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/acl"
	"github.com/Agent-Field/codeaf/internal/factory/api"
	"github.com/Agent-Field/codeaf/internal/factory/live"
	"github.com/Agent-Field/codeaf/internal/factory/store"
)

func fileNamed(t *testing.T, files []api.WorkstreamFile, name string) api.WorkstreamFile {
	t.Helper()
	for _, f := range files {
		if f.Name == name {
			return f
		}
	}
	t.Fatalf("no file %q in %+v", name, files)
	return api.WorkstreamFile{}
}

// FILES, BETWEEN TWO PEOPLE: santosh makes a workstream with a page and two
// sources the way an older client did, shares it with abir for edit, and the
// first read folds them in as files beside a Decisions document. abir makes a
// folder, a document and a link; santosh moves, renames and deletes; the
// folder's delete takes its files and its restore brings them back. mia, who
// cannot see the workstream, is told it does not exist.
func TestTwoPeopleShareAWorkstreamsFiles(t *testing.T) {
	o := newWSOrg(t)
	ws := o.create(t, "santosh", api.WorkstreamNew{
		Name: "Pantry",
		Pages: []factory.WorkstreamPage{
			{Title: "Brief", Kind: "page", BodyMD: "Recipes that have no photo"},
		},
		Sources: []factory.WorkstreamSource{
			{ID: "src_1", Kind: "url", Ref: "https://example.com/competitors", Title: "How competitors plan meals"},
			{ID: "src_2", Kind: "repo", Ref: "pantry-app/pantry", Title: "pantry"},
		},
		Decisions: []factory.WorkstreamDecision{{Text: "Ship weekly", State: "kept"}},
	})
	edit := []factory.Share{{Kind: "person", ID: "abir", Role: "edit"}}
	o.do(t, "santosh", "PUT", "/v1/workstreams/"+ws.ID+"/shares", -1, api.WorkstreamSharesPut{Shares: &edit, Rev: &ws.Rev}, 200, nil)
	path := "/v1/workstreams/" + ws.ID + "/files"

	var list api.WorkstreamFiles
	read := func(who, query string) {
		t.Helper()
		list = api.WorkstreamFiles{}
		o.do(t, who, "GET", path+query, -1, nil, 200, &list)
	}
	read("abir", "")
	brief := fileNamed(t, list.Files, "Brief")
	if brief.Kind != factory.FileDocument || brief.PageID == "" || brief.MadeBy.ID != "santosh" {
		t.Fatalf("the page folds in as a document = %+v", brief)
	}
	if slices.ContainsFunc(list.Files, func(f factory.WorkstreamFile) bool { return f.Name == "Decisions" }) {
		t.Fatalf("the fold makes no Decisions document; the decisions are the kept list: %+v", list.Files)
	}
	if l := fileNamed(t, list.Files, "How competitors plan meals"); l.Kind != factory.FileLink || l.URL != "https://example.com/competitors" {
		t.Fatalf("url source = %+v", l)
	}
	if r := fileNamed(t, list.Files, "pantry"); r.Kind != factory.FileRepo || r.Repo != "pantry-app/pantry" {
		t.Fatalf("repo source = %+v", r)
	}
	var got api.Workstream
	o.do(t, "santosh", "GET", "/v1/workstreams/"+ws.ID, -1, nil, 200, &got)
	if slices.ContainsFunc(got.Pages, func(p factory.WorkstreamPage) bool { return p.Kind == "decisions" }) {
		t.Fatalf("no decisions page is added behind it: %+v", got.Pages)
	}
	if len(got.Decisions) != 1 || got.Decisions[0].Text != "Ship weekly" {
		t.Fatalf("the kept decision stays in the list: %+v", got.Decisions)
	}
	n := len(list.Files)
	read("santosh", "")
	if len(list.Files) != n {
		t.Fatalf("a second read folds nothing again: %d then %d", n, len(list.Files))
	}

	var folder, doc, link api.WorkstreamFile
	o.do(t, "abir", "POST", path, -1, api.FileNew{Kind: "folder", Name: "Research"}, 201, &folder)
	o.do(t, "abir", "POST", path, -1, api.FileNew{Kind: "document", Name: "Interview notes", Folder: folder.ID, BodyMD: "Dana said"}, 201, &doc)
	o.do(t, "abir", "POST", path, -1, api.FileNew{Kind: "link", URL: "https://example.com/survey", Name: "Survey results",
		MadeBy: &factory.FileMaker{Kind: "afi", Name: "Afi"}}, 201, &link)
	// A document's first words are its first version, so History and Show
	// versions are never empty for a document someone wrote (L3 F-21).
	var vs api.PageVersions
	o.do(t, "santosh", "GET", "/v1/workstreams/"+ws.ID+"/pages/"+doc.PageID+"/versions", -1, nil, 200, &vs)
	if len(vs.Versions) != 1 || vs.Versions[0].Bytes != len("Dana said") || vs.Versions[0].By != "abir" || vs.LiveVersion != vs.Versions[0].Version {
		t.Fatalf("a new document's versions = %+v", vs)
	}
	if doc.PageID == "" || doc.Folder != folder.ID || doc.MadeBy.ID != "abir" {
		t.Fatalf("document = %+v", doc)
	}
	if link.MadeBy.Kind != "afi" || link.MadeBy.For != "abir" || !link.AgentMayEdit() {
		t.Fatalf("an agent's file = %+v", link.MadeBy)
	}
	o.do(t, "abir", "POST", path, -1, api.FileNew{Kind: "document", Name: "x", Folder: link.ID}, 422, nil)
	o.do(t, "abir", "POST", path, -1, api.FileNew{Kind: "blob", Name: "x"}, 422, nil)

	// Search finds a document by what it says.
	read("santosh", "?q=no+photo")
	if len(list.Files) != 1 || list.Files[0].Name != "Brief" {
		t.Fatalf("search by contents = %+v", list.Files)
	}

	// santosh moves the link into Research; a folder cannot move into itself.
	var moved api.WorkstreamFiles
	o.do(t, "santosh", "POST", path+"/move", -1, api.FilesMove{Files: []string{link.ID}, Folder: folder.ID}, 200, &moved)
	if moved.Files[0].Folder != folder.ID {
		t.Fatalf("moved = %+v", moved.Files)
	}
	o.do(t, "santosh", "POST", path+"/move", -1, api.FilesMove{Files: []string{folder.ID}, Folder: folder.ID}, 422, nil)

	// A rename is guarded by the file's rev, and renames a document's page.
	name := "Interview notes, Dana"
	o.do(t, "santosh", "PATCH", path+"/"+doc.ID, doc.Rev+5, api.FilePatch{Name: &name}, 412, nil)
	var renamed api.WorkstreamFile
	o.do(t, "santosh", "PATCH", path+"/"+doc.ID, doc.Rev, api.FilePatch{Name: &name, Edited: "person"}, 200, &renamed)
	if renamed.Name != name || !renamed.PersonEdited {
		t.Fatalf("renamed = %+v", renamed)
	}
	o.do(t, "santosh", "GET", "/v1/workstreams/"+ws.ID, -1, nil, 200, &got)
	if !slices.ContainsFunc(got.Pages, func(p factory.WorkstreamPage) bool { return p.ID == doc.PageID && p.Title == name }) {
		t.Fatalf("the page took the new name: %+v", got.Pages)
	}

	// The folder's delete takes its two files; its restore brings them back.
	o.do(t, "abir", "DELETE", path+"/"+folder.ID, -1, nil, 200, nil)
	read("santosh", "?deleted=1")
	if slices.ContainsFunc(list.Files, func(f api.WorkstreamFile) bool { return f.Folder == folder.ID || f.ID == folder.ID }) || len(list.Deleted) != 3 {
		t.Fatalf("after delete: live %+v deleted %+v", list.Files, list.Deleted)
	}
	o.do(t, "santosh", "POST", path+"/"+folder.ID+"/restore", -1, nil, 200, nil)
	read("santosh", "?deleted=1")
	if len(list.Deleted) != 0 || !slices.ContainsFunc(list.Files, func(f api.WorkstreamFile) bool { return f.ID == link.ID && f.Folder == folder.ID }) {
		t.Fatalf("after restore: live %+v deleted %+v", list.Files, list.Deleted)
	}
	o.do(t, "santosh", "POST", path+"/"+folder.ID+"/restore", -1, nil, 422, nil)

	// mia cannot see it: not found, for reading and for writing.
	o.do(t, "mia", "GET", path, -1, nil, 404, nil)
	o.do(t, "mia", "POST", path, -1, api.FileNew{Kind: "folder", Name: "Mine"}, 404, nil)
}

// A VIEWER READS, NEVER WRITES; AN UPLOAD COMES BACK AS IT WENT IN; A
// SHORTCUT SHOWS A FILE ELSEWHERE WITHOUT COPYING IT.
func TestFilesUploadsShortcutsAndViewers(t *testing.T) {
	o := newWSOrg(t)
	pantry := o.create(t, "santosh", api.WorkstreamNew{Name: "Pantry"})
	planner := o.create(t, "santosh", api.WorkstreamNew{Name: "Meal planner"})
	view := []factory.Share{{Kind: "person", ID: "abir", Role: "view"}}
	o.do(t, "santosh", "PUT", "/v1/workstreams/"+pantry.ID+"/shares", -1, api.WorkstreamSharesPut{Shares: &view, Rev: &pantry.Rev}, 200, nil)
	path := "/v1/workstreams/" + pantry.ID + "/files"

	var up api.WorkstreamFile
	o.do(t, "santosh", "POST", path, -1, api.FileNew{Kind: "upload", Name: "menu.pdf", Mime: "application/pdf", Data: []byte("%PDF-1.4 hello")}, 201, &up)
	if up.Upload == nil || up.Upload.Size != 14 || len(up.Upload.Blob) != 64 {
		t.Fatalf("upload = %+v", up.Upload)
	}
	r := httptest.NewRequest("GET", path+"/"+up.ID+"/content", nil)
	r.RemoteAddr = "192.0.2.1:1234"
	r.Header.Set("Authorization", "Bearer "+o.tokens["abir"])
	w := httptest.NewRecorder()
	o.h.ServeHTTP(w, r)
	if w.Code != 200 || w.Body.String() != "%PDF-1.4 hello" || w.Header().Get("Content-Type") != "application/pdf" {
		t.Fatalf("content = %d %q %q", w.Code, w.Body, w.Header().Get("Content-Type"))
	}
	o.do(t, "abir", "POST", path, -1, api.FileNew{Kind: "folder", Name: "Mine"}, 403, nil)
	o.do(t, "abir", "DELETE", path+"/"+up.ID, -1, nil, 403, nil)

	var short api.WorkstreamFile
	o.do(t, "santosh", "POST", "/v1/workstreams/"+planner.ID+"/files", -1,
		api.FileNew{Kind: "shortcut", Target: &factory.FileTarget{WS: pantry.ID, File: up.ID}}, 201, &short)
	if short.Name != "menu.pdf" || short.Target.File != up.ID || short.Upload != nil {
		t.Fatalf("shortcut = %+v", short)
	}
	o.do(t, "abir", "POST", "/v1/workstreams/"+planner.ID+"/files", -1,
		api.FileNew{Kind: "shortcut", Target: &factory.FileTarget{WS: pantry.ID, File: up.ID}}, 404, nil)
}

// A SHORTCUT TO A PROJECT A VIEWER CANNOT SEE MUST NOT LEAK ITS NAME OR TARGET.
// Member A (who sees target project T) still sees the shortcut and its name;
// member B (who sees shared project S but not T) and the operator (when T is
// private) see neither the shortcut's name nor its target ids.
func TestShortcutToHiddenProjectHidesNameAndTargetFromOtherViewers(t *testing.T) {
	o := newWSOrg(t)
	target := o.create(t, "santosh", api.WorkstreamNew{Name: "Layoff plan", Private: true})
	shared := o.create(t, "santosh", api.WorkstreamNew{Name: "Shared"})
	edit := []factory.Share{{Kind: "person", ID: "abir", Role: "edit"}}
	o.do(t, "santosh", "PUT", "/v1/workstreams/"+shared.ID+"/shares", -1, api.WorkstreamSharesPut{Shares: &edit, Rev: &shared.Rev}, 200, nil)

	var secretFile api.WorkstreamFile
	o.do(t, "santosh", "POST", "/v1/workstreams/"+target.ID+"/files", -1,
		api.FileNew{Kind: "upload", Name: "layoff-list.pdf", Mime: "application/pdf", Data: []byte("%PDF-1.4 secret")}, 201, &secretFile)

	var short api.WorkstreamFile
	o.do(t, "santosh", "POST", "/v1/workstreams/"+shared.ID+"/files", -1,
		api.FileNew{Kind: "shortcut", Target: &factory.FileTarget{WS: target.ID, File: secretFile.ID}}, 201, &short)
	if short.Name != "layoff-list.pdf" || short.Target == nil || short.Target.WS != target.ID || short.Target.File != secretFile.ID {
		t.Fatalf("created shortcut = %+v", short)
	}

	// Member A (who can see T) still sees the shortcut with its name and target.
	var listA api.WorkstreamFiles
	o.do(t, "santosh", "GET", "/v1/workstreams/"+shared.ID+"/files", -1, nil, 200, &listA)
	foundA := fileNamed(t, listA.Files, "layoff-list.pdf")
	if foundA.ID != short.ID || foundA.Target == nil || foundA.Target.WS != target.ID || foundA.Target.File != secretFile.ID {
		t.Fatalf("member A shortcut = %+v", foundA)
	}

	// Member B (who can see S but not T) and the operator (since T is private)
	// must not see the shortcut's name or target ids in the listing or search.
	for _, viewer := range []string{"abir", "owner"} {
		for _, suffix := range []string{"", "?q=layoff"} {
			w := o.raw(t, viewer, "GET", "/v1/workstreams/"+shared.ID+"/files"+suffix, nil)
			if w.Code != 200 {
				t.Fatalf("%s list%s = %d %s", viewer, suffix, w.Code, w.Body)
			}
			body := w.Body.String()
			for _, leak := range []string{"layoff-list.pdf", target.ID, secretFile.ID, short.ID} {
				if strings.Contains(body, leak) {
					t.Fatalf("%s listing%s leaked %q: %s", viewer, suffix, leak, body)
				}
			}
		}
	}

	// Direct mutations on the shortcut id must also refuse Member B as 404.
	rename := "renamed"
	o.do(t, "abir", "PATCH", "/v1/workstreams/"+shared.ID+"/files/"+short.ID, short.Rev, api.FilePatch{Name: &rename}, 404, nil)
	o.do(t, "abir", "DELETE", "/v1/workstreams/"+shared.ID+"/files/"+short.ID, -1, nil, 404, nil)
}

// BRING ALONG ON AN ORGANIZATION: what a chat made leaves one workstream's
// Files for another's once, each still itself. A document takes its page,
// its versions and its search with it, and the old workstream keeps nothing,
// not even in Recently deleted. Moving asks what moving a task asks: edit on
// both, and whoever looks after the workstream, or the person the file was
// made for. A folder never crosses, and a workstream the caller cannot edit
// is refused.
func TestFilesMoveToAnotherWorkstream(t *testing.T) {
	o := newWSOrg(t)
	from := o.create(t, "santosh", api.WorkstreamNew{Name: "Pantry"})
	to := o.create(t, "santosh", api.WorkstreamNew{Name: "Meal planner"})
	locked := o.create(t, "mia", api.WorkstreamNew{Name: "Mia's own"})
	for _, ws := range []api.Workstream{from, to} {
		edit := []factory.Share{{Kind: "person", ID: "abir", Role: "edit"}}
		o.do(t, "santosh", "PUT", "/v1/workstreams/"+ws.ID+"/shares", -1, api.WorkstreamSharesPut{Shares: &edit, Rev: &ws.Rev}, 200, nil)
	}
	path := "/v1/workstreams/" + from.ID + "/files"
	var plan, notes, folder api.WorkstreamFile
	o.do(t, "abir", "POST", path, -1, api.FileNew{Kind: "document", Name: "Launch plan", BodyMD: "Ship the oatmeal tagline",
		MadeBy: &factory.FileMaker{Kind: "chat", ID: "c1", Name: "Launch chat"}}, 201, &plan)
	o.do(t, "santosh", "POST", path, -1, api.FileNew{Kind: "link", URL: "https://example.com/notes", Name: "Santosh's notes"}, 201, &notes)
	o.do(t, "santosh", "POST", path, -1, api.FileNew{Kind: "folder", Name: "Research"}, 201, &folder)

	// abir neither looks after Pantry nor made santosh's notes.
	o.do(t, "abir", "POST", path+"/move", -1, api.FilesMove{Files: []string{notes.ID}, To: to.ID}, 403, nil)
	// A folder does not cross; a workstream abir cannot see is not there.
	o.do(t, "santosh", "POST", path+"/move", -1, api.FilesMove{Files: []string{folder.ID}, To: to.ID}, 422, nil)
	o.do(t, "abir", "POST", path+"/move", -1, api.FilesMove{Files: []string{plan.ID}, To: locked.ID}, 404, nil)

	// The chat abir's chat made was made for abir, so abir may bring it along.
	var moved api.WorkstreamFiles
	o.do(t, "abir", "POST", path+"/move", -1, api.FilesMove{Files: []string{plan.ID}, To: to.ID}, 200, &moved)
	if len(moved.Files) != 1 || moved.Files[0].WS != to.ID || moved.Files[0].ID != plan.ID || moved.Files[0].MadeBy.Name != "Launch chat" {
		t.Fatalf("moved = %+v", moved.Files)
	}
	var there, left api.WorkstreamFiles
	o.do(t, "santosh", "GET", "/v1/workstreams/"+to.ID+"/files", -1, nil, 200, &there)
	if n := len(slices.DeleteFunc(slices.Clone(there.Files), func(f factory.WorkstreamFile) bool { return f.Name != "Launch plan" })); n != 1 {
		t.Fatalf("lands once: %+v", there.Files)
	}
	o.do(t, "santosh", "GET", path+"?deleted=1", -1, nil, 200, &left)
	if slices.ContainsFunc(append(left.Files, left.Deleted...), func(f factory.WorkstreamFile) bool { return f.ID == plan.ID }) {
		t.Fatalf("the old workstream keeps nothing: %+v %+v", left.Files, left.Deleted)
	}
	var got api.Workstream
	o.do(t, "santosh", "GET", "/v1/workstreams/"+to.ID, -1, nil, 200, &got)
	if !slices.ContainsFunc(got.Pages, func(p factory.WorkstreamPage) bool {
		return p.ID == plan.PageID && p.BodyMD == "Ship the oatmeal tagline"
	}) {
		t.Fatalf("the page went with it: %+v", got.Pages)
	}
	var vs api.PageVersions
	o.do(t, "santosh", "GET", "/v1/workstreams/"+to.ID+"/pages/"+plan.PageID+"/versions", -1, nil, 200, &vs)
	if len(vs.Versions) != 1 {
		t.Fatalf("its versions went with it: %+v", vs)
	}
	var found api.WorkstreamFiles
	o.do(t, "santosh", "GET", "/v1/workstreams/"+to.ID+"/files?q=oatmeal", -1, nil, 200, &found)
	if len(found.Files) != 1 || found.Files[0].ID != plan.ID {
		t.Fatalf("search follows it: %+v", found.Files)
	}
	// santosh looks after Pantry, so santosh may move anyone's file.
	o.do(t, "santosh", "POST", path+"/move", -1, api.FilesMove{Files: []string{notes.ID}, To: to.ID}, 200, nil)
}

func TestFilesNameTheirPersonOnLegacyAndLaterReads(t *testing.T) {
	o := newPWOrg(t)
	token := o.signUpNamed(o.operatorLink(), "lena", pwOperator, "Lena Novak")
	call := func(method, path string, body any, out any) {
		t.Helper()
		r := o.do(method, path, token, body, "")
		if r.Code >= 300 {
			t.Fatalf("%s %s: %d %s", method, path, r.Code, r.Body)
		}
		if err := json.Unmarshal(r.Body.Bytes(), out); err != nil {
			t.Fatal(err)
		}
	}
	var ws api.Workstream
	call("POST", "/v1/workstreams", api.WorkstreamNew{Name: "Files", Pages: []factory.WorkstreamPage{{Title: "Brief", Kind: "page"}}}, &ws)
	for range 2 {
		var files api.WorkstreamFiles
		call("GET", "/v1/workstreams/"+ws.ID+"/files", nil, &files)
		made := fileNamed(t, files.Files, "Brief").MadeBy
		if made.ID != "lena" || made.Name != "Lena Novak" {
			t.Fatalf("Made by = %+v; want Lena Novak", made)
		}
	}
}

func TestOrganizeFileMovesRequireCurrentRevisionsAndEditAccess(t *testing.T) {
	o := newWSOrg(t)
	src := o.create(t, "santosh", api.WorkstreamNew{Name: "Source"})
	dst := o.create(t, "santosh", api.WorkstreamNew{Name: "Destination"})
	path := "/v1/workstreams/" + src.ID + "/files"
	var first, second api.WorkstreamFile
	o.do(t, "santosh", "POST", path, -1, api.FileNew{Kind: "link", Name: "One", URL: "https://example.com/1"}, 201, &first)
	o.do(t, "santosh", "POST", path, -1, api.FileNew{Kind: "document", Name: "Two", BodyMD: "Two paragraphs."}, 201, &second)
	o.do(t, "santosh", "GET", "/v1/workstreams/"+src.ID, -1, nil, 200, &src)
	body := map[string]any{"to": dst.ID, "source_rev": src.Rev, "destination_rev": dst.Rev,
		"files": []string{first.ID, second.ID}, "revisions": map[string]int{first.ID: first.Rev, second.ID: second.Rev + 1}, "confirmed": true}
	o.do(t, "santosh", "POST", path+"/organize", -1, body, 412, nil)
	var unchanged api.WorkstreamFiles
	o.do(t, "santosh", "GET", path, -1, nil, 200, &unchanged)
	if fileNamed(t, unchanged.Files, "One").Rev != first.Rev || fileNamed(t, unchanged.Files, "Two").Rev != second.Rev {
		t.Fatalf("stale batch moved a file: %+v", unchanged.Files)
	}
	body["revisions"] = map[string]int{first.ID: first.Rev, second.ID: second.Rev}
	o.do(t, "mia", "POST", path+"/organize", -1, body, 404, nil)
	body["confirmed"] = false
	var preview api.WorkstreamFiles
	o.do(t, "santosh", "POST", path+"/organize", -1, body, 200, &preview)
	if len(preview.Files) != 2 || preview.Files[0].WS != src.ID {
		t.Fatalf("expected a preview of the source files, got %+v", preview)
	}
	body["confirmed"] = true
	var moved api.WorkstreamFiles
	o.do(t, "santosh", "POST", path+"/organize", -1, body, 200, &moved)
	if len(moved.Files) != 2 || moved.Files[0].WS != dst.ID {
		t.Fatalf("expected two receipts at destination, got %+v", moved)
	}
	var project api.Workstream
	o.do(t, "santosh", "GET", "/v1/workstreams/"+dst.ID, -1, nil, 200, &project)
	if project.Rev <= dst.Rev || !slices.ContainsFunc(project.Pages, func(p factory.WorkstreamPage) bool {
		return p.ID == second.PageID && p.BodyMD == "Two paragraphs."
	}) {
		t.Fatalf("destination revision or document backing was not carried: %+v", project)
	}
}

func TestOrganizePrivateChatOutputsResolveOnlyForSourceReaders(t *testing.T) {
	o := newWSOrg(t)
	src := o.create(t, "santosh", api.WorkstreamNew{Name: "Private", Private: true})
	dst := o.create(t, "santosh", api.WorkstreamNew{Name: "Shared"})
	edit := []factory.Share{{Kind: "person", ID: "abir", Role: "edit"}}
	o.do(t, "santosh", "PUT", "/v1/workstreams/"+dst.ID+"/shares", -1, api.WorkstreamSharesPut{Shares: &edit, Rev: &dst.Rev}, 200, nil)
	o.do(t, "santosh", "GET", "/v1/workstreams/"+dst.ID, -1, nil, 200, &dst)
	source := "/v1/workstreams/" + src.ID + "/files"
	var file api.WorkstreamFile
	o.do(t, "santosh", "POST", source, -1, api.FileNew{Kind: "link", Name: "Private output title", URL: "https://example.com/private-output", FromChat: "private-chat-id"}, 201, &file)
	p := api.OrganizeFiles{FilesMove: api.FilesMove{Files: []string{file.ID}, To: dst.ID},
		SourceRev: src.Rev, DestinationRev: dst.Rev, Revisions: map[string]int{file.ID: file.Rev}, Confirmed: true}
	var moved api.OrganizeFilesResult
	o.do(t, "santosh", "POST", source+"/organize", -1, p, 200, &moved)
	alias := fileNamed(t, moved.Files, "Chat output")
	if len(moved.Receipts) != 1 || moved.Receipts[0].SourceFile != file.ID || moved.Receipts[0].File != alias.ID || moved.Receipts[0].Action != "linked" {
		t.Fatalf("output link receipt = %+v", moved.Receipts)
	}
	if alias.FromChat != "" || alias.Target != nil || alias.URL != "" || alias.ID == file.ID {
		t.Fatalf("private metadata escaped to the destination: %+v", alias)
	}
	target := "/v1/workstreams/" + dst.ID + "/files/" + alias.ID + "/output"
	o.do(t, "abir", "GET", target, -1, nil, 404, nil)
	var resolved factory.FileTarget
	o.do(t, "santosh", "GET", target, -1, nil, 200, &resolved)
	if resolved.WS != src.ID || resolved.File != file.ID {
		t.Fatalf("output no longer points to the source: %+v", resolved)
	}
	var files api.WorkstreamFiles
	o.do(t, "santosh", "GET", source, -1, nil, 200, &files)
	if fileNamed(t, files.Files, "Private output title").FromChat != "private-chat-id" {
		t.Fatal("the private chat output lost its source")
	}
}

func TestOrganizeSuggestsAVisibleDestinationWithoutMovingFiles(t *testing.T) {
	o := newWSOrg(t)
	src := o.create(t, "santosh", api.WorkstreamNew{Name: "Holding", Private: true})
	dst := o.create(t, "santosh", api.WorkstreamNew{Name: "Billing"})
	o.create(t, "mia", api.WorkstreamNew{Name: "Billing", Private: true})
	path := "/v1/workstreams/" + src.ID + "/files"
	var file api.WorkstreamFile
	o.do(t, "santosh", "POST", path, -1, api.FileNew{Kind: "link", Name: "Billing plan", URL: "https://example.com/billing"}, 201, &file)
	p := api.OrganizeFiles{FilesMove: api.FilesMove{Files: []string{file.ID}}, SourceRev: src.Rev, Revisions: map[string]int{file.ID: file.Rev}}
	var preview struct {
		To             string               `json:"to"`
		DestinationRev int                  `json:"destination_rev"`
		USD            float64              `json:"usd"`
		Files          []api.WorkstreamFile `json:"files"`
	}
	o.do(t, "santosh", "POST", path+"/organize", -1, p, 200, &preview)
	if preview.To != dst.ID || preview.DestinationRev != dst.Rev || preview.USD != 0 || len(preview.Files) != 1 || preview.Files[0].WS != src.ID {
		t.Fatalf("unexpected free preview: %+v", preview)
	}
	p.Confirmed = true
	o.do(t, "santosh", "POST", path+"/organize", -1, p, 422, nil)
}

func TestOrganizeMovesCanvasAndImportedSourceBackingRecords(t *testing.T) {
	o := newWSOrg(t)
	src := o.create(t, "santosh", api.WorkstreamNew{Name: "Old", Sources: []factory.WorkstreamSource{
		{ID: "source1", Kind: "url", Ref: "https://example.com/spec", Title: "Source notes"},
	}})
	dst := o.create(t, "santosh", api.WorkstreamNew{Name: "New"})
	const canvas = "cv_demo01234567"
	legacy, err := json.Marshal(factory.OrgCanvases{canvas: {
		ID: canvas, Workstream: src.ID, Owner: src.Owner,
	}})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(o.st.Root(), store.CanvasesFile), legacy, 0600); err != nil {
		t.Fatal(err)
	}
	path := "/v1/workstreams/" + src.ID + "/files"
	var before api.WorkstreamFiles
	o.do(t, "santosh", "GET", path, -1, nil, 200, &before)
	p := api.OrganizeFiles{FilesMove: api.FilesMove{To: dst.ID}, SourceRev: src.Rev,
		DestinationRev: dst.Rev, Revisions: map[string]int{}}
	for _, f := range before.Files {
		if f.CanvasID == canvas || f.Source == "source1" {
			p.Files = append(p.Files, f.ID)
			p.Revisions[f.ID] = f.Rev
		}
	}
	if len(p.Files) != 2 {
		t.Fatalf("expected two backed files, got %+v", before.Files)
	}
	o.do(t, "santosh", "POST", path+"/organize", -1, p, 200, nil)
	p.Confirmed = true
	var receipt api.OrganizeFilesResult
	o.do(t, "santosh", "POST", path+"/organize", -1, p, 200, &receipt)
	if len(receipt.Receipts) != 2 || receipt.Receipts[0].Action != "moved" || receipt.Receipts[1].Action != "moved" {
		t.Fatalf("expected both moves: %+v", receipt)
	}
	var from, to api.Workstream
	o.do(t, "santosh", "GET", "/v1/workstreams/"+src.ID, -1, nil, 200, &from)
	o.do(t, "santosh", "GET", "/v1/workstreams/"+dst.ID, -1, nil, 200, &to)
	if len(from.Sources) != 0 || len(to.Sources) != 1 || to.Sources[0].ID != "source1" {
		t.Fatalf("source backing did not move: %+v -> %+v", from.Sources, to.Sources)
	}
	for _, f := range receipt.Files {
		if f.Source == "source1" {
			o.do(t, "santosh", "POST", "/v1/workstreams/"+dst.ID+"/files/move", -1, api.FilesMove{To: src.ID, Files: []string{f.ID}}, 422, nil)
		}
	}

	var resource api.OrgResource
	o.do(t, "santosh", "GET", "/v1/resources/canvas/"+canvas, -1, nil, 200, &resource)
	if resource.Parent == nil || resource.Parent.ID != dst.ID {
		t.Fatalf("canvas access did not follow it: %+v", resource)
	}
	var after api.WorkstreamFiles
	o.do(t, "santosh", "GET", path, -1, nil, 200, &after)
	for _, f := range after.Files {
		if f.CanvasID == canvas || f.Source == "source1" {
			t.Fatalf("a fold resurrected a moved file: %+v", f)
		}
	}
}

func TestOrganizePrivateCanvasKeepsViewerPolicy(t *testing.T) {
	for _, differentOwner := range []bool{false, true} {
		name, owner := "same_owner", "santosh"
		if differentOwner {
			name, owner = "different_owner", "mia"
		}
		t.Run(name, func(t *testing.T) {
			o := newWSOrg(t)
			src := o.create(t, "santosh", api.WorkstreamNew{Name: "Source"})
			dst := o.create(t, owner, api.WorkstreamNew{Name: "Destination"})
			dstPath := "/v1/workstreams/" + dst.ID
			viewer := "abir"
			if differentOwner {
				viewer = "santosh"
			}
			shares := []factory.Share{{Kind: "person", ID: viewer, Role: "edit"}}
			o.do(t, owner, "PUT", dstPath+"/shares", -1, api.WorkstreamSharesPut{Shares: &shares, Rev: &dst.Rev}, 200, &dst)
			const canvas = "cv_demo01234567"
			const file = "fl_" + canvas
			_, err := o.st.EditCanvases(func(all factory.OrgCanvases) (bool, error) {
				all[canvas] = factory.OrgCanvas{ID: canvas, Workstream: src.ID, Owner: src.Owner, Private: true, PolicyPrivate: true}
				return true, nil
			})
			if err != nil {
				t.Fatal(err)
			}
			path := "/v1/workstreams/" + src.ID + "/files"
			var before api.WorkstreamFiles
			o.do(t, "santosh", "GET", path, -1, nil, 200, &before)
			at := slices.IndexFunc(before.Files, func(f factory.WorkstreamFile) bool { return f.ID == file })
			if at < 0 {
				t.Fatalf("owner cannot see own canvas file: %+v", before)
			}
			o.do(t, "santosh", "GET", "/v1/workstreams/"+src.ID, -1, nil, 200, &src)
			o.do(t, owner, "GET", dstPath, -1, nil, 200, &dst)
			p := api.OrganizeFiles{FilesMove: api.FilesMove{To: dst.ID, Files: []string{file}},
				SourceRev: src.Rev, DestinationRev: dst.Rev, Revisions: map[string]int{file: before.Files[at].Rev}}
			if differentOwner {
				o.do(t, "santosh", "POST", path+"/organize", -1, p, 403, nil)
				p.Confirmed = true
				o.do(t, "santosh", "POST", path+"/organize", -1, p, 403, nil)
				o.do(t, owner, "GET", "/v1/resources/canvas/"+canvas, -1, nil, 404, nil)
				return
			}
			p.Confirmed = true
			o.do(t, owner, "POST", path+"/organize", -1, p, 200, nil)
			var hidden, visible api.WorkstreamFiles
			o.do(t, viewer, "GET", dstPath+"/files", -1, nil, 200, &hidden)
			o.do(t, owner, "GET", dstPath+"/files", -1, nil, 200, &visible)
			hasFile := func(files api.WorkstreamFiles) bool {
				return slices.ContainsFunc(files.Files, func(f factory.WorkstreamFile) bool { return f.ID == file })
			}
			if hasFile(hidden) || !hasFile(visible) {
				t.Error("file listing did not follow the canvas viewer policy")
			}
			title := "Probed"
			o.do(t, viewer, "PATCH", dstPath+"/files/"+file, before.Files[at].Rev+1, api.FilePatch{Name: &title}, 404, nil)
			events, _, err := live.Read(o.st.Root())
			if err != nil {
				t.Fatal(err)
			}
			sawOwnerEvent := false
			for _, event := range events {
				var e api.WorkstreamEvent
				if event.Kind != api.EventWorkstreamChanged || json.Unmarshal(event.Data, &e) != nil || e.ID != dst.ID || e.PartID != file {
					continue
				}
				sees := func(who string) bool {
					r := httptest.NewRequest("GET", "/v1/events", nil)
					r.RemoteAddr = "192.0.2.1:1234"
					r.Header.Set("Authorization", "Bearer "+o.tokens[who])
					_, ok := o.h.liveForViewer(r, event)
					return ok
				}
				sawOwnerEvent = sawOwnerEvent || sees(owner)
				if sees(viewer) {
					t.Error("destination subscriber received the private canvas file event")
				}
			}
			if !sawOwnerEvent {
				t.Error("canvas owner missed the destination file event")
			}
		})
	}
}

type advanceFileMoveClock struct {
	*strings.Reader
	advance func()
}

func (r advanceFileMoveClock) Read(p []byte) (int, error) {
	r.advance()
	return r.Reader.Read(p)
}

func TestOrganizeCanvasRechecksDestinationGrantAtCommit(t *testing.T) {
	o := newWSOrg(t)
	src := o.create(t, "santosh", api.WorkstreamNew{Name: "Source"})
	dst := o.create(t, "mia", api.WorkstreamNew{Name: "Destination"})
	const canvas = "cv_commit01234567"
	_, err := o.st.EditCanvases(func(all factory.OrgCanvases) (bool, error) {
		all[canvas] = factory.OrgCanvas{ID: canvas, Workstream: src.ID, Owner: src.Owner}
		return true, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	path := "/v1/workstreams/" + src.ID + "/files"
	var files api.WorkstreamFiles
	o.do(t, "santosh", "GET", path, -1, nil, 200, &files)
	file := fileNamed(t, files.Files, "Canvas")
	o.do(t, "santosh", "GET", "/v1/workstreams/"+src.ID, -1, nil, 200, &src)
	expires := o.now.Add(time.Minute)
	_, err = o.st.AddGrant(acl.Grant{
		Resource: acl.Resource{Kind: "workstream", ID: dst.ID}, Subject: acl.Subject{Kind: "person", ID: "santosh"},
		Role: "edit", GrantedBy: acl.Principal{Kind: "person", ID: "mia"}, ExpiresAt: &expires,
	})
	if err != nil {
		t.Fatal(err)
	}
	p := api.OrganizeFiles{FilesMove: api.FilesMove{To: dst.ID, Files: []string{file.ID}}, SourceRev: src.Rev,
		DestinationRev: dst.Rev, Revisions: map[string]int{file.ID: file.Rev}}
	o.do(t, "santosh", "POST", path+"/organize", -1, p, 200, nil)
	p.Confirmed = true
	raw, err := json.Marshal(p)
	if err != nil {
		t.Fatal(err)
	}
	body := advanceFileMoveClock{strings.NewReader(string(raw)), func() { o.now = expires.Add(time.Second) }}
	r := httptest.NewRequest("POST", path+"/organize", body)
	r.RemoteAddr = "192.0.2.1:1234"
	r.Header.Set("Authorization", "Bearer "+o.tokens["santosh"])
	w := httptest.NewRecorder()
	o.h.ServeHTTP(w, r)
	if w.Code != 403 {
		t.Errorf("expired grant committed move: %d %s", w.Code, w.Body)
	}
	got, _, err := o.st.Canvas(canvas)
	if err != nil || got.Workstream != src.ID {
		t.Fatalf("canvas moved despite expiry: %+v, %v", got, err)
	}
}

// A new project's Overview is empty until someone writes it, and is not a file
// until then (walkthrough #10, #62: "Files 1" on a new project, and an empty
// page credited "Made by you").
func TestAnUnwrittenOverviewIsNotAFile(t *testing.T) {
	o := newWSOrg(t)
	ws := o.create(t, "santosh", api.WorkstreamNew{Name: "Pantry"})
	var list api.WorkstreamFiles
	o.do(t, "santosh", "GET", "/v1/workstreams/"+ws.ID+"/files", -1, nil, 200, &list)
	for _, f := range list.Files {
		if f.Name == "Overview" {
			t.Fatalf("an unwritten Overview is listed as a file: %+v", list.Files)
		}
	}
}
