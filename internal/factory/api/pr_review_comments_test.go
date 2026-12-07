package api

import (
	"testing"

	"github.com/Agent-Field/codeaf/internal/factory"
)

// Each review on a job's pull request carries how many inline comments it
// left, zero included, once the feedback was read; unknown stays absent, and
// a worker's report never sends the count or the ids behind it.
func TestAReviewCarriesItsInlineCommentCountOnceFeedbackWasRead(t *testing.T) {
	pr := &factory.PullRequest{Number: 1287, URL: "u", State: factory.PROpen, FeedbackTracked: true,
		Reviews: []factory.PRReview{{ID: 81, By: "sam", State: "commented"}, {ID: 82, By: "lena", State: "approved"}, {By: "old", State: "commented"}},
		FeedbackItems: []factory.PRFeedback{
			{ID: "inline:1", CommentID: 1, ReviewID: 81}, {ID: "inline:2", CommentID: 2, ReviewID: 81},
			{ID: "conversation:3", CommentID: 3},
		}}
	j := FromItem(factory.Item{ID: 1, Repo: "o/r", Num: 412, Kind: factory.KindIssue, PullRequest: pr})
	got := j.PR.Reviews
	if got[0].Comments == nil || *got[0].Comments != 2 || got[1].Comments == nil || *got[1].Comments != 0 || got[2].Comments != nil {
		t.Fatalf("comment counts %v %v %v", got[0].Comments, got[1].Comments, got[2].Comments)
	}
	unread := *pr
	unread.FeedbackTracked = false
	if j := FromItem(factory.Item{ID: 1, Repo: "o/r", Num: 412, Kind: factory.KindIssue, PullRequest: &unread}); j.PR.Reviews[0].Comments != nil {
		t.Fatal("a review carried a count before its feedback was read")
	}
	report := FromRunReport(factory.RunReport{PR: pr})
	for _, r := range report.PR.Reviews {
		if r.Comments != nil {
			t.Fatalf("a worker's report sent a review's count %v", *r.Comments)
		}
	}
	for _, f := range report.PR.FeedbackItems {
		if f.ReviewID != 0 {
			t.Fatalf("a worker's report sent a comment's review id %d", f.ReviewID)
		}
	}
	if pr.FeedbackItems[0].ReviewID != 81 {
		t.Fatal("building the report changed the runner's own pull request")
	}
}
