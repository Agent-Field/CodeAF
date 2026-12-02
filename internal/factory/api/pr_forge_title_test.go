package api

import (
	"testing"

	"github.com/Agent-Field/codeaf/internal/factory"
)

// A reader's job carries the pull request's title as the forge shows it, apart
// from the title a public act edited; a worker's report leaves it off.
func TestAJobsPRCarriesItsForgeTitleToReadersOnly(t *testing.T) {
	pr := &factory.PullRequest{Number: 1287, URL: "u", State: factory.PROpen, ForgeTitle: "Fix duplicate charge on retried webhooks"}
	j := FromItem(factory.Item{ID: 1, Repo: "o/r", Num: 412, Kind: factory.KindIssue, PullRequest: pr})
	if j.PR.ForgeTitle != "Fix duplicate charge on retried webhooks" || j.PR.Title != "" {
		t.Fatalf("forge title %q, edited title %q", j.PR.ForgeTitle, j.PR.Title)
	}
	if back := ToItem(j).PullRequest; back.ForgeTitle != pr.ForgeTitle || back.Title != "" {
		t.Fatalf("a round trip read the titles back as %q / %q", back.ForgeTitle, back.Title)
	}
	if r := FromRunReport(factory.RunReport{PR: pr}); r.PR.ForgeTitle != "" {
		t.Fatalf("a worker's report sent forge_title %q", r.PR.ForgeTitle)
	}
}
