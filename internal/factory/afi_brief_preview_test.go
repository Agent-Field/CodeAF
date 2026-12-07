package factory

import "testing"

func TestAfiBriefStyleUsesThePreferenceValues(t *testing.T) {
	for _, ok := range []AfiBriefStyle{{}, {"direct", "short"}, {"warm", "detailed"}, {"", "standard"}} {
		if !ok.Valid() {
			t.Errorf("%+v refused", ok)
		}
	}
	for _, bad := range []AfiBriefStyle{{"angry", ""}, {"", "long"}} {
		if bad.Valid() {
			t.Errorf("%+v accepted", bad)
		}
	}
}
