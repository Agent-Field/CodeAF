package catalog

import (
	"context"
	"net/http"
	"testing"
)

// The rows as the router publishes them on 2026-12-06: two floating aliases
// (one a ":tee" variant) whose own endpoint listings are empty and whose
// alias_target names the model that carries the rates, an alias row cached
// before alias_target was read, and an ordinary row.
const pricedIDRows = `{"data":[
  {"id":"~deepseek/deepseek-flash-latest","canonical_slug":"~deepseek/deepseek-flash-latest",
   "alias_target":{"slug":"deepseek/deepseek-v4.1-flash-1017"},"pricing":{"prompt":"0.00000002","completion":"0.0000002"}},
  {"id":"~deepseek/deepseek-flash-latest:tee","canonical_slug":"~deepseek/deepseek-flash-latest",
   "alias_target":{"slug":"deepseek/deepseek-v4.1-flash-1017"},"pricing":{"prompt":"0.0000003","completion":"0.0000012"}},
  {"id":"~vendor/untargeted-latest","pricing":{"prompt":"0.000001","completion":"0.000002"}},
  {"id":"deepseek/deepseek-v4.1-flash-1017","pricing":{"prompt":"0.00000002","completion":"0.0000002"}}
]}`

// A FLOATING ALIAS IS PRICED AT ITS TARGET'S ENDPOINT LISTING, a variant on
// the variant's own lane; everything else, and every alias this catalog
// cannot resolve, is priced as written and so is still refused.
func TestPricedIDNamesTheListingThatCarriesAModelsRates(t *testing.T) {
	c := Load(context.Background(), Options{
		BaseURL: DefaultBaseURL, Dir: t.TempDir(),
		HTTPClient: catalogClient(t, http.StatusOK, pricedIDRows, nil),
	})
	for written, want := range map[string]string{
		"~deepseek/deepseek-flash-latest":      "deepseek/deepseek-v4.1-flash-1017",
		"~deepseek/deepseek-flash-latest:high": "deepseek/deepseek-v4.1-flash-1017",
		"~deepseek/deepseek-flash-latest:tee":  "deepseek/deepseek-v4.1-flash-1017:tee",
		"deepseek/deepseek-v4.1-flash-1017":    "deepseek/deepseek-v4.1-flash-1017",
		"~vendor/untargeted-latest":            "~vendor/untargeted-latest",
		"~vendor/never-listed":                 "~vendor/never-listed",
	} {
		if got := c.PricedID(written); got != want {
			t.Errorf("PricedID(%q) = %q, want %q", written, got, want)
		}
	}
	// The row answers for itself, so a caller holding only the row it priced
	// (and not the catalog) prices it the same way.
	for id, want := range map[string]string{
		"~deepseek/deepseek-flash-latest:tee": "deepseek/deepseek-v4.1-flash-1017:tee",
		"~vendor/untargeted-latest":           "~vendor/untargeted-latest",
	} {
		row, ok := c.Model(id)
		if !ok {
			t.Fatalf("no row %q", id)
		}
		if got := row.PricedID(); got != want {
			t.Errorf("row %q PricedID() = %q, want %q", id, got, want)
		}
	}
	var none *Catalog
	if got := none.PricedID("~deepseek/deepseek-flash-latest"); got != "~deepseek/deepseek-flash-latest" {
		t.Errorf("a missing catalog priced the alias as %q, want it as written", got)
	}
}
