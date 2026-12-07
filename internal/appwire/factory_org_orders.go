package appwire

import (
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
)

// ── AN ORGANIZATION WORKSTREAM'S STANDING ORDERS (fix wave X1, E4 F0/F6) ──
//
// An organization's standing order is kept and run by its server, never by a
// person's computer (internal/automation refuses one there). These forward
// to it:
//
//	factory.org_workstream_orders        OrgOrdersParams      -> OrgOrders  GET    /v1/workstreams/{id}/orders
//	factory.org_workstream_order_create  OrgOrderCreateParams -> OrgOrder   POST   /v1/workstreams/{id}/orders
//	factory.org_workstream_order_update  OrgOrderUpdateParams -> OrgOrder   PATCH  /v1/workstreams/{id}/orders/{oid}  If-Match: rev
//	factory.org_orders.change            OrgOrderTrustParams -> OrgOrder   PATCH  /v1/workstreams/{id}/orders/{oid}  If-Match: rev
//	orders.events                       OrgOrderParams       -> OrgOrderEvents GET /v1/workstreams/{id}/orders/{oid}/events
//	factory.org_workstream_order_delete  OrgOrderParams       -> Empty      DELETE /v1/workstreams/{id}/orders/{oid}
//	factory.org_workstream_order_run     OrgOrderRunParams    -> OrgTask    POST   /v1/workstreams/{id}/orders/{oid}/run  If-Match: rev
//	factory.org_workstream_order_send_to_team OrgOrderTeamSendParams -> OrgTeamStatusSent POST /v1/workstreams/{id}/tasks/{task}/send_to_team
//
// Under org_order_edit, create takes `on` (false makes a copy that is kept
// switched off, in one write) and update takes the order's words and
// schedule (title, does, when, zone, budget_per_run_usd) in place of `on`.
// Under org_order_run_now, run makes one run now at the rev the person read,
// so the per-run budget they were shown (budget_per_run_usd, the order's
// trust) is the one the run keeps: it waits on "Run … now?" unless "Start
// without asking" covers that budget. The next scheduled run does not move.
//
// The list says whether the server runs them (`runs`); a desk offers "Add a
// standing order…" only where it does. Each run is a task of the workstream,
// read and answered through the task methods. A change is relayed as
// factory.org_workstream_changed with part "orders".

// FeatureOrgWorkstreamOrders is the hello word for the methods above.
const FeatureOrgWorkstreamOrders = "org_workstream_orders"

// FeatureOrgOrderTrust advertises the order trust methods. The remote list's
// trust_overrides field indicates support on the selected organization.
const FeatureOrgOrderTrust = "org_order_trust"

// FeatureOrgOrderRunDraft advertises orders.run_draft: the exact pending run
// of a standing order, read-only and permission-checked.
const FeatureOrgOrderRunDraft = "org_order_run_draft"

// OrgOrderRunDraftParams names one run of one order.
type OrgOrderRunDraftParams struct {
	OrgOrderParams
	Run int64 `json:"run"`
}

// OrgOrderRunDraft is that run's draft.
type OrgOrderRunDraft = api.OrderRunDraft

// FeatureOrgOrderEdit advertises create's `on` and update's edit fields.
const FeatureOrgOrderEdit = "org_order_edit"

// FeatureOrgOrderCITrigger advertises create's trigger {kind: "ci_failed"}.
// The selected server's list says ci_triggers: true where it can watch CI.
const FeatureOrgOrderCITrigger = "org_order_ci_trigger"

// FeatureOrgOrderRunNow advertises factory.org_workstream_order_run, the
// same method the hello word "org_order_run" names.
const FeatureOrgOrderRunNow = "org_order_run_now"

// FeatureOrgOrderTeamSend advertises factory.org_workstream_order_send_to_team:
// a person sends the reviewed status a standing order's done run drafted to
// the members of the team that owns the workstream, as an Inbox item.
const FeatureOrgOrderTeamSend = "org_order_team_send"

// OrgOrderTeamSendParams names the run's task and the words the person
// approved.
type OrgOrderTeamSendParams struct {
	OrgConn
	WS   string `json:"ws"`
	Task string `json:"task"`
	Text string `json:"text"`
}

// OrgTeamStatusSent is the server's answer: {team, sent_to, already_sent}.
type OrgTeamStatusSent = api.TeamStatusSent

// OrgOrdersParams names a workstream.
type OrgOrdersParams struct {
	OrgConn
	WS string `json:"ws"`
}

// OrgOrderParams names one of its orders.
type OrgOrderParams struct {
	OrgConn
	WS string `json:"ws"`
	ID string `json:"id"`
}

