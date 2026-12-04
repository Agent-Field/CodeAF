package factory

import (
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Agent-Field/codeaf/internal/automation"
)

// ── A STANDING ORDER IN AN ORGANIZATION'S WORKSTREAM ───────────────────────
//
// An organization's standing order is KEPT AND RUN BY THE ORGANIZATION'S
// SERVER (fix wave X1, final run E4 F0 and F6). Until 2026-11-17 it lived on
// the computer of the person who made it and ran in their own clock as a
// general agent with their shell over their whole home; nobody else could see
// it, and with that computer off nothing ran. Now:
//
//   - It is kept with the workstream, and everyone who can see the workstream
//     sees it in People and rules › Keeps running. Only the person who looks
//     after the workstream adds, switches or removes one.
//   - Each run is ONE TASK in the workstream: Came from the order, done by
//     Afi, owned by the owner of incoming work, in the order's group. It asks
//     its owner "Run … now?" first unless "Start without asking" covers what
//     one run may spend; Go runs the workstream's agent on the server, in the
//     task's own seat, with the workstream's tools and nothing else; Stop on
//     the task stops it.
//   - It runs only where the server runs Afi (a model key from the operator).
//     A server that cannot still keeps a draft switched off, which spends
//     nothing; it refuses to switch one on or run it until the key arrives.
//
// The schedule is internal/automation's, so "every Monday at 09:00" is read
// and said exactly as a Personal order's is.

// The bounds an organization's standing order is kept within.
const (
	// WorkstreamOrdersMost is how many orders one workstream keeps.
	WorkstreamOrdersMost = RulesOrdersMost
	// workstreamOrderDoesMost bounds what one does, as a task's request is.
	workstreamOrderDoesMost  = 4000
	workstreamOrderTitleMost = 80
)

// OrderAskPrefix is the id of a run's own "Run … now?" Ask: "order:<run>".
const OrderAskPrefix = "order:"

// OrderGroupPrefix is the id of an order's group in Tasks: "order:<id>".
const OrderGroupPrefix = "order:"

// WorkstreamOrder is one standing order an organization's workstream keeps.
type WorkstreamOrder struct {
	// TrustOverride is absent on orders that follow the workstream spend rules.
	TrustOverride WorkstreamOrderTrust `json:"trust_override,omitempty"`
	ID            string               `json:"id"`
	WS            string               `json:"ws"`
	// Title is its short name, Does the brief each run carries out.
	Title string `json:"title"`
	Does  string `json:"does"`
	// Every and Zone are its schedule (automation.Schedule): a cron line
	// ("0 9 * * 1") or an interval ("1h"), read in Zone.
	Every string `json:"every"`
	Zone  string `json:"zone,omitempty"`
	// On says it runs. Off keeps it, with nothing run.
	On bool `json:"on"`
	// BudgetPerRunUSD, when set, is the most one run may spend; with "Start
	// without asking" at or above it, a run starts without asking.
	BudgetPerRunUSD float64 `json:"budget_per_run_usd,omitempty"`
	// Next is when it next runs (RFC 3339), empty while it is off.
	Next string `json:"next,omitempty"`
	// Runs counts its runs; the newest run's number names its task.
	Runs      int64     `json:"runs"`
	CreatedBy PersonRef `json:"created_by"`
	// WordsBy is who wrote its title and brief, as a kind of writer
	// (TaskByPerson, TaskByAfi, …), written by the server only; each run's
	// task carries it (TaskCreate.WordsBy reads the same way). Empty on an
	// order kept before it, which reads as not a person.
	WordsBy   string `json:"words_by,omitempty"`
	CreatedAt string `json:"created_at"`
	UpdatedAt string `json:"updated_at"`
	Rev       int    `json:"rev"`
	// Trigger, when set, runs the order on an event instead of a schedule
	// (Every is then empty and Next stays empty).
	Trigger *OrderTrigger `json:"trigger,omitempty"`
	// CISeenSHA is the newest default-branch commit whose failed CI this
	// order has already run for: each failing commit runs it once.
	CISeenSHA string `json:"ci_seen_sha,omitempty"`
}

