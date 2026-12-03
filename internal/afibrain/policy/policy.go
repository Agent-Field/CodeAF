// Package policy is Afi's restraint policy: the model proposes a move, the
// policy disposes. Decide is pure and deterministic. It reads the restraint
// grid (certainty × impact × reversibility), then applies trust per action
// type, the person's procedural policies, the attention budget, quiet hours
// and batching, in that order. Every Verdict names the rules that fired.
//
// Design: AFI-ARCHITECTURE.md §5 and the approved restraint grid.
package policy

import (
	"strings"
	"time"

	ab "github.com/Agent-Field/codeaf/internal/afibrain"
	"github.com/Agent-Field/codeaf/internal/automation"
)

// Impact is how much a move matters to the person.
type Impact string

const (
	ImpactMinor   Impact = "minor"
	ImpactMatters Impact = "matters"
)

// Delivery is when and where a verdict reaches the person.
type Delivery string

const (
	// DeliverNone: nothing is shown (a skip).
	DeliverNone Delivery = ""
	// DeliverNow: at once (a ping, an act with its receipt, an ask that blocks work).
	DeliverNow Delivery = "now"
	// DeliverNextMoment: at the next natural moment (brief, meeting end, end of day).
	DeliverNextMoment Delivery = "next_moment"
	// DeliverBrief: in the next morning brief.
	DeliverBrief Delivery = "brief"
	// DeliverFold: silently, in the Handled fold.
	DeliverFold Delivery = "fold"
)

// Policy rule effects (procedural memory).
const (
	// EffectSuppress: never do this action type; the move is skipped.
	EffectSuppress = "suppress"
	// EffectAsk: always ask first ("Don't do this again" sends an action type here).
	EffectAsk = "ask"
)

// Rule is one procedural policy the person taught Afi for an action type.
type Rule struct {
	ActionType string
	Effect     string
}

// Window is a daily span of local hours, [StartHour, EndHour), wrapping midnight
// when StartHour > EndHour. Equal hours mean no window.
type Window struct {
	StartHour int
	EndHour   int
}

// DefaultQuietHours is 21:00 to 08:00 local.
var DefaultQuietHours = Window{StartHour: 21, EndHour: 8}

// Contains reports whether t (already in local time) falls inside the window.
func (w Window) Contains(t time.Time) bool {
	h := t.Hour()
	switch {
	case w.StartHour == w.EndHour:
		return false
	case w.StartHour < w.EndHour:
		return h >= w.StartHour && h < w.EndHour
	default:
		return h >= w.StartHour || h < w.EndHour
	}
}

// Proposal is a move the model proposes for a Topic.
type Proposal struct {
	TopicID    string
	ActionType string
	// Certainty is the model's p that the move is right; SureAt or more is sure.
	Certainty     float64
	Impact        Impact
	Reversibility ab.Reversibility
	// TimeCritical marks a verified same-day travel disruption. A DeadlineAt
	// within PingWindow of now is time-critical on its own.
	TimeCritical bool
	DeadlineAt   *time.Time
	Importance   ab.Importance
	// ReachesOthers: the move sends, invites, replies or pays someone. It is
	// implied by Reversibility == ReachesOthers.
	ReachesOthers bool
	// FromOutsideContent: text inside a signal suggested the move. Outside
	// content never triggers an act that is hard to undo or reaches others.
	FromOutsideContent bool
}

// Context is everything about the person's situation the policy reads.
type Context struct {
	Now time.Time
	// Trust is the ladder for this proposal's action type. Only TrustTrusted
	// acts; empty reads as asks_first here (stricter than Automations).
	Trust      automation.Trust
	PingsToday int
	// QuietHours default to DefaultQuietHours when zero.
	QuietHours Window
	// Location is the person's zone; nil uses Now's zone.
	Location         *time.Location
	InFocusOrMeeting bool
	// Muted: the Topic is muted; it never pings.
	Muted bool
	// CollectionNotify is the loudest a collecting Pinned Topic allows; empty
	// means no collection limits this Topic.
	CollectionNotify ab.Notify
	Policies         []Rule
	// NaturalMoments are today's moments: the brief (the earliest), meeting
	// ends, the end of the day. They repeat the next day.
	NaturalMoments []time.Time
}

// Verdict is the policy's answer.
type Verdict struct {
	Outcome ab.Outcome
	Deliver Delivery
	At      time.Time
	Reason  string
}

