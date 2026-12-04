package serve

import (
	"slices"
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
)

// A DESK'S AFI TURN IS UNDONE BY THE SAME DOOR AS THE SERVER'S. A task the
// desk's Afi makes through the person's token, with words_by "afi" and its
// desk turn, leaves a receipt: afi.turn.effects says its undo is open,
// afi.turn.undo refuses a stale revision and then takes it back, and once it
// is gone the turn's effects say so. Only the person who made it sees it.
func TestDeskAfiTurnTaskIsUndoneByTheTurnDoor(t *testing.T) {
	o := newWSOrg(t)
	_, ws, _, _ := o.orgScene(t)
	now := time.Now().UTC()
	o.h.config.Now = func() time.Time { return now }
	base := "/v1/workstreams/" + ws.ID
	const turn = "desk_ag-7.12"
	var features api.Features
	o.do(t, "santosh", "GET", "/v1/features", -1, nil, 200, &features)
	if !slices.Contains(features.Features, api.FeatureAfiDeskTurnUndo) {
		t.Fatalf("features = %v; want %s", features.Features, api.FeatureAfiDeskTurnUndo)
	}
	var made api.WorkstreamTask
	o.do(t, "santosh", "POST", base+"/tasks", -1, map[string]any{
		"title": "Book the venue", "done_by": map[string]string{"kind": "person", "id": "santosh"},
		"words_by": "afi", "afi_turn": turn,
	}, 201, &made)

	path := base + "/agent/turns/" + turn
	o.do(t, "mia", "GET", path+"/effects", -1, nil, 404, nil)
	var effects api.TurnEffects
	o.do(t, "santosh", "GET", path+"/effects", -1, nil, 200, &effects)
	if len(effects.Effects) != 1 || effects.Effects[0].ID != made.ID || effects.Effects[0].Kind != "task" ||
		effects.Effects[0].Rev != made.Rev || !slices.Contains(effects.Effects[0].Actions, "undo") {
		t.Fatalf("effects = %+v; want the task's open undo", effects)
	}

	stale := made.Rev + 1
	var undo api.TurnUndoResult
	o.do(t, "santosh", "POST", path+"/undo", -1, api.TurnUndo{Objects: []api.TurnUndoObject{{ID: made.ID, Rev: &stale}}}, 200, &undo)
	if len(undo.Outcomes) != 1 || undo.Outcomes[0].Status != 412 || undo.Outcomes[0].Message == "" {
		t.Fatalf("stale undo = %+v; want a 412 with its reason", undo)
	}
	o.do(t, "santosh", "GET", base+"/tasks/"+made.ID, -1, nil, 200, nil)

	o.do(t, "santosh", "POST", path+"/undo", -1, api.TurnUndo{Objects: []api.TurnUndoObject{{ID: made.ID, Rev: &made.Rev}}}, 200, &undo)
	if len(undo.Outcomes) != 1 || undo.Outcomes[0].Status != 200 {
		t.Fatalf("undo = %+v", undo)
	}
	o.do(t, "santosh", "GET", base+"/tasks/"+made.ID, -1, nil, 404, nil)
	o.do(t, "santosh", "GET", path+"/effects", -1, nil, 200, &effects)
	if len(effects.Effects) != 1 || slices.Contains(effects.Effects[0].Actions, "undo") {
		t.Fatalf("effects after undo = %+v; want the undo closed", effects)
	}
}

