package serve

import (
	"context"
	"encoding/json"
	"slices"
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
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

func TestAfiTurnRecordsCreatedDocument(t *testing.T) {
	o := newWSOrg(t)
	ws, _, _, _ := o.orgScene(t)
	turnID := make(chan string, 1)
	o.serverMode(t, func(ctx context.Context, turn AgentTurn) (AgentTurnEnd, error) {
		turnID <- turn.Turn
		for _, title := range []string{"Untouched", "Live edit", "File edit"} {
			if _, err := turn.Door.WritePage(ctx, "", title, "Check the deployment status."); err != nil {
				t.Error(err)
				return AgentTurnEnd{}, err
			}
		}
		return AgentTurnEnd{}, nil
	})
	base := "/v1/workstreams/" + ws.ID + "/agent"
	o.do(t, "mia", "POST", base+"/messages", -1, api.AgentMessageNew{Text: "Make a runbook."}, 202, nil)
	o.settle()
	path := base + "/turns/" + <-turnID
	var effects api.TurnEffects
	o.do(t, "mia", "GET", path+"/effects", -1, nil, 200, &effects)
	if len(effects.Effects) != 3 {
		t.Fatalf("effects = %+v", effects)
	}
	filesURL := "/v1/workstreams/" + ws.ID + "/files"
	var files api.WorkstreamFiles
	o.do(t, "mia", "GET", filesURL, -1, nil, 200, &files)
	byName := map[string]factory.WorkstreamFile{}
	for _, file := range files.Files {
		byName[file.Name] = file
	}
	docURL := func(title string) string { return "/v1/docs/ws/" + ws.ID + "/page/" + byName[title].PageID }
	for _, e := range effects.Effects {
		if e.Kind != "document" || !slices.Contains(e.Actions, "undo") {
			t.Fatalf("effect = %+v", e)
		}
	}
	o.do(t, "mia", "POST", docURL("Live edit")+"/updates", -1, api.DocUpdatePost{Update: b64("an edit"), Seed: true}, 200, nil)
	file := byName["File edit"]
	o.do(t, "mia", "PATCH", filesURL+"/"+file.ID, file.Rev, map[string]string{"name": "renamed"}, 200, nil)
	var undo api.TurnUndoResult
	var input api.TurnUndo
	for _, title := range []string{"Untouched", "Live edit", "File edit"} {
		f := byName[title]
		input.Objects = append(input.Objects, api.TurnUndoObject{ID: f.ID, Rev: &f.Rev})
	}
	o.do(t, "mia", "POST", path+"/undo", -1, input, 200, &undo)
	if len(undo.Outcomes) != 3 || undo.Outcomes[0].Status != 200 || undo.Outcomes[1].Status != 412 || undo.Outcomes[2].Status != 412 {
		t.Fatalf("undo = %+v", undo)
	}
	o.do(t, "mia", "GET", docURL("Untouched"), -1, nil, 404, nil)
	o.do(t, "mia", "GET", docURL("Live edit"), -1, nil, 200, nil)
}

func TestAfiTurnUndoRemovesUnusedLinkAtItsCreationRevision(t *testing.T) {
	o := newWSOrg(t)
	ws, _, _, _ := o.orgScene(t)
	turnID := make(chan string, 1)
	o.serverMode(t, func(ctx context.Context, turn AgentTurn) (AgentTurnEnd, error) {
		turnID <- turn.Turn
		_, err := turn.Door.(workDoor).Work(ctx, "ws_file_create", json.RawMessage(`{"kind":"link","name":"Runbook","url":"https://example.com/runbook"}`))
		if err != nil {
			t.Error(err)
		}
		return AgentTurnEnd{}, err
	})
	base := "/v1/workstreams/" + ws.ID
	o.do(t, "mia", "POST", base+"/agent/messages", -1, api.AgentMessageNew{Text: "Save this link."}, 202, nil)
	o.settle()
	path := base + "/agent/turns/" + <-turnID
	var effects api.TurnEffects
	o.do(t, "mia", "GET", path+"/effects", -1, nil, 200, &effects)
	if len(effects.Effects) != 1 || !slices.Contains(effects.Effects[0].Actions, "undo") {
		t.Fatalf("effects = %+v", effects)
	}
	e := effects.Effects[0]
	var undo api.TurnUndoResult
	o.do(t, "mia", "POST", path+"/undo", -1, api.TurnUndo{Objects: []api.TurnUndoObject{{ID: e.ID, Rev: &e.Rev}}}, 200, &undo)
	if len(undo.Outcomes) != 1 || undo.Outcomes[0].Status != 200 {
		t.Fatalf("undo = %+v", undo)
	}
	var files api.WorkstreamFiles
	o.do(t, "mia", "GET", base+"/files", -1, nil, 200, &files)
	for _, file := range files.Files {
		if file.ID == e.ID && file.DeletedAt == nil {
			t.Fatalf("link still visible: %+v", file)
		}
	}
}

func TestAfiTurnCreatesAndUndoesChildProjectAndPausedOrder(t *testing.T) {
	o := newWSOrg(t)
	_, ws, _, _ := o.orgScene(t)
	turnID := make(chan string, 1)
	o.serverMode(t, func(ctx context.Context, turn AgentTurn) (AgentTurnEnd, error) {
		turnID <- turn.Turn
		door := turn.Door.(workDoor)
		for _, action := range []struct {
			tool   string
			fields map[string]any
		}{
			{"ws_project_create", map[string]any{"rev": ws.Rev, "name": "Afi child"}},
			{"ws_order_create", map[string]any{"rev": ws.Rev, "name": "Review notes", "when": "every 1h", "does": "Review the notes"}},
		} {
			body, _ := json.Marshal(action.fields)
			if _, err := door.Work(ctx, action.tool, body); err != nil {
				t.Error(err)
				return AgentTurnEnd{}, err
			}
		}
		return AgentTurnEnd{}, nil
	})
	base := "/v1/workstreams/" + ws.ID
	o.do(t, "santosh", "POST", base+"/agent/messages", -1, api.AgentMessageNew{Text: "Create a child project and draft an order."}, 202, nil)
	o.settle()
	path := base + "/agent/turns/" + <-turnID
	var effects api.TurnEffects
	o.do(t, "santosh", "GET", path+"/effects", -1, nil, 200, &effects)
	if len(effects.Effects) != 2 {
		t.Fatalf("effects = %+v", effects)
	}
	var input api.TurnUndo
	var childID string
	for _, e := range effects.Effects {
		if !slices.Contains(e.Actions, "undo") {
			t.Fatalf("effect = %+v", e)
		}
		if e.Kind == "project" {
			childID = e.ID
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
	var child api.Workstream
	o.do(t, "santosh", "GET", "/v1/workstreams/"+childID, -1, nil, 200, &child)
	if child.ArchivedAt == "" {
		t.Fatal("child was not archived")
	}
}