// OrderTriggerCIFailed runs an order when the default branch's CI fails on a
// repository linked to the workstream.
const OrderTriggerCIFailed = "ci_failed"

// OrderTrigger is the event an order runs on.
type OrderTrigger struct {
	Kind string `json:"kind" enum:"ci_failed"`
	// Repo is "owner/name", one of the workstream's repo sources.
	Repo string `json:"repo"`
}

// Check is t made ready to keep, or why it cannot be. A CI order names what
// one run may spend, so its per-run price is known before it is switched on.
func (t OrderTrigger) Check(budgetPerRunUSD float64) (OrderTrigger, error) {
	t.Kind, t.Repo = strings.TrimSpace(t.Kind), strings.Trim(strings.TrimSpace(t.Repo), "/")
	if t.Kind != OrderTriggerCIFailed {
		return t, TaskInvalid(`an automation's trigger is "ci_failed"`)
	}
	owner, name, ok := strings.Cut(t.Repo, "/")
	if !ok || owner == "" || name == "" || strings.Contains(name, "/") {
		return t, TaskInvalid(`a CI trigger names its repository as "owner/name"`)
	}
	if budgetPerRunUSD <= 0 {
		return t, TaskInvalid("an order run by CI failures names what one run may spend")
	}
	return t, nil
}

// Schedule is the order's schedule.
func (o WorkstreamOrder) Schedule() automation.Schedule {
	return automation.Schedule{Every: o.Every, Zone: o.Zone}
}

// NextAfter is when o next runs after now, or zero when it never will.
func (o WorkstreamOrder) NextAfter(now time.Time) time.Time {
	next, err := o.Schedule().Next(now)
	if err != nil {
		return time.Time{}
	}
	return next
}

// NextAt is o.Next read, zero when it has none.
func (o WorkstreamOrder) NextAt() time.Time {
	at, err := time.Parse(time.RFC3339Nano, o.Next)
	if err != nil {
		return time.Time{}
	}
	return at
}

// When says o's schedule in a person's words: "every Monday at 09:00", or
// its trigger: "when CI fails on acme/api's default branch".
func (o WorkstreamOrder) When(now time.Time) string {
	if o.Trigger != nil {
		return "when CI fails on " + o.Trigger.Repo + "'s default branch"
	}
	return automation.Describe(o.Schedule(), now)
}

// WorkstreamOrderTrust is the trust rung selected by the order's steward.
type WorkstreamOrderTrust string

const (
	OrderTrustAsksFirst WorkstreamOrderTrust = "asks_first"
	OrderTrustEarning   WorkstreamOrderTrust = "earning"
	OrderTrustTrusted   WorkstreamOrderTrust = "trusted"
)

func (t WorkstreamOrderTrust) Valid() bool {
	return t == OrderTrustAsksFirst || t == OrderTrustEarning || t == OrderTrustTrusted
}

// EffectiveTrust is the order's rung under the current workstream spend rules.
func (o WorkstreamOrder) EffectiveTrust(rules WorkstreamRules) WorkstreamOrderTrust {
	if o.StartsAlone(rules) {
		return OrderTrustTrusted
	}
	if o.TrustOverride == OrderTrustEarning {
		return OrderTrustEarning
	}
	return OrderTrustAsksFirst
}

// WorkstreamOrderTrustEvent records a steward's change in the order's revision.
type WorkstreamOrderTrustEvent struct {
	Kind          string               `json:"kind"`
	OrderID       string               `json:"order_id"`
	Actor         string               `json:"actor"`
	At            string               `json:"at"`
	PreviousTrust WorkstreamOrderTrust `json:"previous_trust"`
	NewTrust      WorkstreamOrderTrust `json:"new_trust"`
	Rev           int                  `json:"rev"`
}

