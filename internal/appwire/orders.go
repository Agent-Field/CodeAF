package appwire

import (
	"strings"
	"time"

	"github.com/Agent-Field/codeaf/internal/afiresult"
	"github.com/Agent-Field/codeaf/internal/factory"
)

// Wave 6: standing orders and reminders (PROTOCOL.md). An order IS an
// automation (internal/automation): one store, one clock, the same rows the
// terminal's /automations list reads. The methods below are the app's words
// for what that store already does, plus the standing-order half the store
// keeps beside it: the ratify step, the trust ladder and where results are
// said.

// FeatureOrderRunFeedback announces the optional run on a trust edit.
const FeatureOrderRunFeedback = "order_run_feedback"

// FeatureOrderRunElapsed announces recorded elapsed time on finished runs.
const FeatureOrderRunElapsed = "order_run_elapsed"

// FeatureOrderCreator announces recorded creator attribution on local orders.
const FeatureOrderCreator = "order_creator"

// FeatureOrderRunReferences announces references on a Morning brief run: the
// Personal project's tasks its text names.
const FeatureOrderRunReferences = "order_run_references"

func withOrderFeatures(hello Hello, e Engine) Hello {
	if _, ok := e.(Orderer); !ok {
		return hello
	}
	hello = withFeature(withFeature(hello, FeatureOrderRunFeedback), FeatureOrderCreator)
	hello = withFeature(hello, FeatureOrderRunReferences)
	return withFeature(hello, FeatureOrderRunElapsed)
}

// The events of wave 6.
const (
	EventOrderChanged = "order.changed"
	EventOrderRemoved = "order.removed"
	EventOrderFired   = "order.fired"
	EventOrderMissed  = "order.missed"
	EventOrderAsking  = "order.asking"
)

// The kinds of an order: a fixed line is a reminder, a brief is an order, and
// a look with a condition is a watch.
const (
	OrderKindOrder    = "order"
	OrderKindReminder = "reminder"
	OrderKindWatch    = "watch"
)

// The states of an order.
const (
	OrderProposed = "proposed"
	OrderActive   = "active"
	OrderPaused   = "paused"
	OrderStopped  = "stopped"
	OrderDone     = "done"
)

// The rungs of the trust ladder.
const (
	TrustAsksFirst = "asks_first"
	TrustEarning   = "earning"
	TrustTrusted   = "trusted"
)

// Where an order's results are said.
const (
	AnswersChat       = "chat"
	AnswersCrew       = "crew"
	AnswersEverywhere = "everywhere"
	AnswersNotHere    = "not_here"
)

// The results a run comes to, as an order's row says them.
const (
	ResultOK         = "ok"
	ResultQuiet      = "quiet"
	ResultIncomplete = "incomplete"
	ResultSkipped    = "skipped"
	ResultNotRight   = "not_right"
)

// The answers to a run that asks first; not right is [VerdictNotRight], the
// same word a task's verdict uses. VerdictAlways is "Go, and stop asking": the
// run goes and the order is trusted from then on. An engine that takes it
// says so in hello as [FeatureOrdersAlways].
const (
	VerdictGo     = "go"
	VerdictAlways = "always"
	VerdictSkip   = "skip"
)

// FeatureOrdersAlways is the hello feature of an engine whose orders.run and
// whose ask "order:<run>" take the verdict always. A surface draws "Go, and
// stop asking" only against an engine that names it: an older engine would
// refuse the word.
const FeatureOrdersAlways = "orders.always"

// OrderAskPrefix starts the id of a run's ask, "order:<run>", which asks.answer
// also takes with the option go, always, skip or not_right.
const OrderAskPrefix = "order:"

