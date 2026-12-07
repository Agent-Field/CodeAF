package policy

import (
	"strings"
	"testing"
	"time"

	ab "github.com/Agent-Field/codeaf/internal/afibrain"
	"github.com/Agent-Field/codeaf/internal/automation"
)

var et = time.FixedZone("ET", -5*3600)

func at(day, h, m int) time.Time { return time.Date(2026, 12, day, h, m, 0, 0, et) }

// day is a Wednesday at 10:00 with the brief at 08:30, a meeting ending at
// 13:00 and the end of day at 17:30.
func day(now time.Time, trust automation.Trust) Context {
	return Context{
		Now:            now,
		Trust:          trust,
		Location:       et,
		QuietHours:     DefaultQuietHours,
		NaturalMoments: []time.Time{at(2, 8, 30), at(2, 13, 0), at(2, 17, 30)},
	}
}

func prop(sure bool, impact Impact, rev ab.Reversibility) Proposal {
	p := Proposal{TopicID: "t1", ActionType: "file_receipt", Certainty: 0.5, Impact: impact, Reversibility: rev, Importance: ab.ImportanceNormal}
	if sure {
		p.Certainty = 0.9
	}
	return p
}

func urgent(rev ab.Reversibility, now time.Time) Proposal {
	d := now.Add(time.Hour)
	return Proposal{TopicID: "t1", ActionType: "rebook", Certainty: 0.9, Impact: ImpactMatters, Reversibility: rev, TimeCritical: true, DeadlineAt: &d, Importance: ab.ImportanceHigh}
}

func TestDecideGridEveryCell(t *testing.T) {
	now := at(2, 10, 0)
	easy, hard, others := ab.ReversibleEasy, ab.ReversibleHard, ab.ReachesOthers
	cases := []struct {
		name      string
		p         Proposal
		trusted   ab.Outcome
		asksFirst ab.Outcome
		deliver   Delivery // when trusted
	}{
		{"sure matters easy", prop(true, ImpactMatters, easy), ab.OutcomeAct, ab.OutcomeAsk, DeliverNow},
		{"sure matters hard", prop(true, ImpactMatters, hard), ab.OutcomeAsk, ab.OutcomeAsk, DeliverNextMoment},
		{"sure matters reaches others", prop(true, ImpactMatters, others), ab.OutcomeAct, ab.OutcomeAsk, DeliverNow},
		{"sure minor easy", prop(true, ImpactMinor, easy), ab.OutcomeAct, ab.OutcomeAsk, DeliverFold},
		{"sure minor hard", prop(true, ImpactMinor, hard), ab.OutcomeTell, ab.OutcomeTell, DeliverBrief},
		{"sure minor reaches others", prop(true, ImpactMinor, others), ab.OutcomeTell, ab.OutcomeTell, DeliverBrief},
		{"unsure easy", prop(false, ImpactMatters, easy), ab.OutcomeTell, ab.OutcomeTell, DeliverNextMoment},
		{"unsure hard", prop(false, ImpactMatters, hard), ab.OutcomeSkip, ab.OutcomeSkip, DeliverNone},
		{"unsure reaches others", prop(false, ImpactMatters, others), ab.OutcomeSkip, ab.OutcomeSkip, DeliverNone},
		{"time-critical easy", urgent(easy, now), ab.OutcomePing, ab.OutcomePing, DeliverNow},
		{"time-critical hard", urgent(hard, now), ab.OutcomePingAsk, ab.OutcomePingAsk, DeliverNow},
		{"time-critical reaches others", urgent(others, now), ab.OutcomePingAsk, ab.OutcomePingAsk, DeliverNow},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			v := Decide(tc.p, day(now, automation.TrustTrusted))
			if v.Outcome != tc.trusted || v.Deliver != tc.deliver {
				t.Fatalf("trusted: got %s/%s (%q), want %s/%s", v.Outcome, v.Deliver, v.Reason, tc.trusted, tc.deliver)
			}
			v = Decide(tc.p, day(now, automation.TrustAsksFirst))
			if v.Outcome != tc.asksFirst {
				t.Fatalf("asks_first: got %s (%q), want %s", v.Outcome, v.Reason, tc.asksFirst)
			}
			if !strings.HasPrefix(v.Reason, string(v.Outcome)+": ") {
				t.Fatalf("reason %q must start with the outcome", v.Reason)
			}
		})
	}
}