// OrgOrderCreateParams is a new order: what to do, and when ("every 0 9 *
// * 1", "every 1h") read in zone, the person's IANA time zone.
type OrgOrderCreateParams struct {
	OrgConn
	WS              string  `json:"ws"`
	Title           string  `json:"title,omitempty"`
	When            string  `json:"when"`
	Zone            string  `json:"zone,omitempty"`
	Does            string  `json:"does"`
	BudgetPerRunUSD float64 `json:"budget_per_run_usd,omitempty"`
	// WordsBy is "afi" when the desk's Afi wrote what the order does: it
	// only ever lowers trust in those words (OrgTaskCreateParams.WordsBy).
	WordsBy string `json:"words_by,omitempty"`
	// On false makes the order switched off (hello "org_order_edit"); absent
	// or true, it runs.
	On *bool `json:"on,omitempty"`
	// Trigger runs it on an event in place of When (hello
	// org_order_ci_trigger): {kind: "ci_failed", repo: "owner/name"}, a repo
	// the workstream links, with budget_per_run_usd set.
	Trigger *factory.OrderTrigger `json:"trigger,omitempty"`
	// Kind "reminder" or "watch" (hello org_order_reminders) says Says in
	// place of doing Does; a reminder's When may be "at <RFC 3339>" or "in
	// 2h". A watch takes Condition, Look ({tool, args} with one of the
	// workstream's reading tools or the web, or {afi: true}), Once, and
	// BudgetPerRunUSD for what one check may spend.
	Kind      string             `json:"kind,omitempty" enum:"reminder,watch"`
	Says      string             `json:"says,omitempty"`
	Condition string             `json:"condition,omitempty"`
	Look      *factory.OrderLook `json:"look,omitempty"`
	Once      bool               `json:"once,omitempty"`
	// AfiTurnRef is the desk's Afi chat and turn that made it (hello
	// afi_turn_receipts), sent only with Afi's words: the server keeps the
	// turn's receipt for afi.turn.effects and afi.turn.undo.
	factory.AfiTurnRef
}

// OrgOrderEdit is what an edit replaces: title, schedule, brief and budget.
type OrgOrderEdit struct {
	Title           string  `json:"title,omitempty"`
	When            string  `json:"when"`
	Zone            string  `json:"zone,omitempty"`
	Does            string  `json:"does"`
	BudgetPerRunUSD float64 `json:"budget_per_run_usd,omitempty"`
	WordsBy         string  `json:"words_by,omitempty"`
}

// OrgOrderUpdateParams switches an order on or off, or (hello
// "org_order_edit") edits it, at the rev it was read: exactly one of On,
// Edit (the whole of title, schedule, brief and budget) or the edit fields
// (Title, Does, When, Zone, BudgetPerRunUSD, each left as it is when absent).
type OrgOrderUpdateParams struct {
	OrgConn
	WS   string        `json:"ws"`
	ID   string        `json:"id"`
	Rev  int           `json:"rev"`
	On   *bool         `json:"on"`
	Edit *OrgOrderEdit `json:"edit,omitempty"`
	// The partial edit: any of these, each left as it is when absent.
	Title           *string  `json:"title,omitempty"`
	Does            *string  `json:"does,omitempty"`
	When            *string  `json:"when,omitempty"`
	Zone            *string  `json:"zone,omitempty"`
	BudgetPerRunUSD *float64 `json:"budget_per_run_usd,omitempty"`
	WordsBy         string   `json:"words_by,omitempty"`
}

func (p OrgOrderUpdateParams) edits() bool {
	return p.Title != nil || p.Does != nil || p.When != nil || p.Zone != nil || p.BudgetPerRunUSD != nil
}

// OrgOrderRunParams runs one order now, at the rev it was read.
type OrgOrderRunParams struct {
	OrgConn
	WS  string `json:"ws"`
	ID  string `json:"id"`
	Rev int    `json:"rev"`
}

// OrgOrderTrustParams changes approval policy at the revision last read.
type OrgOrderTrustParams struct {
	OrgOrderParams
	Rev   int                          `json:"rev"`
	Trust factory.WorkstreamOrderTrust `json:"trust" enum:"asks_first,earning,trusted"`
}

type OrgOrderEvents = api.WorkstreamOrderEvents

// OrgOrders and OrgOrder are the server's shapes, passed through.
type (
	OrgOrders = json.RawMessage
	OrgOrder  = json.RawMessage
)

func orgOrdersPath(ws string) (string, error) {
	path, err := orgWorkstreamPath(ws)
	if err != nil {
		return "", err
	}
	return path + "/orders", nil
}

func orgOrderPath(ws, id string) (string, error) {
	path, err := orgOrdersPath(ws)
	if err != nil {
		return "", err
	}
	oid, err := orgSegment("id", id)
	if err != nil {
		return "", err
	}
	return path + "/" + url.PathEscape(oid), nil
}

