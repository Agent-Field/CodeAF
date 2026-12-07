package triage

import "testing"

// The model often names the party a case waits on as it is written, not
// as a handle: "@Air Canada" rather than "@air-canada". The wait is the
// same, so it is kept as a handle; only an owner that is not a name at all
// is cleared.
func TestANextOwnerWrittenAsANameIsKeptAsAHandle(t *testing.T) {
	d := run(t, `{"kind":"expense","needs_you":false,"facts":[],"confidence":0.9,
	  "next":{"step":"refund the fare","owner":"@Pine Street  Dental","dueAt":null}}`, cancelMail(), nil, nil)
	if d.Next.Owner != "@pine-street-dental" {
		t.Fatalf("next %+v, notes %v", d.Next, d.Notes)
	}
	for _, bad := range []string{"@", "@a/b", "Pine Street", "@" + string(make([]byte, 70))} {
		if o, ok := nextOwner(bad); ok {
			t.Errorf("%q kept as %q", bad, o)
		}
	}
}
