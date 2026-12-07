package serve

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
)

// Afi pauses a standing order a person asked it to pause: the tool switches
// the order off through the route a person's client uses, and answers the
// order as it now stands, so the model can say what changed.
func TestAfiPausesAStandingOrderThroughTheViewersRoute(t *testing.T) {
	o := newWSOrg(t)
	_, ws, _, _ := o.orgScene(t)
	var order api.WorkstreamOrder
	seenOrders := make(chan []api.WorkstreamOrder, 1)
	paused := make(chan string, 1)
	o.serverMode(t, func(ctx context.Context, turn AgentTurn) (AgentTurnEnd, error) {
		if turn.Task != nil {
			return AgentTurnEnd{}, nil
		}
		door := turn.Door.(workDoor)
		raw, err := door.Work(ctx, "ws_creation_context", json.RawMessage(`{}`))
		if err != nil {
			t.Error(err)
			return AgentTurnEnd{}, err
		}
		var listed struct {
			Orders []api.WorkstreamOrder `json:"orders"`
		}
		if err := json.Unmarshal([]byte(raw), &listed); err != nil {
			t.Error(err)
			return AgentTurnEnd{}, err
		}
		seenOrders <- listed.Orders
		args, _ := json.Marshal(map[string]any{"order": order.ID, "rev": order.Rev})
		line, err := door.Work(ctx, "ws_order_pause", args)
		paused <- line
		return AgentTurnEnd{}, err
	})
	on := true
	o.do(t, "santosh", "POST", "/v1/workstreams/"+ws.ID+"/orders", -1,
		factory.WorkstreamOrderNew{Title: "Review launch", When: "every 1h", Does: "Review launch notes", On: &on}, 201, &order)
	o.do(t, "santosh", "POST", "/v1/workstreams/"+ws.ID+"/agent/messages", -1,
		api.AgentMessageNew{Text: "Pause the review order."}, 202, nil)
	o.settle()

	orders := <-seenOrders
	if len(orders) != 1 || orders[0].ID != order.ID || orders[0].Rev != order.Rev || !orders[0].On {
		t.Fatalf("ws_creation_context orders = %+v; want the review order at rev %d, on", orders, order.Rev)
	}
	var answer api.WorkstreamOrder
	if err := json.Unmarshal([]byte(<-paused), &answer); err != nil {
		t.Fatalf("ws_order_pause answered %+v: %v", answer, err)
	}
	if answer.ID != order.ID || answer.On || answer.Rev <= order.Rev {
		t.Fatalf("ws_order_pause answered %+v; want the review order off at a new revision", answer)
	}
	var kept api.WorkstreamOrders
	o.do(t, "santosh", "GET", "/v1/workstreams/"+ws.ID+"/orders", -1, nil, 200, &kept)
	if len(kept.Orders) != 1 || kept.Orders[0].On || kept.Orders[0].Rev != answer.Rev {
		t.Fatalf("kept orders = %+v; want the review order off at rev %d", kept.Orders, answer.Rev)
	}
}

// A pause on a revision the person has not read is refused with the words a
// person's client gets, and the order keeps running.
func TestAfiOrderPauseOnAStaleRevisionChangesNothing(t *testing.T) {
	o := newWSOrg(t)
	_, ws, _, _ := o.orgScene(t)
	var order api.WorkstreamOrder
	var stale int
	refused := make(chan error, 1)
	o.serverMode(t, func(ctx context.Context, turn AgentTurn) (AgentTurnEnd, error) {
		if turn.Task != nil {
			return AgentTurnEnd{}, nil
		}
		args, _ := json.Marshal(map[string]any{"order": order.ID, "rev": stale})
		_, err := turn.Door.(workDoor).Work(ctx, "ws_order_pause", args)
		refused <- err
		return AgentTurnEnd{}, nil
	})
	on := true
	o.do(t, "santosh", "POST", "/v1/workstreams/"+ws.ID+"/orders", -1,
		factory.WorkstreamOrderNew{Title: "Review launch", When: "every 1h", Does: "Review launch notes", On: &on}, 201, &order)
	stale = order.Rev
	o.do(t, "santosh", "PATCH", "/v1/workstreams/"+ws.ID+"/orders/"+order.ID, stale, map[string]string{"title": "Review the launch"}, 200, &order)
	o.do(t, "santosh", "POST", "/v1/workstreams/"+ws.ID+"/agent/messages", -1,
		api.AgentMessageNew{Text: "Pause the review order."}, 202, nil)
	o.settle()
	if err := <-refused; err == nil || !strings.Contains(err.Error(), "changed since you read it") {
		t.Fatalf("ws_order_pause on a stale revision = %v; want the read-it-again refusal", err)
	}
	var kept api.WorkstreamOrders
	o.do(t, "santosh", "GET", "/v1/workstreams/"+ws.ID+"/orders", -1, nil, 200, &kept)
	if len(kept.Orders) != 1 || !kept.Orders[0].On || kept.Orders[0].Rev != order.Rev {
		t.Fatalf("kept orders = %+v; want the review order still on at rev %d", kept.Orders, order.Rev)
	}
}

