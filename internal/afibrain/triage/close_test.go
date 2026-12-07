package triage

import (
	"strings"
	"testing"
)

// The model may propose closing the thread; only "resolved" is a proposal,
// an absent field (older cassettes) is none, and anything else is cleared.
func TestDisposeReadsACloseProposal(t *testing.T) {
	base := `{"kind":"commitment","confidence":0.9,"topic":{"key":"commit:spec","title":"Pricing spec","match":null},"facts":[]`
	d := run(t, base+`,"close":"resolved","close_reason":"you sent the spec"}`, cancelMail(), nil, nil)
	if d.Close != CloseResolved || d.CloseReason != "you sent the spec" {
		t.Fatalf("close = %q (%q), want resolved with its reason", d.Close, d.CloseReason)
	}
	if d := run(t, base+`}`, cancelMail(), nil, nil); d.Close != "" {
		t.Fatalf("an absent close is none, got %q", d.Close)
	}
	d = run(t, base+`,"close":"expired"}`, cancelMail(), nil, nil)
	if d.Close != "" || !strings.Contains(strings.Join(d.Notes, ";"), "close") {
		t.Fatalf("close %q notes %v, want an unknown close cleared and noted", d.Close, d.Notes)
	}
}