func TestDecideTrustLevels(t *testing.T) {
	now := at(2, 10, 0)
	p := prop(true, ImpactMatters, ab.ReversibleEasy)
	for trust, want := range map[automation.Trust]ab.Outcome{
		automation.TrustAsksFirst: ab.OutcomeAsk,
		automation.TrustEarning:   ab.OutcomeAsk,
		automation.TrustTrusted:   ab.OutcomeAct,
		"":                        ab.OutcomeAsk, // unknown trust never acts
	} {
		if v := Decide(p, day(now, trust)); v.Outcome != want {
			t.Errorf("trust %q: got %s (%q), want %s", trust, v.Outcome, v.Reason, want)
		}
	}
}

func TestDecideReasonNamesRules(t *testing.T) {
	v := Decide(prop(true, ImpactMatters, ab.ReachesOthers), day(at(2, 10, 0), automation.TrustAsksFirst))
	if v.Reason != "ask: reaches other people; trust asks_first" {
		t.Fatalf("reason = %q", v.Reason)
	}
	v = Decide(prop(true, ImpactMatters, ab.ReversibleEasy), day(at(2, 10, 0), automation.TrustEarning))
	if v.Reason != "ask: easy to undo; trust earning" {
		t.Fatalf("reason = %q", v.Reason)
	}
}

func TestDecideOutsideContentNeverActs(t *testing.T) {
	now := at(2, 10, 0)
	for _, rev := range []ab.Reversibility{ab.ReversibleHard, ab.ReachesOthers} {
		p := prop(true, ImpactMatters, rev)
		p.FromOutsideContent = true
		v := Decide(p, day(now, automation.TrustTrusted))
		if v.Outcome != ab.OutcomeAsk || !strings.Contains(v.Reason, "outside content") {
			t.Errorf("%s: got %s (%q), want ask naming outside content", rev, v.Outcome, v.Reason)
		}
	}
	// Easy to undo stays an act: filing a receipt a mail mentioned is fine.
	p := prop(true, ImpactMatters, ab.ReversibleEasy)
	p.FromOutsideContent = true
	if v := Decide(p, day(now, automation.TrustTrusted)); v.Outcome != ab.OutcomeAct {
		t.Errorf("easy outside content: got %s", v.Outcome)
	}
}

func TestDecideReachesOthersFlagMatchesColumn(t *testing.T) {
	p := prop(true, ImpactMatters, ab.ReversibleEasy)
	p.ReachesOthers = true
	v := Decide(p, day(at(2, 10, 0), automation.TrustAsksFirst))
	if v.Outcome != ab.OutcomeAsk || !strings.Contains(v.Reason, "reaches other people") {
		t.Fatalf("got %s (%q)", v.Outcome, v.Reason)
	}
}

func TestDecidePolicies(t *testing.T) {
	now := at(2, 10, 0)
	p := prop(true, ImpactMatters, ab.ReversibleEasy)
	c := day(now, automation.TrustTrusted)
	c.Policies = []Rule{{ActionType: "other", Effect: EffectSuppress}, {ActionType: p.ActionType, Effect: EffectSuppress}}
	if v := Decide(p, c); v.Outcome != ab.OutcomeSkip || v.Deliver != DeliverNone || !strings.Contains(v.Reason, "policy suppress") {
		t.Errorf("suppress: got %s/%s (%q)", v.Outcome, v.Deliver, v.Reason)
	}
	c.Policies = []Rule{{ActionType: p.ActionType, Effect: EffectAsk}}
	if v := Decide(p, c); v.Outcome != ab.OutcomeAsk {
		t.Errorf("ask policy: got %s (%q)", v.Outcome, v.Reason)
	}
	c.Policies = []Rule{{ActionType: "other", Effect: EffectSuppress}}
	if v := Decide(p, c); v.Outcome != ab.OutcomeAct {
		t.Errorf("unrelated policy: got %s", v.Outcome)
	}
}