// Order is one standing order or reminder.
type Order struct {
	ID        string `json:"id"`
	Agent     string `json:"agent,omitempty"`
	Crew      string `json:"crew,omitempty"`
	Kind      string `json:"kind" enum:"order,reminder,watch"`
	Title     string `json:"title"`
	Workspace string `json:"workspace,omitempty"`
	// When is the schedule as a person says it, WhenExact the same exactly.
	When      string `json:"when"`
	WhenExact string `json:"when_exact,omitempty"`
	// Does is the brief, or the reminder's line; Wont what it must never do.
	Does string `json:"does"`
	// Condition is a watch's sentence, checked against every look; absent on
	// every other kind.
	Condition string `json:"condition,omitempty"`
	// LookAfi says a watch is a plain-words watch: Afi decides how to look,
	// and each look is work that asks first until trusted.
	LookAfi   bool   `json:"look_afi,omitempty"`
	Wont      string `json:"wont,omitempty"`
	AnswersIn string `json:"answers_in" enum:"chat,crew,everywhere,not_here"`
	// Workstream is the workstream it keeps running for, absent for one that
	// belongs to none: its results land there as a group named after it.
	Workstream string `json:"workstream,omitempty"`
	// Trust is the ladder's rung, ApprovedRuns how many go's it has had, and
	// TrustAfter how many make it trusted.
	Trust           string     `json:"trust" enum:"asks_first,earning,trusted"`
	ApprovedRuns    int        `json:"approved_runs"`
	TrustAfter      int        `json:"trust_after"`
	BudgetPerRunUSD float64    `json:"budget_per_run_usd"`
	TimePerRunS     int        `json:"time_per_run_s"`
	State           string     `json:"state" enum:"proposed,active,paused,stopped,done"`
	FiresAt         *time.Time `json:"fires_at,omitempty"`
	// NextRuns is when a repeating order would run next, up to
	// [OrderNextRunsMost], whether or not it is switched on: the preview a
	// workstream's People and rules sheet shows before the switch.
	NextRuns []time.Time `json:"next_runs,omitempty"`
	LastRun  *OrderRun   `json:"last_run,omitempty"`
	// Asking is the run waiting for the person's go, when one is.
	Asking     *OrderRun  `json:"asking,omitempty"`
	CreatedAt  time.Time  `json:"created_at"`
	ArchivedAt *time.Time `json:"archived_at,omitempty"`
	// CreatedBy is absent when the creator was never recorded.
	CreatedBy *factory.PersonRef `json:"created_by,omitempty"`
}

// OrderRun is one run of an order.
type OrderRun struct {
	ID int64 `json:"id"`
	// AskID is set on a run waiting for the person: the id asks.answer takes.
	AskID string    `json:"ask_id,omitempty"`
	DueAt time.Time `json:"due_at"`
	// At is when it started, or ended for a run that never started.
	At *time.Time `json:"at,omitempty"`
	// Result is set once it is over; Late says it started late, after a slot
	// missed while the Mac was asleep or codeaf was closed.
	Result string `json:"result,omitempty" enum:"ok,quiet,incomplete,skipped,not_right"`
	Late   bool   `json:"late,omitempty"`
	Line   string `json:"line,omitempty"`
	// ElapsedMS is known only when the store recorded both start and finish.
	ElapsedMS *int64 `json:"elapsed_ms,omitempty"`
	// Outcome is the run's own word once it is over: done, your-call,
	// incomplete, stopped, skipped, quiet or unchecked. Result folds several of
	// them into incomplete; a workstream task needs to tell "your call" (it
	// needs its owner) and "stopped" apart from a run that did not finish.
	Outcome string  `json:"outcome,omitempty"`
	USD     float64 `json:"usd,omitempty"`
	// Transcript is the folder of the conversation a piece of work ran in.
	Transcript string `json:"transcript,omitempty"`
	// A Morning brief carries its complete answer and the saved conversation
	// that agents.open and agents.entries can read.
	Detail         string `json:"detail,omitempty"`
	ConversationID string `json:"conversation_id,omitempty"`
	// References are the tasks of a Morning brief's Personal project that
	// its Detail names by exact title or id, with the title and state the
	// project holds now. Absent on every other run, and on a brief that
	// names none.
	References []OrderRunReference `json:"references,omitempty"`
	// Anchors place what the run's sentences caused: Detail has the run's
	// cause markers removed and each anchor's At is the UTF-16 offset in
	// Detail where a caused sentence ends ([FeatureAfiResultAnchors]).
	Anchors []afiresult.Anchor `json:"anchors,omitempty"`
	// Results are the acting calls the run made, in order: each successful
	// call that changed something, with the source items it acted on. A call
	// that only read is not a result.
	Results []OrderRunResult `json:"results,omitempty"`
}

