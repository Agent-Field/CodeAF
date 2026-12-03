package serve

import (
	"slices"
	"strings"
	"testing"

	"github.com/Agent-Field/codeaf/internal/factory/api"
)

func (o *wsOrg) libraryList(t *testing.T, who string) api.OrgLibraryList {
	t.Helper()
	var list api.OrgLibraryList
	o.do(t, who, "GET", "/v1/library", -1, nil, 200, &list)
	return list
}

func libraryPageNamed(t *testing.T, list api.OrgLibraryList, title string) api.OrgLibraryPage {
	t.Helper()
	for _, p := range list.Pages {
		if p.Title == title {
			return p
		}
	}
	t.Fatalf("no page %q in %+v", title, list.Pages)
	return api.OrgLibraryPage{}
}

// AN ORGANIZATION'S LIBRARY IS KEPT IN FOLDERS ITS PEOPLE CHOOSE. A page is
// filed under a collection and, inside it, a topic; the list names each
// collection with its page count, so the desk's Pages and collection screens
// read the engine's folders rather than guessing them.
func TestALibraryPageIsFiledInACollectionAndTopicThePersonChose(t *testing.T) {
	o := newWSOrg(t)
	var launch, refunds api.OrgLibraryPage
	o.do(t, "santosh", "POST", "/v1/library", -1, api.OrgLibraryNew{Title: "Launch checklist", Body: "Ship on Tuesday.", Folder: []string{"  Billing ", " Launches"}}, 201, &launch)
	if !slices.Equal(launch.Folder, []string{"Billing", "Launches"}) {
		t.Fatalf("filed = %+v", launch.Folder)
	}
	// A second page in "billing" joins the collection as it is already spelled.
	o.do(t, "abir", "POST", "/v1/library", -1, api.OrgLibraryNew{Title: "Refund policy", Body: "See [[Launch checklist]].", Folder: []string{"billing"}}, 201, &refunds)
	if !slices.Equal(refunds.Folder, []string{"Billing"}) {
		t.Fatalf("filed = %+v", refunds.Folder)
	}
	o.do(t, "mia", "POST", "/v1/library", -1, api.OrgLibraryNew{Title: "Loose note", Body: "Nothing filed."}, 201, nil)

	list := o.libraryList(t, "mia")
	if len(list.Collections) != 1 || list.Collections[0] != (api.OrgLibraryCollection{ID: "Billing", Title: "Billing", Pages: 2}) {
		t.Fatalf("collections = %+v", list.Collections)
	}
	if loose := libraryPageNamed(t, list, "Loose note"); loose.Folder == nil || len(loose.Folder) != 0 {
		t.Fatalf("an unfiled page's folder = %#v", loose.Folder)
	}

	// The person who added it moves it; the collections follow.
	var moved api.OrgLibraryPage
	o.do(t, "abir", "PATCH", "/v1/library/"+refunds.ID, -1, api.OrgLibraryPatch{Folder: &[]string{"Support", "Refunds"}}, 200, &moved)
	if !slices.Equal(moved.Folder, []string{"Support", "Refunds"}) || moved.Body != "See [[Launch checklist]]." {
		t.Fatalf("moved = %+v", moved)
	}
	list = o.libraryList(t, "mia")
	want := []api.OrgLibraryCollection{{ID: "Billing", Title: "Billing", Pages: 1}, {ID: "Support", Title: "Support", Pages: 1}}
	if !slices.Equal(list.Collections, want) {
		t.Fatalf("collections = %+v", list.Collections)
	}
	o.do(t, "mia", "PATCH", "/v1/library/"+refunds.ID, -1, api.OrgLibraryPatch{Folder: &[]string{}}, 403, nil)

	// The refusals say what is wrong.
	for _, bad := range [][]string{{"a", "b", "c"}, {"Billing", "  "}, {strings.Repeat("x", api.OrgLibraryFolderNameMost+1)}} {
		o.do(t, "santosh", "POST", "/v1/library", -1, api.OrgLibraryNew{Title: "Bad", Body: "x", Folder: bad}, 422, nil)
	}
}

