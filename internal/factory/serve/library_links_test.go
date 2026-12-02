package serve

import "testing"

func TestLibraryLinksCountsDistinctTargets(t *testing.T) {
	body := "See [[Relay]] and [[relay|the relay]], [[Ports]], and [docs](https://x.test/a) twice [again](https://x.test/a)."
	if got := libraryLinks(body); got != 3 {
		t.Fatalf("links = %d, want 3", got)
	}
	if libraryLinks("no links") != 0 {
		t.Fatal("plain words counted a link")
	}
}