// OrderRunResult is one acting call an automation run made. Action is the
// tool's name; Causes is empty when the call names no source item.
type OrderRunResult struct {
	Call   string   `json:"call"`
	Action string   `json:"action"`
	Title  string   `json:"title,omitempty"`
	Causes []string `json:"causes"`
}

// OrderRunReference is one task a Morning brief run names. Kind is "task".
type OrderRunReference struct {
	Kind  string `json:"kind" enum:"task"`
	ID    string `json:"id"`
	Title string `json:"title"`
	State string `json:"state"`
}

// OrderEdits is what orders.change changes; an absent field stays as it was.
type OrderEdits struct {
	Title           *string  `json:"title,omitempty"`
	When            *string  `json:"when,omitempty"`
	Does            *string  `json:"does,omitempty"`
	Wont            *string  `json:"wont,omitempty"`
	AnswersIn       *string  `json:"answers_in,omitempty"`
	Crew            *string  `json:"crew,omitempty"`
	BudgetPerRunUSD *float64 `json:"budget_per_run_usd,omitempty"`
	TimePerRunS     *int     `json:"time_per_run_s,omitempty"`
	Trust           *string  `json:"trust,omitempty"`
	// Run scopes an asks_first trust reset to a finished run of this order.
	Run *int64 `json:"run,omitempty"`
	// Workstream scopes it to a workstream, or "" to none.
	Workstream *string `json:"workstream,omitempty"`
}

// OrderChanged is order.changed and order.missed.
type OrderChanged struct {
	Order Order `json:"order"`
}

// OrderRemoved is order.removed.
type OrderRemoved struct {
	ID string `json:"id"`
}

// OrderFired is order.fired and order.asking.
type OrderFired struct {
	Order Order    `json:"order"`
	Run   OrderRun `json:"run"`
}

// OrderAlwaysTaker is an engine whose [Orderer.OrderVerdict] takes
// [VerdictAlways]. It is asserted apart from [Orderer], so an engine that only
// keeps orders still serves them, and it is what hello's
// [FeatureOrdersAlways] says.
type OrderAlwaysTaker interface {
	TakesOrderAlways()
}

func withOrdersAlwaysFeature(hello Hello, e Engine) Hello {
	if _, ok := e.(OrderAlwaysTaker); ok {
		return withFeature(hello, FeatureOrdersAlways)
	}
	return hello
}

// Orderer is an engine that keeps standing orders. It is asserted, as Crewer
// is.
type Orderer interface {
	Orders(agent string) ([]Order, error)
	OrderRuns(id string, limit int) ([]OrderRun, error)
	RatifyOrder(id string, edits *OrderEdits) (Order, error)
	ChangeOrder(id string, edits OrderEdits) (Order, error)
	NotNowOrder(id string) error
	SetOrderState(id, state string) (Order, error)
	RunOrderNow(id string) (Order, error)
	OrderVerdict(id string, run int64, verdict string) (Order, error)
}

func init() {
	for name, m := range orderMethods {
		methods[name] = m
	}
}

// orderCall decodes a method's params into P and answers what call answers.
func orderCall[P, R any](name string, call func(Orderer, P) (*R, error)) method {
	return typed(func(e Engine, p P) (*R, error) {
		o, ok := e.(Orderer)
		if !ok {
			return nil, Errorf(CodeUnknownMethod, "this engine does not serve %s", name)
		}
		return call(o, p)
	})
}

type orderAt struct {
	ID    string      `json:"id"`
	Edits *OrderEdits `json:"edits,omitempty"`
}

