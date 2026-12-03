package triage

import (
	"fmt"
	"strings"
	"testing"
	"time"

	ab "github.com/Agent-Field/codeaf/internal/afibrain"
)

// A live model's partial promise (no one it is owed to, or no one who
// owes it) is not a commitment the ledger can keep: disposal drops it and
// says so, instead of letting the write fail the whole step.
func TestAPromiseWithoutWhoOrToWhomIsDropped(t *testing.T) {
	for _, c := range []string{`{"by":"me","to":"","what":"send the deck"}`, `{"by":"","to":"@dana","what":"send the deck"}`} {
		d := run(t, `{"kind":"commitment","commitment":`+c+`,"facts":[],"confidence":0.8}`, cancelMail(), nil, nil)
		if d.Commitment != nil {
			t.Fatalf("%s kept as %+v", c, d.Commitment)
		}
		if !strings.Contains(strings.Join(d.Notes, ";"), "commitment") {
			t.Fatalf("%s dropped silently: notes %v", c, d.Notes)
		}
	}
}

// An expense paid on a card, with its amount, that asks nothing of anyone
// (no question, no next step, no deadline, no promise) is a record: it is
// filed, never left waiting. One that asks something, is still to pay by a
// date, or does not show what paid it stays open.
func TestAnExpenseThatAsksNothingIsFiled(t *testing.T) {
	paid := `{"kind":"expense","needs_you":false,"importance":0,"topic":{"key":"k","title":"Tram pass €30","match":null},
"facts":[{"slot":"merchant","value":"City Tram","confidence":0.9},{"slot":"amount","value":"€30.00","confidence":0.9},{"slot":"card","value":"card ending 0007","confidence":0.9}],"confidence":0.9}`
	d := run(t, paid, cancelMail(), nil, nil)
	if d.Close != CloseResolved || !d.Filed {
		t.Fatalf("close %q filed %v, notes %v; want the paid expense filed", d.Close, d.Filed, d.Notes)
	}
	noCard := strings.Replace(paid, `,{"slot":"card","value":"card ending 0007","confidence":0.9}`, ``, 1)
	if d := run(t, noCard, cancelMail(), nil, nil); d.Close != "" {
		t.Fatalf("an expense that does not show what paid it was filed: %+v", d)
	}
	asking := strings.Replace(paid, `"needs_you":false,`, `"needs_you":true,"question":"Business or personal?","options":["Business","Personal"],`, 1)
	if d := run(t, asking, cancelMail(), nil, nil); d.Close != "" || d.Filed {
		t.Fatalf("an expense with a question was filed: %+v", d)
	}
	// §14.8(c): a choice put to the person keeps the record open even when
	// the model says nothing needs them; the question itself is news and
	// opens no Ask.
	choice := strings.Replace(paid, `"needs_you":false,`, `"needs_you":false,"question":"Business or personal?","options":["Business","Personal"],`, 1)
	if d := run(t, choice, cancelMail(), nil, nil); d.Close != "" || d.Filed {
		t.Fatalf("an expense put to the person as a choice was filed: %+v", d)
	}
	due := strings.Replace(paid, `"importance":0,`, `"importance":0,"deadline":"2026-12-10T17:00:00Z",`, 1)
	if d := run(t, due, cancelMail(), nil, nil); d.Close != "" {
		t.Fatalf("an expense still to pay by a date was filed: %+v", d)
	}
	noAmount := strings.Replace(paid, `,{"slot":"amount","value":"€30.00","confidence":0.9}`, ``, 1)
	if d := run(t, noAmount, cancelMail(), nil, nil); d.Close != "" {
		t.Fatalf("an expense with no amount was filed: %+v", d)
	}
}

// The model reads the signal's date as the person reads their own clock:
// in the signal's zone, with its weekday and offset, never shifted to UTC,
// so a departure at 2:57 PM local is not taken as already gone at 16:54Z.
func TestTheSignalDateIsShownInItsOwnZone(t *testing.T) {
	zone := time.FixedZone("", -5*3600)
	sig := ab.Signal{ID: "s1", Source: ab.SourceGmail, Subject: "x", Body: "y", OccurredAt: time.Date(2026, 11, 29, 11, 54, 0, 0, zone)}
	req := BuildRequest(sig, nil, nil)
	if !strings.Contains(req.User, "date: Sun 29 Nov 2026 11:54 AM (2026-11-29T11:54:00-05:00)") {
		t.Fatalf("date line:\n%s", req.User)
	}
}

// A record's title names the thing and its figure from its own slots when
// the model's title leaves them out: an empty title becomes "merchant
// amount", a title with no amount gains it, and a title that has both is
// kept as the model wrote it.
func TestARecordsTitleNamesTheThingAndItsAmount(t *testing.T) {
	base := `{"kind":"expense","importance":0,"topic":{"key":"k","title":%q,"match":null},
"facts":[{"slot":"merchant","value":"City Tram","confidence":0.9},{"slot":"amount","value":"€30.00","confidence":0.9}],"confidence":0.9}`
	for _, c := range []struct{ title, want string }{
		{"", "City Tram €30.00"},
		{"Tram pass", "Tram pass €30.00"},
		{"Tram pass €30", "Tram pass €30"},
		{"City Tram €30.00 monthly pass", "City Tram €30.00 monthly pass"},
	} {
		d := run(t, fmt.Sprintf(base, c.title), cancelMail(), nil, nil)
		if d.Topic.Title != c.want {
			t.Errorf("title %q became %q, want %q", c.title, d.Topic.Title, c.want)
		}
	}
	meeting := `{"kind":"meeting_prep","importance":0,"topic":{"key":"k","title":"Review","match":null},"facts":[],"confidence":0.9}`
	if d := run(t, meeting, cancelMail(), nil, nil); d.Topic.Title != "Review" {
		t.Errorf("a kind with no record slots had its title changed to %q", d.Topic.Title)
	}
}