// StartsAlone says a run of o starts without asking under rules: only when
// it names what one run may spend and "Start without asking" covers that.
// The desk's wsOrders.ts startsAlone reads the same rule.
func (o WorkstreamOrder) StartsAlone(rules WorkstreamRules) bool {
	return (o.TrustOverride == "" || o.TrustOverride == OrderTrustTrusted) &&
		o.BudgetPerRunUSD > 0 && rules.StartWithoutAskingUSD > 0 && o.BudgetPerRunUSD <= rules.StartWithoutAskingUSD
}

// WorkstreamOrderNew is what a new order is made from.
type WorkstreamOrderNew struct {
	Title string `json:"title,omitempty"`
	// When is "every 0 9 * * 1" or "every 1h": a repeating schedule, the
	// spelling orders.preview reads.
	When            string  `json:"when"`
	Zone            string  `json:"zone,omitempty"`
	Does            string  `json:"does"`
	On              *bool   `json:"on,omitempty"`
	BudgetPerRunUSD float64 `json:"budget_per_run_usd,omitempty"`
	// WordsBy only ever lowers trust in its words (TaskCreate.WordsBy).
	WordsBy string `json:"words_by,omitempty"`
	// AfiTurn is the desk's Afi turn that made it (TaskCreate.AfiTurn); a
	// new order alone reads it, never an Edit.
	AfiTurn string `json:"afi_turn,omitempty"`
	// Trigger runs it on an event in place of When, which is then empty.
	Trigger *OrderTrigger `json:"trigger,omitempty"`
}

// WorkstreamOrderPatch is what may change on an order: on, trust, or its
// words and schedule (Title, Does, When, Zone, BudgetPerRunUSD), one kind of
// change per write.
type WorkstreamOrderPatch struct {
	On    *bool                 `json:"on,omitempty"`
	Trust *WorkstreamOrderTrust `json:"trust,omitempty"`
	// The edit: any of these, each left as it is when absent. When is
	// "every …" as on a new order; a zero budget clears what one run may
	// spend.
	Title           *string  `json:"title,omitempty"`
	Does            *string  `json:"does,omitempty"`
	When            *string  `json:"when,omitempty"`
	Zone            *string  `json:"zone,omitempty"`
	BudgetPerRunUSD *float64 `json:"budget_per_run_usd,omitempty"`
	// WordsBy, on an edit of Title or Does, only ever lowers trust in the new
	// words (WorkstreamOrderNew.WordsBy).
	WordsBy string `json:"words_by,omitempty"`
	// Edit replaces the order's title, schedule, brief and budget at once,
	// checked as a new order is; its On is ignored. It is the same kind of
	// change as the fields above, spelled as a whole new order.
	Edit *WorkstreamOrderNew `json:"edit,omitempty"`
}

// Edits says the patch changes the order's words or schedule.
func (p WorkstreamOrderPatch) Edits() bool {
	return p.Edit != nil || p.Title != nil || p.Does != nil || p.When != nil || p.Zone != nil || p.BudgetPerRunUSD != nil
}

// EditsWords says the patch changes what the order says (its title or brief).
func (p WorkstreamOrderPatch) EditsWords() bool {
	return p.Edit != nil || p.Title != nil || p.Does != nil
}

// fields is p with its Edit spelled as the edit fields: a whole edit sets
// the title, brief, zone and budget, and its schedule when it names one.
func (p WorkstreamOrderPatch) fields() WorkstreamOrderPatch {
	if p.Edit == nil {
		return p
	}
	e := *p.Edit
	p.Edit = nil
	p.Title, p.Does, p.Zone, p.BudgetPerRunUSD = &e.Title, &e.Does, &e.Zone, &e.BudgetPerRunUSD
	if e.When != "" {
		p.When = &e.When
	}
	if p.WordsBy == "" {
		p.WordsBy = e.WordsBy
	}
	return p
}