// OrderResult is the answer of a method that answers one order.
type OrderResult struct {
	Order Order `json:"order"`
}

func orderResult(o Order, err error) (*OrderResult, error) {
	if err != nil {
		return nil, err
	}
	return &OrderResult{o}, nil
}

// stateCall is pause, resume and stop, which differ only in the state asked for.
func stateCall(name, state string) method {
	return orderCall(name, func(o Orderer, p orderAt) (*OrderResult, error) {
		if err := needID(name, p.ID); err != nil {
			return nil, err
		}
		return orderResult(o.SetOrderState(p.ID, state))
	})
}

var orderMethods = map[string]method{
	"orders.list": orderCall("orders.list", func(o Orderer, p struct {
		Agent string `json:"agent"`
	}) (*OrdersResult, error) {
		orders, err := o.Orders(strings.TrimSpace(p.Agent))
		if err != nil {
			return nil, err
		}
		return &OrdersResult{nonNil(orders)}, nil
	}),
	"orders.runs": orderCall("orders.runs", func(o Orderer, p struct {
		ID    string `json:"id"`
		Limit int    `json:"limit"`
	}) (*RunsResult, error) {
		if err := needID("orders.runs", p.ID); err != nil {
			return nil, err
		}
		if p.Limit <= 0 || p.Limit > 100 {
			p.Limit = 20
		}
		runs, err := o.OrderRuns(p.ID, p.Limit)
		if err != nil {
			return nil, err
		}
		return &RunsResult{nonNil(runs)}, nil
	}),
	"orders.ratify": orderCall("orders.ratify", func(o Orderer, p orderAt) (*OrderResult, error) {
		if err := needID("orders.ratify", p.ID); err != nil {
			return nil, err
		}
		return orderResult(o.RatifyOrder(p.ID, p.Edits))
	}),
	"orders.change": orderCall("orders.change", func(o Orderer, p orderAt) (*OrderResult, error) {
		if err := needID("orders.change", p.ID); err != nil {
			return nil, err
		}
		if p.Edits == nil {
			return nil, Errorf(CodeBadParams, "orders.change needs edits")
		}
		return orderResult(o.ChangeOrder(p.ID, *p.Edits))
	}),
	"orders.not_now": orderCall("orders.not_now", func(o Orderer, p orderAt) (*Empty, error) {
		if err := needID("orders.not_now", p.ID); err != nil {
			return nil, err
		}
		return done(o.NotNowOrder(p.ID))
	}),
	"orders.pause":  stateCall("orders.pause", OrderPaused),
	"orders.resume": stateCall("orders.resume", OrderActive),
	"orders.stop":   stateCall("orders.stop", OrderStopped),
	"orders.run": orderCall("orders.run", func(o Orderer, p struct {
		ID      string `json:"id"`
		Run     int64  `json:"run"`
		Verdict string `json:"verdict"`
	}) (*OrderResult, error) {
		if err := needID("orders.run", p.ID); err != nil {
			return nil, err
		}
		switch p.Verdict {
		case "":
			return orderResult(o.RunOrderNow(p.ID))
		case VerdictGo, VerdictSkip, VerdictNotRight:
			return orderResult(o.OrderVerdict(p.ID, p.Run, p.Verdict))
		case VerdictAlways:
			if _, ok := o.(OrderAlwaysTaker); ok {
				return orderResult(o.OrderVerdict(p.ID, p.Run, p.Verdict))
			}
			return nil, Errorf(CodeBadParams, "verdict is go, skip or not_right")
		}
		if _, ok := o.(OrderAlwaysTaker); ok {
			return nil, Errorf(CodeBadParams, "verdict is go, always, skip or not_right")
		}
		return nil, Errorf(CodeBadParams, "verdict is go, skip or not_right")
	}),
}

// The answers of this file's methods.
type (
	OrdersResult struct {
		Orders []Order `json:"orders"`
	}
	RunsResult struct {
		Runs []OrderRun `json:"runs"`
	}
)
