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

func TestLibraryFoldersAreACollectionThenATopic(t *testing.T) {
	if got, err := LibraryFolder([]string{" Eng ", "Billing"}); err != nil || len(got) != 2 || got[0] != "Eng" {
		t.Fatalf("folder: %v %v", got, err)
	}
	if got, err := LibraryFolder(nil); err != nil || got != nil {
		t.Fatalf("unfiled: %v %v", got, err)
	}
	for _, bad := range [][]string{{"a", "b", "c"}, {" "}} {
		if _, err := LibraryFolder(bad); err == nil {
			t.Fatalf("%q must be refused", bad)
		}
	}
	cols := LibraryCollections([]OrgLibraryPage{{Folder: []string{"Eng"}}, {Folder: []string{"eng", "x"}}, {}, {Folder: []string{"Ops"}}})
	if len(cols) != 2 || cols[0] != (LibraryCollection{"Eng", 2}) || cols[1] != (LibraryCollection{"Ops", 1}) {
		t.Fatalf("collections: %+v", cols)
	}
}