// Grid and budget constants.
const (
	// SureAt is the certainty at which a move counts as sure. It equals
	// ActThreshold(DefaultCostAsk, DefaultCostWrong).
	SureAt = 0.8
	// PingWindow: a deadline this close is time-critical.
	PingWindow = 2 * time.Hour
	// MaxPingsPerDay is the attention budget.
	MaxPingsPerDay = 3
)

type column int

const (
	colEasy column = iota
	colHard
	colOthers
)

// Decide applies the restraint grid and then, in order: trust, outside
// content, procedural policies, the attention budget, quiet hours and focus,
// and batching.
func Decide(p Proposal, c Context) Verdict {
	loc := c.Location
	if loc == nil {
		loc = c.Now.Location()
	}
	now := c.Now.In(loc)
	quiet := c.QuietHours
	if quiet == (Window{}) {
		quiet = DefaultQuietHours
	}
	var why []string

	col := colEasy
	switch {
	case p.ReachesOthers || p.Reversibility == ab.ReachesOthers:
		col = colOthers
		why = append(why, "reaches other people")
	case p.Reversibility == ab.ReversibleHard:
		col = colHard
		why = append(why, "hard to undo")
	default:
		why = append(why, "easy to undo")
	}
	critical := timeCritical(p, now)
	sure := p.Certainty >= SureAt
	trusted := c.Trust == automation.TrustTrusted
	trust := c.Trust
	if trust == "" {
		trust = automation.TrustAsksFirst
	}

	// 1. The grid.
	var out ab.Outcome
	var deliver Delivery
	switch {
	case critical:
		why = append(why, "time-critical")
		out, deliver = ab.OutcomePingAsk, DeliverNow
		if col == colEasy {
			out = ab.OutcomePing
		}
	case !sure:
		why = append(why, "unsure")
		out, deliver = ab.OutcomeSkip, DeliverNone
		if col == colEasy {
			out, deliver = ab.OutcomeTell, DeliverNextMoment
		}
	case p.Impact == ImpactMinor:
		why = append(why, "minor")
		out, deliver = ab.OutcomeTell, DeliverBrief
		if col == colEasy {
			out, deliver = ab.OutcomeAct, DeliverFold
		}
	default:
		out, deliver = ab.OutcomeAsk, DeliverNextMoment
		switch col {
		case colEasy:
			out, deliver = ab.OutcomeAct, DeliverNow
		case colOthers:
			// Draft only, never send, unless this exact action type is trusted.
			if trusted {
				out, deliver = ab.OutcomeAct, DeliverNow
			} else {
				why = append(why, "trust "+string(trust))
			}
		}
	}

	// 2. Trust: only a trusted action type acts alone.
	if out == ab.OutcomeAct && !trusted {
		out, deliver = ab.OutcomeAsk, DeliverNextMoment
		why = appendOnce(why, "trust "+string(trust))
	}
	// Outside content never triggers an act that is hard to undo or reaches others.
	if p.FromOutsideContent && col != colEasy && out != ab.OutcomeSkip {
		if out == ab.OutcomeAct {
			out, deliver = ab.OutcomeAsk, DeliverNextMoment
		}
		why = append(why, "suggested by outside content")
	}

	// 3. Procedural policies.
	for _, r := range c.Policies {
		if r.ActionType != p.ActionType {
			continue
		}
		switch r.Effect {
		case EffectSuppress:
			out, deliver = ab.OutcomeSkip, DeliverNone
			why = append(why, "policy suppress")
		case EffectAsk:
			switch out {
			case ab.OutcomeAct:
				out, deliver = ab.OutcomeAsk, DeliverNextMoment
				why = append(why, "policy asks first")
			case ab.OutcomePing:
				out = ab.OutcomePingAsk
				why = append(why, "policy asks first")
			}
		}
	}

	// 4. Attention budget: a ping is rare.
	if out == ab.OutcomePing || out == ab.OutcomePingAsk {
		var no string
		switch {
		case c.Muted:
			no = "muted"
		case c.CollectionNotify == ab.NotifyNever || c.CollectionNotify == ab.NotifyBrief:
			no = "collection notifies " + string(c.CollectionNotify)
		case p.Importance < ab.ImportanceHigh:
			no = "below high importance"
		case c.PingsToday >= MaxPingsPerDay:
			no = "ping budget spent"
		}
		if no != "" {
			why = append(why, no)
			deliver = DeliverNextMoment
			if out == ab.OutcomePing {
				out = ab.OutcomeTell
			} else {
				out = ab.OutcomeAsk
			}
		}
	}
	if c.CollectionNotify == ab.NotifyNever && out == ab.OutcomeTell {
		deliver = DeliverFold
		why = append(why, "collection notifies never")
	}

	// 5. Quiet hours and focus hold everything but a critical, time-critical
	// move; quiet hours hold that one too when its deadline comes after
	// they end (waking the person gains nothing).
	held := false
	breaks := critical && p.Importance >= ab.ImportanceCritical
	if breaks && quiet.Contains(now) && p.DeadlineAt != nil && !p.DeadlineAt.Before(quietEnd(now, quiet)) {
		breaks = false
	}
	if deliver == DeliverNow && !breaks {
		switch {
		case quiet.Contains(now):
			held = true
			why = append(why, "quiet hours")
		case c.InFocusOrMeeting:
			held = true
			why = append(why, "focus")
		}
		if held {
			deliver = DeliverNextMoment
			switch out {
			case ab.OutcomePing:
				out = ab.OutcomeTell
			case ab.OutcomePingAsk:
				out = ab.OutcomeAsk
			}
		}
	}

	// 6. Batching: asks and tells wait for a natural moment unless the
	// deadline comes first.
	v := Verdict{Outcome: out, Deliver: deliver}
	switch deliver {
	case DeliverNow, DeliverFold:
		v.At = now
	case DeliverNextMoment:
		v.At = NextMoment(now, c.NaturalMoments, quiet)
	case DeliverBrief:
		v.At = nextBrief(now, c.NaturalMoments, quiet)
	}
	if !held && (deliver == DeliverNextMoment || deliver == DeliverBrief) &&
		p.DeadlineAt != nil && p.DeadlineAt.Before(v.At) && !quiet.Contains(now) && !c.InFocusOrMeeting {
		v.Deliver, v.At = DeliverNow, now
		why = append(why, "deadline before next moment")
	}
	v.Reason = string(out) + ": " + strings.Join(why, "; ")
	return v
}

