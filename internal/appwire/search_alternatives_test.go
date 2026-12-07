package appwire

import (
	"slices"
	"testing"
)

// An empty search offers the nearest queries that a real search found
// something for, each with its count, and never the query itself.
func TestAnEmptySearchOffersNearQueriesWithCounts(t *testing.T) {
	if got := nearQueries("invoice rounding fix"); !slices.Equal(got[:3], []string{"invoice rounding", "rounding fix", "invoice fix"}) {
		t.Fatalf("near queries = %q", got)
	}
	if got := nearQueries("invoices"); !slices.Equal(got, []string{"invoic"}) {
		t.Fatalf("single word = %q", got)
	}
	tried := 0
	alts := searchAlternatives("invoice rounding fix", func(q string) (SearchAlternative, bool) {
		tried++
		if q == "rounding fix" {
			return SearchAlternative{Query: q}, true
		}
		return SearchAlternative{Query: q, Count: 3}, true
	})
	if len(alts) != 2 || alts[0].Query != "invoice rounding" || alts[1].Query != "invoice fix" || tried != 3 {
		t.Fatalf("alternatives = %+v after %d tries", alts, tried)
	}
}
