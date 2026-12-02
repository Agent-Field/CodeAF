package serve

import (
	"testing"

	"github.com/Agent-Field/codeaf/internal/factory/api"
)

// A PROJECT CARRIES THE DAY ITS PEOPLE MEAN TO LOOK AT IT AGAIN. An editor
// sets it as a day, a non-day is refused, and "" clears it.
func TestWorkstreamReviewOnIsADay(t *testing.T) {
	o := newWSOrg(t)
	webhook, _, _, _ := o.orgScene(t)
	path := "/v1/workstreams/" + webhook.ID
	var got api.Workstream
	o.do(t, "mia", "PATCH", path, webhook.Rev, map[string]any{"review_on": "2026-12-15"}, 200, &got)
	if got.ReviewOn != "2026-12-15" {
		t.Fatalf("review_on = %q", got.ReviewOn)
	}
	o.do(t, "mia", "PATCH", path, got.Rev, map[string]any{"review_on": "next tuesday"}, 422, nil)
	var cleared api.Workstream
	o.do(t, "mia", "PATCH", path, got.Rev, map[string]any{"review_on": ""}, 200, &cleared)
	if cleared.ReviewOn != "" {
		t.Fatalf("cleared review_on = %q", cleared.ReviewOn)
	}
}
