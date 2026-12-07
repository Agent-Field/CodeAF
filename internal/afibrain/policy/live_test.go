package policy

import (
	"strings"
	"testing"
	"time"

	ab "github.com/Agent-Field/codeaf/internal/afibrain"
	"github.com/Agent-Field/codeaf/internal/automation"
)

// Quiet hours break only for a critical move that cannot wait for them to
// end: one whose deadline comes after quiet hours end waits for the morning,
// one with no deadline or a deadline inside the night does not.
// AFI-ARCHITECTURE §14.7 (owner, 3 Dec): approved as built.
func TestQuietHoursBreakOnlyWhenWaitingIsTooLate(t *testing.T) {
	night := at(3, 5, 0)
	c := day(night, automation.TrustTrusted)
	p := urgent(ab.ReversibleHard, night)
	p.Importance = ab.ImportanceCritical
	later := at(3, 12, 30) // after quiet hours end at 08:00
	p.DeadlineAt = &later
	if v := Decide(p, c); v.Deliver == DeliverNow || !strings.Contains(v.Reason, "quiet hours") {
		t.Fatalf("a critical move due at 12:30 woke the person at 05:00: %s/%s (%q)", v.Outcome, v.Deliver, v.Reason)
	}
	soon := night.Add(time.Hour)
	p.DeadlineAt = &soon
	if v := Decide(p, c); v.Outcome != ab.OutcomePingAsk || v.Deliver != DeliverNow {
		t.Fatalf("a critical move due at 06:00 waited: %s/%s (%q)", v.Outcome, v.Deliver, v.Reason)
	}
	p.DeadlineAt = nil
	if v := Decide(p, c); v.Deliver != DeliverNow {
		t.Fatalf("a critical move with no deadline waited: %s/%s (%q)", v.Outcome, v.Deliver, v.Reason)
	}
}
