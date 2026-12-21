package factory

import (
	"encoding/json"
	"slices"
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

// ServerOrderPrefix prefixes the id of a standing order the server runs; an
// order a person's desk runs has an id of the desk's own.
const ServerOrderPrefix = "or_"

// ServerOrderTask is whether t is a run of a standing order the server runs,
// whose "Run … now?" Ask (OrderAskPrefix) only the server raises and whose
// answer the server acts on. A run of an order a person's desk runs is asked
// by that desk.
func ServerOrderTask(t WorkstreamTask) bool {
	return t.CameFrom.Kind == TaskByOrder && strings.HasPrefix(t.CameFrom.OrderID, ServerOrderPrefix)
}

// ClientCameFrom refuses where a client says a task it makes came from: never
// a run of an order the server runs (review round 4 of PR 3170). Such a run
// is the server's own, and is not reviewed (ReviewsAgentWork), so anyone who
// edits could say Afi's work on a task they made for someone else came from
// one, and it was never reviewed.
func ClientCameFrom(c *TaskCameFrom) error {
	if c != nil && c.Kind == TaskByOrder && strings.HasPrefix(c.OrderID, ServerOrderPrefix) {
		return TaskInvalid("a run of one of this project's automations is made by the automation; send the task without it")
	}
	return nil
}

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

	// Kind is "reminder" or "watch", and empty for work (hello
	// "org_order_reminders"). A REMINDER OR A WATCH IS NEVER WORK AND ITS
	// RUN IS NEVER A TASK: what it says is kept as LastSaid, for the person
	// who made it, in their Inbox (Needs you) and Afi's Today.
	Kind string `json:"kind,omitempty" enum:"reminder,watch"`
	// Says is the line a reminder or a watch says; Does is then empty.
	Says string `json:"says,omitempty"`
	// Condition is a watch's sentence, Look how it looks, and Once ends it
	// after it first speaks.
	Condition string     `json:"condition,omitempty"`
	Look      *OrderLook `json:"look,omitempty"`
	Once      bool       `json:"once,omitempty"`
	// At is a reminder's one moment (RFC 3339) in place of Every.
	At string `json:"at,omitempty"`
	// Seen is a watch's last decided judgment: "yes", "no", or empty before
	// its first. It speaks on the change to "yes".
	Seen string `json:"seen,omitempty"`
	// LastSaid is the newest line it said; SaidDismissed the newest run whose
	// line its maker dismissed. A line waits while LastSaid.Run is newer.
	LastSaid      *OrderSaid `json:"last_said,omitempty"`
	SaidDismissed int64      `json:"said_dismissed,omitempty"`
}

// SaidOpen is o's line still waiting for its maker, if any.
func (o WorkstreamOrder) SaidOpen() (OrderSaid, bool) {
	if o.LastSaid == nil || o.LastSaid.Run <= o.SaidDismissed {
		return OrderSaid{}, false
	}
	return *o.LastSaid, true
}

// The kinds of an order that are not work.
const (
	OrderKindReminder = "reminder"
	OrderKindWatch    = "watch"
)

// OrderLook is how an organization's watch looks. THE SERVER RUNS ONLY WHAT
// ITS AGENT CAN: exactly one of Tool (one of [OrderLookTools], with Args) or
// Afi alone (a plain-words watch: Afi decides how to look). Command and Files
// are read only so they are refused in plain words: there is no computer of
// the person's on the server.
type OrderLook struct {
	Tool    string          `json:"tool,omitempty"`
	Args    json.RawMessage `json:"args,omitempty"`
	Afi     bool            `json:"afi,omitempty"`
	Command string          `json:"command,omitempty"`
	Files   string          `json:"files,omitempty"`
}

// OrderLookTools are the tools an organization's watch may look with: the
// workstream's reading tools and the web. Nothing a look calls changes
// anything.
var OrderLookTools = []string{"ws_tasks", "ws_files", "ws_file_read", "ws_decisions", "web_search", "web_fetch"}

