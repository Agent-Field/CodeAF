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
