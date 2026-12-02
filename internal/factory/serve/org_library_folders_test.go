package serve

import (
	"testing"

	"github.com/Agent-Field/codeaf/internal/factory/api"
)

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
	if got.Collection != "On call" || got.ReviewedBy != "santosh" || got.ReviewedAt == "" {
		t.Fatalf("filed and reviewed = %+v", got)
	}
	var list api.OrgLibraryList
	o.do(t, "mia", "GET", "/v1/library", -1, nil, 200, &list)
	if len(list.Collections) != 1 || list.Collections[0] != "On call" || list.Pages[0].ReviewedBy != "santosh" {
		t.Fatalf("mia's Library = %+v", list)
	}
	o.do(t, "santosh", "PATCH", "/v1/library/"+page.ID, -1, api.OrgLibraryPatch{Body: ptr("Drain, then restart the queue.")}, 200, &got)
	if got.ReviewedBy != "" || got.ReviewedAt != "" || got.Collection != "On call" {
		t.Fatalf("after new words = %+v", got)
	}
}