// A PAGE SAYS HOW MANY OTHER PAGES IT LINKS TO, AND THAT NOTHING WAITS ON IT.
// Links are [[title]] or [[id|words]] naming another page, each page once; a
// link in code or to no page is not one. The organization's Library learns
// nothing (OWNER-DECISIONS §5), so no page holds a conflict or waits in Review,
// and the list says so in the fields the Personal Library uses.
func TestALibraryPageCountsItsLinksAndNothingWaitsInReview(t *testing.T) {
	o := newWSOrg(t)
	var launch api.OrgLibraryPage
	o.do(t, "santosh", "POST", "/v1/library", -1, api.OrgLibraryNew{Title: "Launch checklist", Body: "Ship on Tuesday."}, 201, &launch)
	o.do(t, "santosh", "POST", "/v1/library", -1, api.OrgLibraryNew{Title: "Refunds", Body: "x"}, 201, nil)
	body := "See [[launch checklist]], again [[" + launch.ID + "|the checklist]], [[Refunds]], [[Nowhere]] and `[[Refunds]]`.\n\n```\n[[Launch checklist]]\n```"
	var hub api.OrgLibraryPage
	o.do(t, "abir", "POST", "/v1/library", -1, api.OrgLibraryNew{Title: "Hub", Body: body}, 201, &hub)
	if hub.Links != 2 {
		t.Fatalf("hub links = %d", hub.Links)
	}
	list := o.libraryList(t, "mia")
	if got := libraryPageNamed(t, list, "Hub"); got.Links != 2 || got.HasConflict || got.ReviewPending || got.NeedsEditorialUpdate {
		t.Fatalf("hub in the list = %+v", got)
	}
	if got := libraryPageNamed(t, list, "Launch checklist"); got.Links != 0 || got.By != "santosh" {
		t.Fatalf("launch in the list = %+v", got)
	}
	if list.Pending != 0 {
		t.Fatalf("pending = %d", list.Pending)
	}
	// Every field is said, false and none included, so the desk binds the
	// engine's answer instead of filling in its own.
	var raw map[string]any
	o.do(t, "mia", "GET", "/v1/library", -1, nil, 200, &raw)
	if _, ok := raw["pending"]; !ok {
		t.Fatalf("list without pending: %v", raw)
	}
	if _, ok := raw["collections"]; !ok {
		t.Fatalf("list without collections: %v", raw)
	}
	for _, p := range raw["pages"].([]any) {
		page := p.(map[string]any)
		for _, k := range []string{"folder", "links", "has_conflict", "review_pending", "needs_editorial_update", "by"} {
			if _, ok := page[k]; !ok {
				t.Fatalf("a page without %s: %v", k, page)
			}
		}
	}
}

// A page's person files it under a collection and marks it reviewed; a change
// to its words clears the review, and only changeable people may do either.
func TestALibraryPageIsFiledAndReviewedByItsPerson(t *testing.T) {
	o := newWSOrg(t)
	var page api.OrgLibraryPage
	o.do(t, "santosh", "POST", "/v1/library", -1, api.OrgLibraryNew{Title: "Runbook", Body: "Restart the queue."}, 201, &page)
	yes := true
	o.do(t, "abir", "PATCH", "/v1/library/"+page.ID, -1, api.OrgLibraryPatch{Collection: ptr("Ops")}, 403, nil)
	o.do(t, "santosh", "PATCH", "/v1/library/"+page.ID, -1, api.OrgLibraryPatch{Collection: ptr("a/b")}, 422, nil)
	var got api.OrgLibraryPage
	o.do(t, "santosh", "PATCH", "/v1/library/"+page.ID, -1, api.OrgLibraryPatch{Collection: ptr("  On   call "), Reviewed: &yes}, 200, &got)
	if got.Collection != "On call" || !slices.Equal(got.Folder, []string{"On call"}) || got.ReviewedBy != "santosh" || got.ReviewedAt == "" {
		t.Fatalf("filed and reviewed = %+v", got)
	}
	var list api.OrgLibraryList
	o.do(t, "mia", "GET", "/v1/library", -1, nil, 200, &list)
	if len(list.Collections) != 1 || list.Collections[0].Title != "On call" || list.Pages[0].ReviewedBy != "santosh" {
		t.Fatalf("mia's Library = %+v", list)
	}
	// A reply leaves out what is empty, so the next one decodes into a fresh page.
	got = api.OrgLibraryPage{}
	o.do(t, "santosh", "PATCH", "/v1/library/"+page.ID, -1, api.OrgLibraryPatch{Body: ptr("Drain, then restart the queue.")}, 200, &got)
	if got.ReviewedBy != "" || got.ReviewedAt != "" || got.Collection != "On call" {
		t.Fatalf("after new words = %+v", got)
	}
}