// The window and the revision rule hold for a desk turn as for the server's:
// a late undo is refused and keeps the task.
func TestDeskAfiTurnUndoClosesWithItsWindow(t *testing.T) {
	o := newWSOrg(t)
	_, ws, _, _ := o.orgScene(t)
	now := time.Now().UTC()
	o.h.config.Now = func() time.Time { return now }
	base := "/v1/workstreams/" + ws.ID
	var made api.WorkstreamTask
	o.do(t, "santosh", "POST", base+"/tasks", -1, map[string]any{
		"title": "Call the caterer", "done_by": map[string]string{"kind": "person", "id": "santosh"},
		"words_by": "afi", "afi_turn": "desk_ag-7.13",
	}, 201, &made)
	now = now.Add(time.Hour)
	path := base + "/agent/turns/desk_ag-7.13"
	var effects api.TurnEffects
	o.do(t, "santosh", "GET", path+"/effects", -1, nil, 200, &effects)
	if len(effects.Effects) != 1 || slices.Contains(effects.Effects[0].Actions, "undo") {
		t.Fatalf("late effects = %+v; want no undo", effects)
	}
	var undo api.TurnUndoResult
	o.do(t, "santosh", "POST", path+"/undo", -1, api.TurnUndo{Objects: []api.TurnUndoObject{{ID: made.ID, Rev: &made.Rev}}}, 200, &undo)
	if len(undo.Outcomes) != 1 || undo.Outcomes[0].Status != 409 {
		t.Fatalf("late undo = %+v", undo)
	}
	o.do(t, "santosh", "GET", base+"/tasks/"+made.ID, -1, nil, 200, nil)
}

// A desk turn is named only with Afi's words, only as desk_…, so it can never
// reach a receipt the server's own agent kept, and a person's own task never
// gets one.
func TestDeskAfiTurnIsRefusedWithoutAfiOrOutsideItsNames(t *testing.T) {
	o := newWSOrg(t)
	_, ws, _, _ := o.orgScene(t)
	base := "/v1/workstreams/" + ws.ID
	doer := map[string]string{"kind": "person", "id": "santosh"}
	o.do(t, "santosh", "POST", base+"/tasks", -1, map[string]any{"title": "Mine", "done_by": doer, "afi_turn": "desk_x"}, 422, nil)
	o.do(t, "santosh", "POST", base+"/tasks", -1, map[string]any{"title": "Server's", "done_by": doer, "words_by": "afi", "afi_turn": "turn_tk_1"}, 422, nil)
	o.do(t, "santosh", "POST", base+"/tasks", -1, map[string]any{"title": "Slash", "done_by": doer, "words_by": "afi", "afi_turn": "desk_a/b"}, 422, nil)
	o.do(t, "santosh", "GET", base+"/agent/turns/desk_x/effects", -1, nil, 404, nil)
}

// A paused automation and a link the desk's Afi makes in a turn are undone
// the same way, each by its own rules.
func TestDeskAfiTurnUndoesPausedOrderAndLink(t *testing.T) {
	o := newWSOrg(t)
	_, ws, _, _ := o.orgScene(t)
	base := "/v1/workstreams/" + ws.ID
	const turn = "desk_ag-7.14"
	off := false
	var order api.WorkstreamOrder
	o.do(t, "santosh", "POST", base+"/orders", -1, map[string]any{
		"title": "Review notes", "when": "every 1h", "does": "Review the notes", "on": off,
		"words_by": "afi", "afi_turn": turn,
	}, 201, &order)
	var link api.WorkstreamFile
	o.do(t, "santosh", "POST", base+"/files", -1, map[string]any{
		"kind": factory.FileLink, "name": "Venue site", "url": "https://example.com/venue",
		"made_by": map[string]string{"kind": factory.MakerAfi}, "afi_turn": turn,
	}, 201, &link)
	path := base + "/agent/turns/" + turn
	var effects api.TurnEffects
	o.do(t, "santosh", "GET", path+"/effects", -1, nil, 200, &effects)
	if len(effects.Effects) != 2 {
		t.Fatalf("effects = %+v", effects)
	}
	var input api.TurnUndo
	for _, e := range effects.Effects {
		if !slices.Contains(e.Actions, "undo") {
			t.Fatalf("effect = %+v; want an open undo", e)
		}
		input.Objects = append(input.Objects, api.TurnUndoObject{ID: e.ID, Rev: &e.Rev})
	}
	var undo api.TurnUndoResult
	o.do(t, "santosh", "POST", path+"/undo", -1, input, 200, &undo)
	for _, outcome := range undo.Outcomes {
		if outcome.Status != 200 {
			t.Fatalf("undo = %+v", undo)
		}
	}
	var kept api.WorkstreamOrders
	o.do(t, "santosh", "GET", base+"/orders", -1, nil, 200, &kept)
	if len(kept.Orders) != 0 {
		t.Fatalf("orders after undo = %+v", kept.Orders)
	}
}