// OrderLookRefusal is what a watch that looks with a command or files is
// refused with.
const OrderLookRefusal = "this workstream's automations run on the organization's server, which has no shell and none of your files: a watch here looks with the workstream's tools (tasks, files, decisions), the web, or lets Afi look"

// OrderSaid is one line an order said.
type OrderSaid struct {
	// Run is the run that said it, Text the line, and Detail a watch's
	// account of what it saw.
	Run    int64  `json:"run"`
	Text   string `json:"text"`
	Detail string `json:"detail,omitempty"`
	At     string `json:"at"`
}

// Speaks says o is a reminder or a watch: it says a line, never works.
func (o WorkstreamOrder) Speaks() bool {
	return o.Kind == OrderKindReminder || o.Kind == OrderKindWatch
}

// Said is o having said line (its own Says when empty) at now: a moment
// fires once and is then off; a rhythm moves on to its next slot.
func (o WorkstreamOrder) Said(now time.Time, line, detail string) WorkstreamOrder {
	o.Runs++
	o.LastSaid = &OrderSaid{Run: o.Runs, Text: firstNonBlank(line, o.Says), Detail: strings.TrimSpace(detail), At: now.UTC().Format(time.RFC3339Nano)}
	o.moveOn(now)
	return o
}

// Looked is one decided look of watch o at now: met or not, and what it saw.
// It speaks on the change to yes; a once-watch is off once it spoke.
func (o WorkstreamOrder) Looked(met bool, detail string, now time.Time) (WorkstreamOrder, bool) {
	spoke := met && o.Seen != "yes"
	o.Seen = "no"
	if met {
		o.Seen = "yes"
	}
	if spoke {
		o = o.Said(now, "", detail)
		if o.Once {
			o.On, o.Next = false, ""
		}
		return o, true
	}
	o.Runs++
	o.moveOn(now)
	return o, false
}

// moveOn sets o's next slot after now; a moment that fired is off.
func (o *WorkstreamOrder) moveOn(now time.Time) {
	if o.At != "" {
		o.On, o.Next = false, ""
	} else {
		o.Next = stampOrZero(o.NextAfter(now))
	}
	o.Rev, o.UpdatedAt = o.Rev+1, now.UTC().Format(time.RFC3339Nano)
}

func firstNonBlank(a, b string) string {
	if a = strings.TrimSpace(a); a != "" {
		return a
	}
	return strings.TrimSpace(b)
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
	s := automation.Schedule{Every: o.Every, Zone: o.Zone}
	if at, err := time.Parse(time.RFC3339Nano, o.At); err == nil && o.At != "" {
		s.At = at
	}
	return s
}