func TestDecideAttentionBudget(t *testing.T) {
	now := at(2, 10, 0)
	p := urgent(ab.ReversibleEasy, now)
	c := day(now, automation.TrustTrusted)
	for pings := 0; pings < MaxPingsPerDay; pings++ {
		c.PingsToday = pings
		if v := Decide(p, c); v.Outcome != ab.OutcomePing {
			t.Fatalf("ping %d: got %s (%q)", pings+1, v.Outcome, v.Reason)
		}
	}
	// The 4th ping degrades. Its deadline (11:00) comes before the next
	// moment (13:00), so it is delivered now, without a ping.
	c.PingsToday = MaxPingsPerDay
	v := Decide(p, c)
	if v.Outcome != ab.OutcomeTell || v.Deliver != DeliverNow || !strings.Contains(v.Reason, "ping budget spent") {
		t.Fatalf("4th ping: got %s/%s (%q)", v.Outcome, v.Deliver, v.Reason)
	}
	// A ping+ask over budget with a later deadline waits for the next moment.
	p = urgent(ab.ReversibleHard, now)
	p.DeadlineAt = nil
	p.TimeCritical = true // same-day travel disruption
	v = Decide(p, c)
	if v.Outcome != ab.OutcomeAsk || v.Deliver != DeliverNextMoment || !v.At.Equal(at(2, 13, 0)) {
		t.Fatalf("over-budget ping+ask: got %s/%s at %s (%q)", v.Outcome, v.Deliver, v.At, v.Reason)
	}
}

func TestDecidePingNeedsHighImportance(t *testing.T) {
	now := at(2, 10, 0)
	p := urgent(ab.ReversibleHard, now)
	p.Importance = ab.ImportanceNormal
	v := Decide(p, day(now, automation.TrustTrusted))
	if v.Outcome != ab.OutcomeAsk || !strings.Contains(v.Reason, "below high importance") {
		t.Fatalf("got %s (%q)", v.Outcome, v.Reason)
	}
}

func TestDecideDeadlineFarIsNotTimeCritical(t *testing.T) {
	now := at(2, 10, 0)
	p := urgent(ab.ReversibleEasy, now)
	p.TimeCritical = false
	d := now.Add(5 * time.Hour)
	p.DeadlineAt = &d
	if v := Decide(p, day(now, automation.TrustTrusted)); v.Outcome == ab.OutcomePing {
		t.Fatalf("a deadline 5 h out must not ping: %q", v.Reason)
	}
}

func TestDecideMutedNeverPings(t *testing.T) {
	now := at(2, 10, 0)
	c := day(now, automation.TrustTrusted)
	c.Muted = true
	v := Decide(urgent(ab.ReversibleHard, now), c)
	if v.Outcome != ab.OutcomeAsk || !strings.Contains(v.Reason, "muted") {
		t.Fatalf("got %s (%q)", v.Outcome, v.Reason)
	}
	c.Muted = false
	c.CollectionNotify = ab.NotifyBrief
	if v := Decide(urgent(ab.ReversibleHard, now), c); v.Outcome != ab.OutcomeAsk {
		t.Fatalf("collection notify brief: got %s", v.Outcome)
	}
	c.CollectionNotify = ab.NotifyPing
	if v := Decide(urgent(ab.ReversibleHard, now), c); v.Outcome != ab.OutcomePingAsk {
		t.Fatalf("collection notify ping: got %s", v.Outcome)
	}
}

func TestDecideQuietHours(t *testing.T) {
	night := at(2, 22, 0)
	c := day(night, automation.TrustTrusted)
	// A non-critical tell at 22:00 waits for tomorrow's brief.
	v := Decide(prop(false, ImpactMatters, ab.ReversibleEasy), c)
	if v.Outcome != ab.OutcomeTell || v.Deliver != DeliverNextMoment || !v.At.Equal(at(3, 8, 30)) {
		t.Fatalf("tell at 22:00: got %s/%s at %s (%q)", v.Outcome, v.Deliver, v.At, v.Reason)
	}
	// A time-critical, high (not critical) ping is held too, and loses its ping.
	v = Decide(urgent(ab.ReversibleHard, night), c)
	if v.Outcome != ab.OutcomeAsk || v.Deliver != DeliverNextMoment || !v.At.Equal(at(3, 8, 30)) || !strings.Contains(v.Reason, "quiet hours") {
		t.Fatalf("high ping at 22:00: got %s/%s at %s (%q)", v.Outcome, v.Deliver, v.At, v.Reason)
	}
	// Critical and time-critical breaks through.
	p := urgent(ab.ReversibleHard, night)
	p.Importance = ab.ImportanceCritical
	v = Decide(p, c)
	if v.Outcome != ab.OutcomePingAsk || v.Deliver != DeliverNow || !v.At.Equal(night) {
		t.Fatalf("critical ping at 22:00: got %s/%s (%q)", v.Outcome, v.Deliver, v.Reason)
	}
}