// Edited is o with p's words and schedule, checked as a new order is. Its
// next run is the new schedule's next after now while it is on, so a moved
// schedule never runs a slot late. wordsBy, when the words change, is who
// wrote them (WordsAuthor). NEW WORDS EARN NOTHING: when the brief changes,
// an order that had earned or been given trust asks first again.
func (o WorkstreamOrder) Edited(p WorkstreamOrderPatch, wordsBy string, now time.Time) (WorkstreamOrder, error) {
	p = p.fields()
	in := WorkstreamOrderNew{Title: o.Title, When: "every " + o.Every, Zone: o.Zone, Does: o.Does, BudgetPerRunUSD: o.BudgetPerRunUSD, Trigger: o.Trigger}
	if o.Trigger != nil {
		in.When = ""
	}
	if p.Title != nil {
		in.Title = *p.Title
	}
	if p.Does != nil {
		in.Does = *p.Does
		if p.Title == nil && strings.TrimSpace(o.Title) == orderTitleOf(o.Does) {
			in.Title = "" // a title taken from the brief follows it
		}
	}
	if p.When != nil {
		in.When, in.Trigger = *p.When, nil // a schedule replaces a trigger
	}
	if p.Zone != nil {
		in.Zone = *p.Zone
	}
	if p.BudgetPerRunUSD != nil {
		in.BudgetPerRunUSD = *p.BudgetPerRunUSD
	}
	if t := strings.TrimSpace(in.Title); utf8.RuneCountInString(t) > workstreamOrderTitleMost {
		return WorkstreamOrder{}, taskInvalidf("an automation's title is at most %d characters", workstreamOrderTitleMost)
	}
	off := false
	made, err := NewWorkstreamOrder(o.WS, o.ID, WorkstreamOrderNew{Title: in.Title, When: in.When, Zone: in.Zone, Does: in.Does, On: &off, BudgetPerRunUSD: in.BudgetPerRunUSD, Trigger: in.Trigger}, o.CreatedBy, now)
	if err != nil {
		return WorkstreamOrder{}, err
	}
	out := o
	out.Title, out.Does, out.Every, out.Zone, out.BudgetPerRunUSD, out.Trigger = made.Title, made.Does, made.Every, made.Zone, made.BudgetPerRunUSD, made.Trigger
	if p.EditsWords() && (made.Title != o.Title || made.Does != o.Does) {
		out.WordsBy = wordsBy
	}
	if made.Does != o.Does && (o.TrustOverride == OrderTrustEarning || o.TrustOverride == OrderTrustTrusted) {
		out.TrustOverride = OrderTrustAsksFirst
	}
	out.Next = ""
	if out.On && out.Trigger == nil {
		out.Next = stampOrZero(out.NextAfter(now))
	}
	out.Rev, out.UpdatedAt = o.Rev+1, now.UTC().Format(time.RFC3339Nano)
	return out, nil
}

// RanOnCI counts one run of o for the failing commit sha. ok is false when
// o already ran for it (or a newer seen commit), or is off.
func (o WorkstreamOrder) RanOnCI(sha string, now time.Time) (WorkstreamOrder, bool) {
	if !o.On || o.Trigger == nil || o.Trigger.Kind != OrderTriggerCIFailed || sha == "" || o.CISeenSHA == sha {
		return o, false
	}
	o.CISeenSHA = sha
	return o.RanNow(now), true
}

