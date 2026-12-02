package factory

import "testing"

func TestALibraryPageCountsTheLinksItsWordsMake(t *testing.T) {
	body := "See [the plan](https://x.test/plan) and [[Billing]].\n[not a link] and [also](two words)\n![img](a.png)"
	if got := LibraryLinkCount(body); got != 4 {
		t.Fatalf("links: %d", got)
	}
	if LibraryLinkCount("") != 0 {
		t.Fatal("empty page has no links")
	}
}
