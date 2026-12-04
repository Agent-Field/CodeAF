package appwire

import (
	"net/http"
	"strings"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
)

// ── AN ORGANIZATION'S REMINDERS AND WATCHES (hello "org_order_reminders") ──
//
//	factory.org_workstream_order_create  takes kind, says, condition, look, once
//	factory.org_orders_said              OrgConn               -> OrgOrdersSaid  GET  /v1/orders/said
//	factory.org_order_said_dismiss       OrgOrderSaidDismiss   -> OrgOrderSaidLine POST /v1/workstreams/{id}/orders/{oid}/said/dismiss
//
// An organization's reminder or watch is kept and fired by its server, and
// ITS RUN IS NEVER A TASK: its line is said to the person who made it. The
// desk lists the caller's waiting lines in the Inbox (Needs you) from
// factory.org_orders_said, re-read when the orders part changes. The engine
// puts each line in Afi's Today as one thread (internal/afibrain/orderline),
// so dismissed in either place it is gone from both: a thread the person
// dismissed in Today is dismissed on the server as this list is read, and
// factory.org_order_said_dismiss takes the line out of Today.

// FeatureOrgOrderReminders is the hello word for the methods above.
const FeatureOrgOrderReminders = "org_order_reminders"

// OrgOrderSaidLine is one waiting line: the workstream, the order and its
// title and kind, a watch's condition, and the line (run, text, detail, at).
type OrgOrderSaidLine = api.OrderSaidLine

// OrgOrdersSaid is the caller's waiting lines, newest first.
type OrgOrdersSaid = api.OrdersSaid

// OrgOrderSaidDismiss dismisses an order's lines up to and including Run.
type OrgOrderSaidDismiss struct {
	OrgConn
	WS  string `json:"ws"`
	ID  string `json:"id"`
	Run int64  `json:"run"`
}

// OrgOrderSaidProjector is an engine that keeps an organization's lines in
// Afi's Today. ProjectOrgOrdersSaid puts conn's waiting lines there and
// answers the orders whose line the person already dismissed in Today, by
// the run dismissed; CloseOrgOrderSaid takes an order's lines up to run out.
type OrgOrderSaidProjector interface {
	ProjectOrgOrdersSaid(conn string, lines []OrgOrderSaidLine) map[string]int64
	CloseOrgOrderSaid(conn, ws, order string, run int64)
}

func orgOrderSaidDismissRequest(ws, id string, run int64) (OrgRequest, error) {
	path, err := orgOrderPath(ws, id)
	if err != nil {
		return OrgRequest{}, err
	}
	if run < 1 {
		return OrgRequest{}, Errorf(CodeBadParams, "run must be a positive number")
	}
	return OrgRequest{Method: http.MethodPost, Path: path + "/said/dismiss", Body: api.OrderSaidDismiss{Run: run}}, nil
}

func init() {
	methods["factory.org_orders_said"] = typed(func(e Engine, p OrgConn) (*OrgOrdersSaid, error) {
		o, err := factoryOrgOf(e, "factory.org_orders_said")
		if err != nil {
			return nil, err
		}
		conn, err := p.id()
		if err != nil {
			return nil, err
		}
		ctx, cancel := factoryCall()
		defer cancel()
		var out OrgOrdersSaid
		if err := o.FactoryOrgCall(ctx, conn, OrgRequest{Method: http.MethodGet, Path: "/v1/orders/said"}, &out); err != nil {
			return nil, err
		}
		if out.Lines == nil {
			out.Lines = []OrgOrderSaidLine{}
		}
		projector, ok := e.(OrgOrderSaidProjector)
		if !ok {
			return &out, nil
		}
		dismissed := projector.ProjectOrgOrdersSaid(conn, out.Lines)
		kept := out.Lines[:0]
		for _, line := range out.Lines {
			run, gone := dismissed[line.Order]
			if !gone || run < line.Run {
				kept = append(kept, line)
				continue
			}
			// Dismissed in Today: dismissed on the server too. A refusal
			// leaves it to the next read; the line is still out of the Inbox.
			if req, err := orgOrderSaidDismissRequest(line.WS, line.Order, run); err == nil {
				var ignored OrgOrderSaidLine
				_ = o.FactoryOrgCall(ctx, conn, req, &ignored)
			}
		}
		out.Lines = kept
		return &out, nil
	})
	methods["factory.org_order_said_dismiss"] = typed(func(e Engine, p OrgOrderSaidDismiss) (*OrgOrderSaidLine, error) {
		o, err := factoryOrgOf(e, "factory.org_order_said_dismiss")
		if err != nil {
			return nil, err
		}
		conn, err := p.id()
		if err != nil {
			return nil, err
		}
		req, err := orgOrderSaidDismissRequest(p.WS, p.ID, p.Run)
		if err != nil {
			return nil, err
		}
		ctx, cancel := factoryCall()
		defer cancel()
		var out OrgOrderSaidLine
		if err := o.FactoryOrgCall(ctx, conn, req, &out); err != nil {
			return nil, err
		}
		if projector, ok := e.(OrgOrderSaidProjector); ok {
			projector.CloseOrgOrderSaid(conn, strings.TrimSpace(p.WS), strings.TrimSpace(p.ID), p.Run)
		}
		return &out, nil
	})
}

// orgOrderKindBody is the reminder's or watch's words an organization's
// order create sends, checked as the server checks them.
func orgOrderKindBody(p OrgOrderCreateParams) error {
	switch strings.TrimSpace(p.Kind) {
	case "":
		if strings.TrimSpace(p.Says) != "" || p.Look != nil || strings.TrimSpace(p.Condition) != "" || p.Once {
			return Errorf(CodeBadParams, "only a reminder or a watch says a line; only a watch looks")
		}
	case factory.OrderKindReminder, factory.OrderKindWatch:
		if strings.TrimSpace(p.Says) == "" {
			return Errorf(CodeBadParams, "a reminder or a watch needs the line it says")
		}
		if strings.TrimSpace(p.Does) != "" {
			return Errorf(CodeBadParams, "a reminder or a watch says a line and does no work")
		}
	default:
		return Errorf(CodeBadParams, "kind is reminder, watch, or empty for work")
	}
	return nil
}
