package serve

import (
	"context"
	"encoding/json"
	"slices"
	"testing"

	"github.com/Agent-Field/codeaf/internal/factory/api"
)

func TestAfiProjectUndoRefusesNewFilesInChild(t *testing.T) {
	o := newWSOrg(t)
	_, ws, _, _ := o.orgScene(t)
	turnID := make(chan string, 1)
	o.serverMode(t, func(ctx context.Context, turn AgentTurn) (AgentTurnEnd, error) {
		turnID <- turn.Turn
		args, _ := json.Marshal(map[string]any{"rev": ws.Rev, "name": "Afi child"})
		_, err := turn.Door.(workDoor).Work(ctx, "ws_project_create", args)
		if err != nil {
			t.Error(err)
		}
		return AgentTurnEnd{}, err
	})
	base := "/v1/workstreams/" + ws.ID
	o.do(t, "santosh", "POST", base+"/agent/messages", -1, api.AgentMessageNew{Text: "Open a child project."}, 202, nil)
	o.settle()
	path := base + "/agent/turns/" + <-turnID
	var effects api.TurnEffects
	o.do(t, "santosh", "GET", path+"/effects", -1, nil, 200, &effects)
	if len(effects.Effects) != 1 || effects.Effects[0].Kind != "project" {
		t.Fatalf("effects = %+v", effects)
	}
	child := effects.Effects[0]
	o.do(t, "santosh", "GET", "/v1/workstreams/"+child.ID+"/files", -1, nil, 200, nil)
	o.do(t, "santosh", "GET", path+"/effects", -1, nil, 200, &effects)
	if !slices.Contains(effects.Effects[0].Actions, "undo") {
		t.Fatalf("opening files disabled undo: %+v", effects)
	}
	o.do(t, "santosh", "POST", "/v1/workstreams/"+child.ID+"/files", -1, api.FileNew{Kind: "link", URL: "https://example.com/spec"}, 201, nil)
	var undo api.TurnUndoResult
	o.do(t, "santosh", "POST", path+"/undo", -1, api.TurnUndo{Objects: []api.TurnUndoObject{{ID: child.ID, Rev: &child.Rev}}}, 200, &undo)
	if len(undo.Outcomes) != 1 || undo.Outcomes[0].Status != 409 {
		t.Fatalf("undo outcome = %+v", undo)
	}
}