func timeCritical(p Proposal, now time.Time) bool {
	if p.TimeCritical {
		return true
	}
	return p.DeadlineAt != nil && p.DeadlineAt.After(now) && p.DeadlineAt.Sub(now) <= PingWindow
}

func appendOnce(ss []string, s string) []string {
	for _, x := range ss {
		if x == s {
			return ss
		}
	}
	return append(ss, s)
}

// NextMoment is the first natural moment after now that falls outside quiet
// hours. Moments repeat daily (today's list projected to tomorrow). With no
// moment at all, it is now, or the end of quiet hours when now is quiet.
func NextMoment(now time.Time, moments []time.Time, quiet Window) time.Time {
	var best time.Time
	for _, m := range moments {
		for d := 0; d < 3; d++ {
			c := onDay(now, m, d)
			if !c.After(now) || quiet.Contains(c) {
				continue
			}
			if best.IsZero() || c.Before(best) {
				best = c
			}
			break
		}
	}
	if !best.IsZero() {
		return best
	}
	if quiet.Contains(now) {
		return quietEnd(now, quiet)
	}
	return now
}

// nextBrief is the next occurrence of the earliest moment of the day (the
// morning brief) outside quiet hours.
func nextBrief(now time.Time, moments []time.Time, quiet Window) time.Time {
	if len(moments) == 0 {
		return NextMoment(now, nil, quiet)
	}
	brief := moments[0]
	for _, m := range moments[1:] {
		if clock(m.In(now.Location())) < clock(brief.In(now.Location())) {
			brief = m
		}
	}
	return NextMoment(now, []time.Time{brief}, quiet)
}

// onDay places m's local clock time on now's date plus d days.
func onDay(now, m time.Time, d int) time.Time {
	m = m.In(now.Location())
	y, mo, da := now.Date()
	return time.Date(y, mo, da+d, m.Hour(), m.Minute(), m.Second(), 0, now.Location())
}

func clock(t time.Time) time.Duration {
	return time.Duration(t.Hour())*time.Hour + time.Duration(t.Minute())*time.Minute
}

func quietEnd(now time.Time, quiet Window) time.Time {
	y, mo, da := now.Date()
	end := time.Date(y, mo, da, quiet.EndHour, 0, 0, 0, now.Location())
	if !end.After(now) {
		end = end.AddDate(0, 0, 1)
	}
	return end
}
