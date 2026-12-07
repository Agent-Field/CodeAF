package github

import (
	"context"
	"testing"
	"time"

	forge "github.com/Agent-Field/codeaf/internal/praf/github"
)

// A followed pull request keeps the title GitHub shows as a read fact, open or
// merged, without claiming a public act edited it: Title stays empty, so a
// later push still writes the job's own title.
func TestAFollowedPRKeepsTheTitleGitHubShows(t *testing.T) {
	for _, state := range []string{"open", "closed"} {
		m := newMemAPI(time.Now())
		m.followed = map[string]forge.Pull{"acme/api#7": {Number: 7, State: state, Merged: state == "closed", HeadSHA: "h", Base: "main", Title: "Fix duplicate charge on retried webhooks"}}
		got, err := New(m, nil, nil).FollowPR(context.Background(), "acme", "api", 7)
		if err != nil {
			t.Fatal(err)
		}
		if got.ForgeTitle != "Fix duplicate charge on retried webhooks" || got.Title != "" {
			t.Fatalf("%s: forge title %q, edited title %q", state, got.ForgeTitle, got.Title)
		}
	}
}
