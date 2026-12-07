package main

import "testing"

// A CALL THAT HOLDS ONLY THE ROW IT PRICED STILL PRICES ITS ALIAS AT THE
// TARGET. The seam moves exactly the model the quote was made on; every other
// id, and a quote that recorded no priced id, is priced as written, so an
// unresolved alias's empty listing still refuses the call.
func TestPricedAsMovesOnlyTheQuotedModel(t *testing.T) {
	seam := pricedAs("~vendor/brain-latest", "vendor/brain-0731")
	for written, want := range map[string]string{
		"~vendor/brain-latest": "vendor/brain-0731",
		"vendor/other":         "vendor/other",
	} {
		if got := seam(written); got != want {
			t.Errorf("pricedAs seam(%q) = %q, want %q", written, got, want)
		}
	}
	if got := pricedAs("~vendor/brain-latest", "")("~vendor/brain-latest"); got != "~vendor/brain-latest" {
		t.Errorf("a quote with no priced id prices the alias as %q, want it as written", got)
	}
}