// NewWorkstreamOrder checks in and makes the order it describes, switched on
// unless it says otherwise.
func NewWorkstreamOrder(ws, id string, in WorkstreamOrderNew, by PersonRef, now time.Time) (WorkstreamOrder, error) {
	does := strings.TrimSpace(in.Does)
	switch {
	case does == "":
		return WorkstreamOrder{}, TaskInvalid("an automation needs something to do")
	case utf8.RuneCountInString(does) > workstreamOrderDoesMost:
		return WorkstreamOrder{}, taskInvalidf("what an automation does is at most %d characters", workstreamOrderDoesMost)
	case in.BudgetPerRunUSD < 0:
		return WorkstreamOrder{}, TaskInvalid("a budget per run is above zero")
	}
	zone := strings.TrimSpace(in.Zone)
	if zone == "" {
		zone = "UTC"
	}
	var every string
	var trigger *OrderTrigger
	if in.Trigger != nil {
		if strings.TrimSpace(in.When) != "" {
			return WorkstreamOrder{}, TaskInvalid("an order runs on a schedule or a trigger, not both")
		}
		t, err := in.Trigger.Check(in.BudgetPerRunUSD)
		if err != nil {
			return WorkstreamOrder{}, err
		}
		trigger = &t
	} else {
		var ok bool
		every, ok = strings.CutPrefix(strings.TrimSpace(in.When), "every ")
		every = strings.TrimSpace(every)
		if !ok || every == "" {
			return WorkstreamOrder{}, TaskInvalid(`an automation repeats: its when is "every …"`)
		}
		s := automation.Schedule{Every: every, Zone: zone}
		if err := s.Validate(); err != nil {
			return WorkstreamOrder{}, TaskInvalid(err.Error())
		}
	}
	title := strings.TrimSpace(in.Title)
	if title == "" {
		title = orderTitleOf(does)
	}
	stamp := now.UTC().Format(time.RFC3339Nano)
	o := WorkstreamOrder{ID: id, WS: ws, Title: title, Does: does, Every: every, Zone: zone, On: in.On == nil || *in.On,
		BudgetPerRunUSD: in.BudgetPerRunUSD, CreatedBy: by, CreatedAt: stamp, UpdatedAt: stamp, Rev: 1, Trigger: trigger}
	if o.On && trigger == nil {
		o.Next = stampOrZero(o.NextAfter(now))
	}
	return o, nil
}

// Switch turns o on or off. On, its next run is the schedule's next after
// now, so a run missed while it was off is not run late.
func (o WorkstreamOrder) Switch(on bool, now time.Time) WorkstreamOrder {
	o.On, o.Next = on, ""
	if on && o.Trigger == nil {
		o.Next = stampOrZero(o.NextAfter(now))
	}
	o.Rev, o.UpdatedAt = o.Rev+1, now.UTC().Format(time.RFC3339Nano)
	return o
}

// WithTrust changes the approval policy without moving the next scheduled run.
func (o WorkstreamOrder) WithTrust(trust WorkstreamOrderTrust, now time.Time) WorkstreamOrder {
	o.TrustOverride = trust
	o.Rev, o.UpdatedAt = o.Rev+1, stampOrZero(now)
	return o
}

// RanNow counts one run of o a person asked for, leaving its schedule where
// it was.
func (o WorkstreamOrder) RanNow(now time.Time) WorkstreamOrder {
	o.Runs++
	o.Rev, o.UpdatedAt = o.Rev+1, now.UTC().Format(time.RFC3339Nano)
	return o
}

// Took counts one run of o that came due, and moves it on to its next slot
// after now. HOWEVER MANY SLOTS WERE MISSED, ONE RUN IS MADE: a server back
// after a weekend makes the weekly report once, not twice.
func (o WorkstreamOrder) Took(now time.Time) WorkstreamOrder {
	o.Runs++
	o.Next = stampOrZero(o.NextAfter(now))
	o.Rev, o.UpdatedAt = o.Rev+1, now.UTC().Format(time.RFC3339Nano)
	return o
}

func stampOrZero(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.UTC().Format(time.RFC3339Nano)
}

// orderTitleOf is the title an order made without one takes: the brief's
// first line, cut at a word.
func orderTitleOf(does string) string {
	line, _, _ := strings.Cut(strings.TrimSpace(does), "\n")
	line = strings.TrimRight(strings.TrimSpace(line), ".")
	if r := []rune(line); len(r) > workstreamOrderTitleMost {
		cut := string(r[:workstreamOrderTitleMost])
		if at := strings.LastIndex(cut, " "); at > workstreamOrderTitleMost/2 {
			cut = cut[:at]
		}
		line = cut + "…"
	}
	return line
}
