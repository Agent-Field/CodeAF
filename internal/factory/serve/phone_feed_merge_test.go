package serve

import (
	"fmt"
	"slices"
	"testing"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
	"github.com/Agent-Field/codeaf/internal/phonefeed"
)

// A merge needs the person's review on the desktop job page (#3163): mergeJob
// refuses every request from the phone with 403 factory.MergeReviewRequired.
// So the phone feed must never list "merge" among a decision's actions, even
// for a job whose gate would let a merge through from the desktop.
func TestPhoneFeedNeverOffersMergeOnAJobThatCanMerge(t *testing.T) {
	f, it := mergeFixture(t, nil)
	// A merge the forge refused is the person's to look at, so the job reads
	// needs_you and a person may press Merge again; with a question still open
	// on the job the phone carries its decision row.
	if err := f.st.Update(it.ID, func(it *factory.Item) error {
		it.Merging = &factory.MergeRun{State: factory.MergeFailed, Why: "the forge would not merge it"}
		it.QKind, it.Question = factory.QKindStep, "Which release note should the merge carry?"
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	var job api.Job
	f.request(t, "GET", fmt.Sprintf("/v1/jobs/%d", it.ID), "operator-secret", nil, 200, &job)
	if job.State != api.StateNeedsYou || job.NeedsYou == nil || !job.Can.Merge {
		t.Fatalf("fixture must be a mergeable needs_you job: state %s needs %+v can.merge %t", job.State, job.NeedsYou, job.Can.Merge)
	}
	var page phonefeed.Page
	f.request(t, "GET", "/v1/phone/needs", "operator-secret", nil, 200, &page)
	for _, row := range page.Rows {
		if row.ID != fmt.Sprintf("job:%d:decision", it.ID) {
			continue
		}
		if slices.Contains(row.Actions, "merge") {
			t.Errorf("the phone offered a merge it would refuse: actions %v", row.Actions)
		}
		// The decision's own actions stay: only the merge is withdrawn.
		if !slices.Equal(row.Actions, []string{"answer"}) {
			t.Errorf("the decision's other actions changed: actions %v", row.Actions)
		}
		return
	}
	t.Fatalf("phone feed omitted the merge-failed decision: %+v", page.Rows)
}
