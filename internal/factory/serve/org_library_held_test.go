package serve

import (
	"net/http"
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
)

// A LEARNED PAGE WAITS FOR REVIEW BEFORE ANYONE READS IT. Members neither list,
// open nor search it; the operator lists it as review_pending and decides.
// Accept publishes it; Not right drops it, so a dropped suggestion never
// reaches the Library (OWNER-DECISIONS §5).
func TestALearnedOrgPageWaitsForTheOperatorsReview(t *testing.T) {
	o := newWSOrg(t)
	now := time.Now().UTC()
	if _, err := o.st.EditOrgLibrary(func(all factory.OrgLibrary) error {
		all["lb_learned1"] = factory.OrgLibraryPage{ID: "lb_learned1", Title: "Webhook retries", Body: "Retry for 72 hours.", By: factory.OrgLearnedBy, Learned: true, Held: true, CreatedAt: now, UpdatedAt: now}
		all["lb_learned2"] = factory.OrgLibraryPage{ID: "lb_learned2", Title: "Wrong guess", Body: "Never mind.", By: factory.OrgLearnedBy, Learned: true, Held: true, CreatedAt: now, UpdatedAt: now}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if pages := o.library(t, "abir"); len(pages) != 0 {
		t.Fatalf("a member lists held pages: %+v", pages)
	}
	o.do(t, "abir", "GET", "/v1/library/lb_learned1", -1, nil, http.StatusNotFound, nil)
	var list api.OrgLibraryList
	o.do(t, "owner", "GET", "/v1/library", -1, nil, http.StatusOK, &list)
	if len(list.Pages) != 2 || !list.Pages[0].ReviewPending || list.Pending != 2 {
		t.Fatalf("operator list = %+v", list)
	}
	o.do(t, "abir", "POST", "/v1/library/lb_learned1/review", -1, api.OrgLibraryReview{Decision: "accepted"}, http.StatusForbidden, nil)
	o.do(t, "owner", "POST", "/v1/library/lb_learned1/review", -1, api.OrgLibraryReview{Decision: "accepted"}, http.StatusOK, nil)
	o.do(t, "owner", "POST", "/v1/library/lb_learned2/review", -1, api.OrgLibraryReview{Decision: "not_right"}, http.StatusOK, nil)
	pages := o.library(t, "abir")
	if len(pages) != 1 || pages[0].ID != "lb_learned1" || pages[0].ReviewPending {
		t.Fatalf("after review abir lists %+v", pages)
	}
	o.do(t, "owner", "GET", "/v1/library/lb_learned2", -1, nil, http.StatusNotFound, nil)
}