// NextAfter is when o next runs after now, or zero when it never will.
func (o WorkstreamOrder) NextAfter(now time.Time) time.Time {
	if o.At != "" {
		if at := o.Schedule().At; at.After(now) {
			return at
		}
		return time.Time{}
	}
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
	// AfiTurnRef is the desk's Afi turn that made it, beside WordsBy "afi";
	// a new order alone reads it, never an Edit.
	AfiTurnRef
	// Trigger runs it on an event in place of When, which is then empty.
	Trigger *OrderTrigger `json:"trigger,omitempty"`
	// Kind, Says, Condition, Look and Once make a reminder or a watch
	// ([WorkstreamOrder.Kind]). A reminder's When may also be one moment:
	// "at <RFC 3339>" or "in 2h".
	Kind      string     `json:"kind,omitempty" enum:"reminder,watch"`
	Says      string     `json:"says,omitempty"`
	Condition string     `json:"condition,omitempty"`
	Look      *OrderLook `json:"look,omitempty"`
	Once      bool       `json:"once,omitempty"`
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
	in := WorkstreamOrderNew{Title: o.Title, When: "every " + o.Every, Zone: o.Zone, Does: o.Does, BudgetPerRunUSD: o.BudgetPerRunUSD, Trigger: o.Trigger,
		Kind: o.Kind, Says: o.Says, Condition: o.Condition, Look: o.Look, Once: o.Once}
	if o.Trigger != nil {
		in.When = ""
	}
	if o.At != "" {
		in.When = "at " + o.Schedule().At.Format(time.RFC3339)
	}
	if p.Title != nil {
		in.Title = *p.Title
	}
	if p.Does != nil && o.Speaks() {
		// A reminder's or a watch's words are the line it says.
		in.Says = *p.Does
		if p.Title == nil && strings.TrimSpace(o.Title) == orderTitleOf(o.Says) {
			in.Title = ""
		}
	} else if p.Does != nil {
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
	in.On = &off
	made, err := NewWorkstreamOrder(o.WS, o.ID, in, o.CreatedBy, now)
	if err != nil {
		return WorkstreamOrder{}, err
	}
	out := o
	out.Title, out.Does, out.Every, out.Zone, out.BudgetPerRunUSD, out.Trigger = made.Title, made.Does, made.Every, made.Zone, made.BudgetPerRunUSD, made.Trigger
	out.Says, out.At = made.Says, made.At
	if p.EditsWords() && (made.Title != o.Title || made.Does != o.Does || made.Says != o.Says) {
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
	does, says := strings.TrimSpace(in.Does), strings.TrimSpace(in.Says)
	kind := strings.TrimSpace(in.Kind)
	if err := checkOrderKind(kind, does, says, in); err != nil {
		return WorkstreamOrder{}, err
	}
	switch {
	case in.BudgetPerRunUSD < 0:
		return WorkstreamOrder{}, TaskInvalid("a budget per run is above zero")
	}
	zone := strings.TrimSpace(in.Zone)
	if zone == "" {
		zone = "UTC"
	}
	var every, at string
	var trigger *OrderTrigger
	when := strings.TrimSpace(in.When)
	if in.Trigger != nil {
		if when != "" {
			return WorkstreamOrder{}, TaskInvalid("an order runs on a schedule or a trigger, not both")
		}
		if kind != "" {
			return WorkstreamOrder{}, TaskInvalid("only work runs on a trigger")
		}
		t, err := in.Trigger.Check(in.BudgetPerRunUSD)
		if err != nil {
			return WorkstreamOrder{}, err
		}
		trigger = &t
	} else if moment, ok, err := orderMoment(when, now); ok {
		if err != nil {
			return WorkstreamOrder{}, err
		}
		if kind != OrderKindReminder {
			return WorkstreamOrder{}, TaskInvalid(`an automation repeats: its when is "every …"; only a reminder is for one moment`)
		}
		at = moment.UTC().Format(time.RFC3339Nano)
	} else {
		var ok bool
		every, ok = strings.CutPrefix(when, "every ")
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
		title = orderTitleOf(firstNonBlank(does, says))
	}
	stamp := now.UTC().Format(time.RFC3339Nano)
	o := WorkstreamOrder{ID: id, WS: ws, Title: title, Does: does, Every: every, Zone: zone, On: in.On == nil || *in.On,
		BudgetPerRunUSD: in.BudgetPerRunUSD, CreatedBy: by, CreatedAt: stamp, UpdatedAt: stamp, Rev: 1, Trigger: trigger,
		Kind: kind, Says: says, At: at}
	if kind == OrderKindWatch {
		look := *in.Look
		look.Tool, look.Command, look.Files = strings.TrimSpace(look.Tool), "", ""
		if len(look.Args) == 0 || string(look.Args) == "null" {
			look.Args = nil
		}
		o.Condition, o.Look, o.Once = strings.TrimSpace(in.Condition), &look, in.Once
	}
	if o.On && trigger == nil {
		o.Next = stampOrZero(o.NextAfter(now))
	}
	return o, nil
}

// orderMoment reads a reminder's one moment: "at <RFC 3339>" or "in 2h". ok
// is false for any other when.
func orderMoment(when string, now time.Time) (time.Time, bool, error) {
	if rest, ok := strings.CutPrefix(when, "at "); ok {
		at, err := time.Parse(time.RFC3339, strings.TrimSpace(rest))
		if err != nil {
			return time.Time{}, true, TaskInvalid("a reminder's moment is RFC 3339 with its offset")
		}
		if !at.After(now) {
			return time.Time{}, true, TaskInvalid("that moment has already passed")
		}
		return at, true, nil
	}
	if rest, ok := strings.CutPrefix(when, "in "); ok {
		d, err := automation.ParseInterval(strings.TrimSpace(rest))
		if err != nil {
			return time.Time{}, true, TaskInvalid(err.Error())
		}
		return now.Add(d), true, nil
	}
	return time.Time{}, false, nil
}

// checkOrderKind is the admission law of an order's kind: work does, a
// reminder or a watch says; only a watch looks, and it looks only with what
// the server runs, naming what one check may spend.
func checkOrderKind(kind, does, says string, in WorkstreamOrderNew) error {
	text := does
	switch kind {
	case "":
		if says != "" || in.Look != nil || strings.TrimSpace(in.Condition) != "" || in.Once {
			return TaskInvalid("only a reminder or a watch says a line; only a watch looks")
		}
		if does == "" {
			return TaskInvalid("an automation needs something to do")
		}
	case OrderKindReminder, OrderKindWatch:
		if does != "" {
			return TaskInvalid("a reminder or a watch says a line and does no work")
		}
		if says == "" {
			return TaskInvalid("a reminder or a watch needs the line it says")
		}
		text = says
	default:
		return TaskInvalid("kind is reminder, watch, or empty for work")
	}
	if utf8.RuneCountInString(text) > workstreamOrderDoesMost {
		return taskInvalidf("what an automation does or says is at most %d characters", workstreamOrderDoesMost)
	}
	if kind != OrderKindWatch {
		if kind == OrderKindReminder && (in.Look != nil || strings.TrimSpace(in.Condition) != "" || in.Once) {
			return TaskInvalid("only a watch takes a condition, a look or once")
		}
		return nil
	}
	condition := strings.TrimSpace(in.Condition)
	switch {
	case condition == "":
		return TaskInvalid("a watch needs the condition it is looking for")
	case utf8.RuneCountInString(condition) > workstreamOrderDoesMost:
		return taskInvalidf("a watch's condition is at most %d characters", workstreamOrderDoesMost)
	case in.Look == nil:
		return TaskInvalid("a watch needs a look: one of the workstream's tools, the web, or Afi's own look (afi)")
	case strings.TrimSpace(in.Look.Command) != "" || strings.TrimSpace(in.Look.Files) != "":
		return TaskInvalid(OrderLookRefusal)
	}
	tool := strings.TrimSpace(in.Look.Tool)
	if (tool != "") == in.Look.Afi {
		return TaskInvalid("a watch looks with exactly one of a tool or Afi's own look (afi)")
	}
	if tool != "" && !slices.Contains(OrderLookTools, tool) {
		return TaskInvalid("a watch here looks only with the workstream's tools (" + strings.Join(OrderLookTools, ", ") + ") or lets Afi look")
	}
	if len(in.Look.Args) > 0 && !json.Valid(in.Look.Args) {
		return TaskInvalid("a watch's tool arguments are not valid JSON")
	}
	if !strings.HasPrefix(strings.TrimSpace(in.When), "every ") {
		return TaskInvalid(`a watch needs a rhythm to look on: "every …"`)
	}
	// EVERY CHECK IS AN AGENT TURN ON THE SERVER, so it is work: it names
	// what one check may spend before it can be switched on.
	if in.BudgetPerRunUSD <= 0 {
		return TaskInvalid("a watch names what one check may spend (budget_per_run_usd): each check is a turn of the workstream's agent")
	}
	return nil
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