func TestDecideFocusHolds(t *testing.T) {
	now := at(2, 10, 0)
	c := day(now, automation.TrustTrusted)
	c.InFocusOrMeeting = true
	v := Decide(urgent(ab.ReversibleEasy, now), c)
	if v.Outcome != ab.OutcomeTell || v.Deliver != DeliverNextMoment || !strings.Contains(v.Reason, "focus") {
		t.Fatalf("got %s/%s (%q)", v.Outcome, v.Deliver, v.Reason)
	}
}

func TestDecideBatching(t *testing.T) {
	now := at(2, 10, 0)
	c := day(now, automation.TrustAsksFirst)
	p := prop(true, ImpactMatters, ab.ReversibleHard)
	v := Decide(p, c)
	if v.Deliver != DeliverNextMoment || !v.At.Equal(at(2, 13, 0)) {
		t.Fatalf("ask: got %s at %s", v.Deliver, v.At)
	}
	// A deadline before the next moment makes it go now.
	d := at(2, 12, 30)
	p.DeadlineAt = &d
	v = Decide(p, c)
	if v.Deliver != DeliverNow || !v.At.Equal(now) || !strings.Contains(v.Reason, "deadline before next moment") {
		t.Fatalf("blocking ask: got %s at %s (%q)", v.Deliver, v.At, v.Reason)
	}
	// "Tell in the brief" is tomorrow's brief at 10:00.
	v = Decide(prop(true, ImpactMinor, ab.ReversibleHard), c)
	if v.Deliver != DeliverBrief || !v.At.Equal(at(3, 8, 30)) {
		t.Fatalf("brief: got %s at %s", v.Deliver, v.At)
	}
}

func TestNextMoment(t *testing.T) {
	moments := []time.Time{at(2, 8, 30), at(2, 13, 0), at(2, 17, 30)}
	cases := []struct {
		now, want time.Time
	}{
		{at(2, 7, 0), at(2, 8, 30)},
		{at(2, 10, 0), at(2, 13, 0)},
		{at(2, 13, 0), at(2, 17, 30)},
		{at(2, 18, 0), at(3, 8, 30)},
		{at(2, 23, 30), at(3, 8, 30)},
	}
	for _, tc := range cases {
		if got := NextMoment(tc.now, moments, DefaultQuietHours); !got.Equal(tc.want) {
			t.Errorf("NextMoment(%s) = %s, want %s", tc.now.Format("15:04"), got, tc.want)
		}
	}
	// A moment inside quiet hours is skipped; with none, quiet ends at 08:00.
	if got := NextMoment(at(2, 22, 0), []time.Time{at(2, 21, 30)}, DefaultQuietHours); !got.Equal(at(3, 8, 0)) {
		t.Errorf("only a quiet moment: got %s", got)
	}
	if got := NextMoment(at(2, 10, 0), nil, DefaultQuietHours); !got.Equal(at(2, 10, 0)) {
		t.Errorf("no moments by day: got %s", got)
	}
}

func TestActThresholdMatchesGrid(t *testing.T) {
	if got := ActThreshold(DefaultCostAsk, DefaultCostWrong); got != SureAt {
		t.Fatalf("ActThreshold(defaults) = %v, want SureAt %v", got, SureAt)
	}
	if got := ActThreshold(1, 10); got != 0.9 {
		t.Fatalf("ActThreshold(1, 10) = %v", got)
	}
	if got := ActThreshold(1, 0); got != 1 {
		t.Fatalf("a free wrong act must never lower the bar: %v", got)
	}
	// Just under the threshold is unsure; at it, sure.
	c := day(at(2, 10, 0), automation.TrustTrusted)
	p := prop(true, ImpactMatters, ab.ReversibleEasy)
	p.Certainty = ActThreshold(DefaultCostAsk, DefaultCostWrong)
	if v := Decide(p, c); v.Outcome != ab.OutcomeAct {
		t.Fatalf("at threshold: %s", v.Outcome)
	}
	p.Certainty -= 0.01
	if v := Decide(p, c); v.Outcome != ab.OutcomeTell {
		t.Fatalf("under threshold: %s", v.Outcome)
	}
}
