package appwire

import (
	"encoding/json"
	"slices"
	"testing"
)

// A beat carries the person's Afi drafting through to the server only when
// sent, and hello names it.
func TestOrgPresenceBeatCarriesAfiOnlyWhenSent(t *testing.T) {
	for _, tc := range []struct{ params, body string }{
		{`{"connection":"c","item":{"kind":"canvas","id":"cv_1"},"part":"f_1","afi":{"state":"drafting","frame":"f_1"}}`,
			`{"item":{"kind":"canvas","id":"cv_1"},"part":"f_1","afi":{"state":"drafting","frame":"f_1"}}`},
		{`{"connection":"c","item":{"kind":"canvas","id":"cv_1"},"part":"f_1","afi":null}`, `{"item":{"kind":"canvas","id":"cv_1"},"part":"f_1"}`},
		{`{"connection":"c","item":{"kind":"canvas","id":"cv_1"}}`, `{"item":{"kind":"canvas","id":"cv_1"}}`},
	} {
		e := &orgTaskActionEngine{}
		if _, err := methods["factory.org_presence"].call(e, []byte(tc.params)); err != nil {
			t.Fatal(err)
		}
		body, _ := json.Marshal(e.request.Body)
		if string(body) != tc.body {
			t.Fatalf("body = %s, want %s", body, tc.body)
		}
		if !slices.Contains(helloFeatures(t, e), FeatureOrgPresenceAfi) {
			t.Fatalf("hello is missing %q", FeatureOrgPresenceAfi)
		}
	}
	bad := `{"connection":"c","item":{"kind":"canvas","id":"cv_1"},"afi":{"state":"asking","frame":"f_1"}}`
	if _, err := methods["factory.org_presence"].call(&orgTaskActionEngine{}, []byte(bad)); err == nil {
		t.Fatal("an afi state other than drafting was sent")
	}
}
