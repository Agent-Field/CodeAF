package serve

import (
	"context"
	"net/http"
	"slices"
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory/api"
)

func TestAfiExternalCreationsExposeSafeUndo(t *testing.T) {
	o := newWSOrg(t)
	ws, _, _, _ := o.orgScene(t)
	now := time.Now().UTC()
	o.h.config.Now = func() time.Time { return now }
	provider := &externalUndoFixture{
		project: ws.ID,
		clock:   o.h.config.Now,
		objects: map[string]string{"fresh": "v1", "edited": "v1", "expired": "v1"},
	}
	o.h.config.AfiExternalUndoers = map[string]AfiExternalUndoer{"example": provider}
	turnID := make(chan string, 1)
	o.serverMode(t, func(ctx context.Context, turn AgentTurn) (AgentTurnEnd, error) {
		turnID <- turn.Turn
		recorder := turn.Door.(AfiExternalCreationRecorder)
		for _, id := range []string{"fresh", "edited", "expired", "sent", "unversioned", "unregistered"} {
			created := AfiExternalCreation{
				Provider: "example", ConnectionID: "mia-account", ObjectID: id, ProviderRevision: "v1",
				SupportsUndo: id != "sent",
			}
			switch id {
			case "unversioned":
				created.ProviderRevision = ""
			case "unregistered":
				created.Provider = "other"
			}
			_, err := recorder.RecordExternalCreation(ctx, created)
			if err != nil {
				t.Error(err)
				return AgentTurnEnd{}, err
			}
		}
		return AgentTurnEnd{}, nil
	})
	base := "/v1/workstreams/" + ws.ID + "/agent"
	o.do(t, "mia", "POST", base+"/messages", -1, api.AgentMessageNew{Text: "Create the approved external items."}, 202, nil)
	o.settle()
	path := base + "/turns/" + <-turnID
	o.do(t, "abir", "GET", path+"/effects", -1, nil, 404, nil)
	var wire api.TurnEffects
	o.do(t, "mia", "GET", path+"/effects", -1, nil, 200, &wire)
	if len(wire.Effects) != 6 {
		t.Fatalf("external effects = %+v", wire.Effects)
	}
	byObject := map[string]api.TurnEffect{}
	for _, e := range wire.Effects {
		if e.Kind != "external" || e.Provider == "" || e.Rev != 1 || !e.UndoUntil.Equal(now.Add(30*time.Second)) {
			t.Fatalf("external effect = %+v", e)
		}
		byObject[e.ObjectID] = e
	}
	if !slices.Contains(byObject["fresh"].Actions, "undo") {
		t.Fatalf("fresh undo missing: %+v", byObject["fresh"])
	}
	for _, id := range []string{"sent", "unversioned", "unregistered"} {
		e := byObject[id]
		if len(e.Actions) != 0 || e.UndoUnavailableReason != "This provider cannot undo the creation" {
			t.Fatalf("unsupported effect = %+v", e)
		}
	}
	provider.objects["edited"] = "v2"
	undo := func(ids ...string) []api.TurnUndoOutcome {
		t.Helper()
		var body api.TurnUndo
		for _, id := range ids {
			e := byObject[id]
			body.Objects = append(body.Objects, api.TurnUndoObject{ID: e.ID, Rev: &e.Rev})
		}
		var out api.TurnUndoResult
		o.do(t, "mia", "POST", path+"/undo", -1, body, 200, &out)
		return out.Outcomes
	}
	out := undo("fresh", "sent", "edited")
	if len(out) != 3 || out[0].Status != http.StatusOK || out[1].Status != http.StatusConflict || out[2].Status != http.StatusPreconditionFailed {
		t.Fatalf("undo outcomes = %+v", out)
	}
	now = now.Add(30 * time.Second)
	if out := undo("expired"); len(out) != 1 || out[0].Status != http.StatusConflict {
		t.Fatalf("deadline outcomes = %+v", out)
	}
	if provider.objects["fresh"] != "" || provider.objects["edited"] != "v2" ||
		provider.objects["expired"] != "v1" || !slices.Equal(provider.deletes, []string{"fresh", "edited"}) {
		t.Fatalf("provider after undo: objects %v, delete requests %v", provider.objects, provider.deletes)
	}
}

type externalUndoFixture struct {
	project string
	clock   func() time.Time
	objects map[string]string
	deletes []string
}

func (f *externalUndoFixture) CheckUndo(_ context.Context, target AfiExternalUndo) error {
	if target.Project != f.project || target.Viewer != "mia" || target.ConnectionID != "mia-account" {
		return ErrAfiExternalUndoUnavailable
	}
	rev, ok := f.objects[target.ObjectID]
	if !ok {
		return ErrAfiExternalGone
	}
	if rev != target.ProviderRevision {
		return ErrAfiExternalStale
	}
	if !f.clock().Before(target.UndoUntil) {
		return ErrAfiExternalUndoExpired
	}
	return nil
}

func (f *externalUndoFixture) DeleteIfUnchanged(ctx context.Context, target AfiExternalUndo) error {
	f.deletes = append(f.deletes, target.ObjectID)
	if err := f.CheckUndo(ctx, target); err != nil {
		return err
	}
	delete(f.objects, target.ObjectID)
	return nil
}