func withFactoryOrgOrdersFeature(hello Hello, e Engine) Hello {
	if _, ok := e.(Factory); !ok {
		return hello
	}
	if _, ok := e.(FactoryOrg); ok {
		hello = withFeature(withFeature(hello, FeatureOrgWorkstreamOrders), FeatureOrgOrderTrust)
		hello = withFeature(hello, FeatureOrgOrderRunDraft)
		hello = withFeature(withFeature(hello, FeatureOrgOrderEdit), FeatureOrgOrderRunNow)
		hello = withFeature(withFeature(hello, FeatureOrgOrderCITrigger), FeatureOrgOrderTeamSend)
		hello = withFeature(hello, FeatureOrgOrderReminders)
	}
	return hello
}

func init() {
	methods["factory.org_orders.change"] = orgMethod[OrgOrderTrustParams, OrgOrder]("factory.org_orders.change", func(p OrgOrderTrustParams) (OrgRequest, error) {
		path, err := orgOrderPath(p.WS, p.ID)
		if err != nil {
			return OrgRequest{}, err
		}
		rev, err := orgRev(p.Rev, false)
		if err != nil {
			return OrgRequest{}, err
		}
		if !p.Trust.Valid() {
			return OrgRequest{}, Errorf(CodeBadParams, "trust must be asks_first, earning or trusted")
		}
		return OrgRequest{Method: http.MethodPatch, Path: path, IfMatch: rev, Body: api.WorkstreamOrderPatch{Trust: &p.Trust}}, nil
	})
	methods["orders.run_draft"] = orgMethod[OrgOrderRunDraftParams, OrgOrderRunDraft]("orders.run_draft", func(p OrgOrderRunDraftParams) (OrgRequest, error) {
		path, err := orgOrderPath(p.WS, p.ID)
		if err == nil && p.Run < 1 {
			err = Errorf(CodeBadParams, "run must be a positive number")
		}
		return OrgRequest{Method: http.MethodGet, Path: path + "/runs/" + strconv.FormatInt(p.Run, 10) + "/draft"}, err
	})
	methods["orders.events"] = orgMethod[OrgOrderParams, OrgOrderEvents]("orders.events", func(p OrgOrderParams) (OrgRequest, error) {
		path, err := orgOrderPath(p.WS, p.ID)
		return OrgRequest{Method: http.MethodGet, Path: path + "/events"}, err
	})
	methods["factory.org_workstream_orders"] = orgMethod[OrgOrdersParams, OrgOrders]("factory.org_workstream_orders", func(p OrgOrdersParams) (OrgRequest, error) {
		path, err := orgOrdersPath(p.WS)
		return OrgRequest{Method: http.MethodGet, Path: path}, err
	})
	methods["factory.org_workstream_order_create"] = orgMethod[OrgOrderCreateParams, OrgOrder]("factory.org_workstream_order_create", func(p OrgOrderCreateParams) (OrgRequest, error) {
		path, err := orgOrdersPath(p.WS)
		if err != nil {
			return OrgRequest{}, err
		}
		does, when := strings.TrimSpace(p.Does), strings.TrimSpace(p.When)
		if err := orgOrderKindBody(p); err != nil {
			return OrgRequest{}, err
		}
		switch {
		case does == "" && strings.TrimSpace(p.Kind) == "":
			return OrgRequest{}, Errorf(CodeBadParams, "an automation needs something to do")
		case len(does) > orderTextMost:
			return OrgRequest{}, Errorf(CodeBadParams, "what an automation does is at most %d characters", orderTextMost)
		case when == "" && p.Trigger == nil:
			return OrgRequest{}, Errorf(CodeBadParams, "an automation needs a time or a trigger")
		case when != "" && p.Trigger != nil:
			return OrgRequest{}, Errorf(CodeBadParams, "an automation can use either a time or a trigger")
		case p.BudgetPerRunUSD < 0:
			return OrgRequest{}, Errorf(CodeBadParams, "a budget per run is above zero")
		}
		return OrgRequest{Method: http.MethodPost, Path: path, Body: struct {
			Title           string                `json:"title,omitempty"`
			When            string                `json:"when,omitempty"`
			Zone            string                `json:"zone,omitempty"`
			Does            string                `json:"does,omitempty"`
			BudgetPerRunUSD float64               `json:"budget_per_run_usd,omitempty"`
			WordsBy         string                `json:"words_by,omitempty"`
			On              *bool                 `json:"on,omitempty"`
			Trigger         *factory.OrderTrigger `json:"trigger,omitempty"`
			Kind            string                `json:"kind,omitempty"`
			Says            string                `json:"says,omitempty"`
			Condition       string                `json:"condition,omitempty"`
			Look            *factory.OrderLook    `json:"look,omitempty"`
			Once            bool                  `json:"once,omitempty"`
			factory.AfiTurnRef
		}{strings.TrimSpace(p.Title), when, strings.TrimSpace(p.Zone), does, p.BudgetPerRunUSD, strings.TrimSpace(p.WordsBy), p.On, p.Trigger,
			strings.TrimSpace(p.Kind), strings.TrimSpace(p.Says), strings.TrimSpace(p.Condition), p.Look, p.Once, p.AfiTurnRef}}, nil
	})
	methods["factory.org_workstream_order_update"] = orgMethod[OrgOrderUpdateParams, OrgOrder]("factory.org_workstream_order_update", func(p OrgOrderUpdateParams) (OrgRequest, error) {
		path, err := orgOrderPath(p.WS, p.ID)
		if err != nil {
			return OrgRequest{}, err
		}
		rev, err := orgRev(p.Rev, false)
		if err != nil {
			return OrgRequest{}, err
		}
		kinds := 0
		for _, set := range []bool{p.On != nil, p.Edit != nil, p.edits()} {
			if set {
				kinds++
			}
		}
		if kinds != 1 {
			return OrgRequest{}, Errorf(CodeBadParams, "on says whether it runs; edit, or the edit fields, change what it does; send one")
		}
		if p.Edit != nil {
			return OrgRequest{Method: http.MethodPatch, Path: path, Body: map[string]any{"edit": p.Edit}, IfMatch: rev}, nil
		}
		if p.edits() {
			switch {
			case p.Does != nil && (strings.TrimSpace(*p.Does) == "" || len(*p.Does) > orderTextMost):
				return OrgRequest{}, Errorf(CodeBadParams, "what an automation does is 1 to %d characters", orderTextMost)
			case p.BudgetPerRunUSD != nil && *p.BudgetPerRunUSD < 0:
				return OrgRequest{}, Errorf(CodeBadParams, "a budget per run is above zero")
			}
			body := map[string]any{}
			if p.Title != nil {
				body["title"] = *p.Title
			}
			if p.Does != nil {
				body["does"] = *p.Does
			}
			if p.When != nil {
				body["when"] = *p.When
			}
			if p.Zone != nil {
				body["zone"] = *p.Zone
			}
			if p.BudgetPerRunUSD != nil {
				body["budget_per_run_usd"] = *p.BudgetPerRunUSD
			}
			if w := strings.TrimSpace(p.WordsBy); w != "" {
				body["words_by"] = w
			}
			return OrgRequest{Method: http.MethodPatch, Path: path, Body: body, IfMatch: rev}, nil
		}
		return OrgRequest{Method: http.MethodPatch, Path: path, Body: map[string]bool{"on": *p.On}, IfMatch: rev}, nil
	})
	// factory.org_workstream_order_run runs an order once, now (hello
	// "org_order_run"): only an order with a budget per run, which bounds
	// the run, and at the revision read.
	methods["factory.org_workstream_order_run"] = orgMethod[OrgOrderRunParams, json.RawMessage]("factory.org_workstream_order_run", func(p OrgOrderRunParams) (OrgRequest, error) {
		path, err := orgOrderPath(p.WS, p.ID)
		if err != nil {
			return OrgRequest{}, err
		}
		rev, err := orgRev(p.Rev, false)
		if err != nil {
			return OrgRequest{}, err
		}
		return OrgRequest{Method: http.MethodPost, Path: path + "/run", Body: struct{}{}, IfMatch: rev}, nil
	})
	methods["factory.org_workstream_order_send_to_team"] = orgMethod[OrgOrderTeamSendParams, OrgTeamStatusSent]("factory.org_workstream_order_send_to_team", func(p OrgOrderTeamSendParams) (OrgRequest, error) {
		path, err := orgWorkstreamPath(p.WS)
		if err != nil {
			return OrgRequest{}, err
		}
		task, err := orgSegment("task", p.Task)
		if err != nil {
			return OrgRequest{}, err
		}
		text := strings.TrimSpace(p.Text)
		if text == "" || len(text) > 32<<10 {
			return OrgRequest{}, Errorf(CodeBadParams, "the status is 1 to 32768 bytes")
		}
		return OrgRequest{Method: http.MethodPost, Path: path + "/tasks/" + url.PathEscape(task) + "/send_to_team", Body: api.TeamStatusSend{Text: text}}, nil
	})
	methods["factory.org_workstream_order_delete"] = orgMethod[OrgOrderParams, Empty]("factory.org_workstream_order_delete", func(p OrgOrderParams) (OrgRequest, error) {
		path, err := orgOrderPath(p.WS, p.ID)
		return OrgRequest{Method: http.MethodDelete, Path: path}, err
	})
}
