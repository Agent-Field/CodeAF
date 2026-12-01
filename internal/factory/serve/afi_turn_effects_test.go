package serve

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory/api"
)

func TestAfiTurnUndoChecksDeadlineAndCreationRevision(t *testing.T) {
	o := newWSOrg(t)
	ws, _, _, _ := o.orgScene(t)
	now := time.Now().UTC()
	o.h.config.Now = func() time.Time { return now }
	turnID := make(chan string, 1)
	o.serverMode(t, func(ctx context.Context, turn AgentTurn) (AgentTurnEnd, error) {
		turnID <- turn.Turn
		door := turn.Door.(workDoor)
		for _, title := range []string{"Edited", "Untouched", "Expired"} {
			args, _ := json.Marshal(map[string]any{"title": title, "request": "Draft a checklist", "goal": "Document a release", "deliverable": "A checklist", "acceptance": []string{"Lists the checks", "Uses plain words"}})
			if _, err := door.Work(ctx, "ws_task_create", args); err != nil {
				t.Error(err)
				return AgentTurnEnd{}, err
			}
		}
		return AgentTurnEnd{}, nil
	})
	base := "/v1/workstreams/" + ws.ID
	o.do(t, "mia", "POST", base+"/agent/messages", -1, api.AgentMessageNew{Text: "Make three tasks."}, 202, nil)
	o.settle()
	path := base + "/agent/turns/" + <-turnID
	o.do(t, "abir", "GET", path+"/effects", -1, nil, 404, nil)
	var effects struct {
		Effects []struct {
			ID  string
			Rev int
		}
	}
	o.do(t, "mia", "GET", path+"/effects", -1, nil, 200, &effects)
	if len(effects.Effects) != 3 {
		t.Fatalf("effects = %+v", effects)
	}
	edited, untouched, expired := effects.Effects[0], effects.Effects[1], effects.Effects[2]
	o.do(t, "mia", "PATCH", base+"/tasks/"+edited.ID, edited.Rev, map[string]string{"title": "Changed"}, 200, nil)
	var undo struct{ Outcomes []struct{ Status int } }
	body := map[string]any{"objects": effects.Effects[:2]}
	o.do(t, "mia", "POST", path+"/undo", -1, body, 200, &undo)
	if len(undo.Outcomes) != 2 || undo.Outcomes[0].Status != 412 || undo.Outcomes[1].Status != 200 {
		t.Fatalf("undo = %+v", undo)
	}
	o.do(t, "mia", "GET", base+"/tasks/"+untouched.ID, -1, nil, 404, nil)
	now = now.Add(time.Hour)
	o.do(t, "mia", "POST", path+"/undo", -1, map[string]any{"objects": effects.Effects[2:]}, 200, &undo)
	if len(undo.Outcomes) != 1 || undo.Outcomes[0].Status != 409 {
		t.Fatalf("late undo = %+v", undo)
	}
	o.do(t, "mia", "GET", base+"/tasks/"+expired.ID, -1, nil, 200, nil)
}
