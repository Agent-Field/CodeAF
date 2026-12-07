package api

import "github.com/Agent-Field/codeaf/internal/factory"

// ── AN ORGANIZATION WORKSTREAM'S STANDING ORDERS ON THE WIRE ───────────────
//
//	GET    /v1/workstreams/{id}/orders                       -> WorkstreamOrders
//	POST   /v1/workstreams/{id}/orders                       WorkstreamOrderNew -> WorkstreamOrder (201)
//	PATCH  /v1/workstreams/{id}/orders/{oid}  If-Match: rev  WorkstreamOrderPatch -> WorkstreamOrder, 412 stale
//	DELETE /v1/workstreams/{id}/orders/{oid}                 -> 204
//	GET    /v1/workstreams/{id}/orders/{oid}/events          -> WorkstreamOrderEvents
//
// Reading needs view on the workstream; every write is the person who looks
// after it. Making one, or switching one on, is refused (409) on a server that
// cannot run Afi, and the list's runs is false there. Every change publishes
// workstream.changed with part "orders"; a run publishes "tasks" too.

// PartOrders is the part a standing order's change names.
const PartOrders = "orders"

// The order's own shapes.
type (
	WorkstreamOrderNew   = factory.WorkstreamOrderNew
	WorkstreamOrderPatch = factory.WorkstreamOrderPatch
)

// WorkstreamOrder is one order with its schedule in words ("every Monday at
// 09:00").
type WorkstreamOrder struct {
	factory.WorkstreamOrder
	When  string                       `json:"when"`
	Trust factory.WorkstreamOrderTrust `json:"trust"`
}

// WorkstreamOrders is a workstream's orders, oldest first, and whether this
// server runs them.
type WorkstreamOrders struct {
	TrustOverrides bool `json:"trust_overrides,omitempty"`
	Runs           bool `json:"runs"`
	// CITriggers says this server can run an order when a linked
	// repository's default-branch CI fails (trigger kind "ci_failed").
	CITriggers bool              `json:"ci_triggers,omitempty"`
	Orders     []WorkstreamOrder `json:"orders"`
}

// WorkstreamOrderEvents contains the order's recorded trust changes.
type WorkstreamOrderEvents struct {
	Events []factory.WorkstreamOrderTrustEvent `json:"events"`
}

// WorkstreamOrderRun is POST /v1/workstreams/{id}/orders/{oid}/run: the order
// after the run was counted, and the task the run made.
type WorkstreamOrderRun struct {
	Order WorkstreamOrder `json:"order"`
	Task  string          `json:"task"`
}

// TeamOrderRun is one run of a standing order kept in a project the team
// owns or is shared on: the order, the run's number and the one task it made.
type TeamOrderRun struct {
	WS         string `json:"ws"`
	WSName     string `json:"ws_name"`
	OrderID    string `json:"order_id"`
	OrderTitle string `json:"order_title"`
	Run        int64  `json:"run"`
	Task       string `json:"task"`
	Title      string `json:"title"`
	State      string `json:"state"`
	CreatedAt  string `json:"created_at"`
	DoneAt     string `json:"done_at,omitempty"`
}

// TeamOrderRuns is GET /v1/teams/{id}/order-runs: the team's standing
// orders the caller may see, oldest first per project, and their newest runs.
type TeamOrderRuns struct {
	Team   string            `json:"team"`
	Orders []WorkstreamOrder `json:"orders"`
	Runs   []TeamOrderRun    `json:"runs"`
}

// TeamStatusSend is POST /v1/workstreams/{id}/tasks/{tid}/send_to_team: the
// reviewed draft of a standing order's done run, as the person approved it.
type TeamStatusSend struct {
	Text string `json:"text"`
}

// TeamStatusSent says which members of the owning team the draft reached as
// an Inbox item (a direct message that mentions them) and which already had
// it from an earlier send of the same run.
type TeamStatusSent struct {
	Team        string   `json:"team"`
	SentTo      []string `json:"sent_to"`
	AlreadySent []string `json:"already_sent"`
}

// ── WHAT AN ORGANIZATION'S REMINDER OR WATCH SAID (hello org_order_reminders) ──
//
//	GET  /v1/orders/said                                   -> OrdersSaid
//	POST /v1/workstreams/{id}/orders/{oid}/said/dismiss    OrderSaidDismiss -> OrderSaidLine
//
// A reminder's or a watch's line is said TO the person who made it, never as
// a task: it waits in their Inbox (Needs you) and Afi's Today until they
// dismiss it. The list is the caller's own lines, in the workstreams they
// still see, newest first.

// OrderSaidLine is one order's newest line not yet dismissed.
type OrderSaidLine struct {
	WS     string `json:"ws"`
	WSName string `json:"ws_name"`
	Order  string `json:"order"`
	Title  string `json:"title"`
	Kind   string `json:"kind" enum:"reminder,watch"`
	// Condition is a watch's sentence.
	Condition string `json:"condition,omitempty"`
	factory.OrderSaid
}

// OrdersSaid is the caller's lines.
type OrdersSaid struct {
	Lines []OrderSaidLine `json:"lines"`
}

// OrderSaidDismiss dismisses an order's lines up to and including Run.
type OrderSaidDismiss struct {
	Run int64 `json:"run"`
}