// Afi pauses with the rights of the person it answers: a person who may edit
// a workstream but does not look after it cannot switch its orders off.
func TestAfiOrderPauseKeepsTheViewersGrants(t *testing.T) {
	o := newWSOrg(t)
	webhook, _, _, _ := o.orgScene(t)
	var pending api.WorkstreamOrder
	refused := make(chan error, 1)
	o.serverMode(t, func(ctx context.Context, turn AgentTurn) (AgentTurnEnd, error) {
		if turn.Task != nil {
			return AgentTurnEnd{}, nil
		}
		args, _ := json.Marshal(map[string]any{"order": pending.ID, "rev": pending.Rev})
		_, err := turn.Door.(workDoor).Work(ctx, "ws_order_pause", args)
		refused <- err
		return AgentTurnEnd{}, nil
	})
	on := true
	o.do(t, "abir", "POST", "/v1/workstreams/"+webhook.ID+"/orders", -1,
		factory.WorkstreamOrderNew{Title: "Review retries", When: "every 1h", Does: "Review retries", On: &on}, 201, &pending)
	o.do(t, "santosh", "POST", "/v1/workstreams/"+webhook.ID+"/agent/messages", -1,
		api.AgentMessageNew{Text: "Pause the retries order."}, 202, nil)
	o.settle()
	if err := <-refused; err == nil || !strings.Contains(err.Error(), "only the person who looks after this workstream") {
		t.Fatalf("ws_order_pause as a member who does not look after the workstream = %v; want the steward refusal", err)
	}
	var kept api.WorkstreamOrders
	o.do(t, "abir", "GET", "/v1/workstreams/"+webhook.ID+"/orders", -1, nil, 200, &kept)
	if len(kept.Orders) != 1 || !kept.Orders[0].On || kept.Orders[0].Rev != pending.Rev {
		t.Fatalf("kept orders = %+v; want the retries order still on at rev %d", kept.Orders, pending.Rev)
	}
}

// The pause tool says only "switch this order off": any other field is
// refused, so Afi cannot switch an order on through it.
func TestAfiOrderPauseRefusesAnythingButSwitchingOff(t *testing.T) {
	o := newWSOrg(t)
	_, ws, _, _ := o.orgScene(t)
	var draft api.WorkstreamOrder
	refusals := make(chan []error, 1)
	o.serverMode(t, func(ctx context.Context, turn AgentTurn) (AgentTurnEnd, error) {
		if turn.Task != nil {
			return AgentTurnEnd{}, nil
		}
		door := turn.Door.(workDoor)
		var got []error
		for _, args := range []string{
			`{"order":"` + draft.ID + `","rev":` + strconv.Itoa(draft.Rev) + `,"on":true}`,
			`{"order":"` + draft.ID + `"}`,
		} {
			_, err := door.Work(ctx, "ws_order_pause", json.RawMessage(args))
			got = append(got, err)
		}
		refusals <- got
		return AgentTurnEnd{}, nil
	})
	off := false
	o.do(t, "santosh", "POST", "/v1/workstreams/"+ws.ID+"/orders", -1,
		factory.WorkstreamOrderNew{Title: "Review launch", When: "every 1h", Does: "Review launch notes", On: &off}, 201, &draft)
	o.do(t, "santosh", "POST", "/v1/workstreams/"+ws.ID+"/agent/messages", -1,
		api.AgentMessageNew{Text: "Switch the order on."}, 202, nil)
	o.settle()
	got := <-refusals
	if got[0] == nil || !strings.Contains(got[0].Error(), "invalid arguments") {
		t.Fatalf(`ws_order_pause with "on" = %v; want the arguments refused`, got[0])
	}
	if got[1] == nil || !strings.Contains(got[1].Error(), "revision") {
		t.Fatalf("ws_order_pause with no revision = %v; want it asked for the revision", got[1])
	}
	var kept api.WorkstreamOrders
	o.do(t, "santosh", "GET", "/v1/workstreams/"+ws.ID+"/orders", -1, nil, 200, &kept)
	if len(kept.Orders) != 1 || kept.Orders[0].On || kept.Orders[0].Rev != draft.Rev {
		t.Fatalf("kept orders = %+v; want the draft as it was at rev %d", kept.Orders, draft.Rev)
	}
}

// Switching a standing order on may start spend, so only a person does it:
// an agent call that asks the route for it is refused, and the order stays
// off. Afi drafts and pauses orders; it does not start them.
func TestAnAgentCannotSwitchAStandingOrderOn(t *testing.T) {
	o := newWSOrg(t)
	_, ws, _, _ := o.orgScene(t)
	o.serverMode(t, func(ctx context.Context, turn AgentTurn) (AgentTurnEnd, error) { return AgentTurnEnd{}, nil })
	off := false
	var draft api.WorkstreamOrder
	o.do(t, "santosh", "POST", "/v1/workstreams/"+ws.ID+"/orders", -1,
		factory.WorkstreamOrderNew{Title: "Review launch", When: "every 1h", Does: "Review launch notes", On: &off}, 201, &draft)
	r := httptest.NewRequest(http.MethodPatch, "/v1/workstreams/"+ws.ID+"/orders/"+draft.ID,
		strings.NewReader(`{"on":true}`))
	r.RemoteAddr = "192.0.2.1:1234"
	r.Header.Set("Authorization", "Bearer "+o.tokens["santosh"])
	r.Header.Set("If-Match", strconv.Itoa(draft.Rev))
	r = r.WithContext(context.WithValue(r.Context(), agentCallKey{}, agentCall{handle: "santosh", agent: "afi", turn: "tn_switch_on"}))
	w := httptest.NewRecorder()
	o.h.ServeHTTP(w, r)
	if w.Code != http.StatusForbidden {
		t.Fatalf("an agent switched a standing order on: %d %s", w.Code, w.Body.String())
	}
	var kept api.WorkstreamOrders
	o.do(t, "santosh", "GET", "/v1/workstreams/"+ws.ID+"/orders", -1, nil, 200, &kept)
	if len(kept.Orders) != 1 || kept.Orders[0].On || kept.Orders[0].Rev != draft.Rev {
		t.Fatalf("kept orders = %+v; want the draft still off at rev %d", kept.Orders, draft.Rev)
	}
}
