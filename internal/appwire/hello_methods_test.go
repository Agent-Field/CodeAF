package appwire

import (
	"slices"
	"testing"
)

// The handshake lists every method the wire answers, sorted, so the desk
// can read live availability rather than keep its own list.
func TestHelloListsEveryMethodSorted(t *testing.T) {
	names := methodNames()
	if len(names) != len(methods) || !slices.IsSorted(names) {
		t.Fatalf("methods %d of %d, sorted=%v", len(names), len(methods), slices.IsSorted(names))
	}
	if !slices.Contains(names, "org.library.review") {
		t.Fatal("a registered method is missing from hello")
	}
}
