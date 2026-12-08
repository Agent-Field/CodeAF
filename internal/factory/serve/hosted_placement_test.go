package serve

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/Agent-Field/agentfield/sdk/go/ai"
	"github.com/Agent-Field/codeaf/internal/factory/api"
)

func TestHostedSessionPlacementKeepsTheAudienceAndThePayer(t *testing.T) {
	rg := newMeteredRig(t, 0, func(ctx context.Context, _, model string) (*ai.Response, error) {
		return meteredAnswer(ctx, model, "answer", 0.05), nil
	})
	ws := rg.wsOrg.create(t, "santosh", api.WorkstreamNew{Name: "Destination"})
	contractWorkstreamShares(t, rg.wsOrg, ws.ID, "mia", "edit")
	id := rg.create(t, "santosh")
	session := "/v1/hosted/sessions/" + id
	resource := "/v1/resources/session/" + id
	charge := func() {
		t.Helper()
		if w := callHostedModel(rg, id, testHostedBody); w.Code != http.StatusOK {
			t.Fatalf("model: %d %s", w.Code, w.Body)
		}
	}
	charge()
	move := rg.send("santosh", http.MethodPost, resource+"/move", map[string]string{"to": ws.ID}, nil)
	if move.Code != http.StatusOK {
		t.Fatalf("move: %d %s", move.Code, move.Body)
	}
	owner := rg.send("santosh", http.MethodGet, "/v1/hosted/sessions", nil, nil)
	if owner.Code != http.StatusOK || !strings.Contains(owner.Body.String(), id) || !strings.Contains(owner.Body.String(), ws.ID) {
		t.Fatalf("owner's list: %d %s", owner.Code, owner.Body)
	}
	guest := rg.send("mia", http.MethodGet, session, nil, nil)
	if guest.Code != http.StatusNotFound {
		t.Fatalf("workstream membership must not open this session: %d %s", guest.Code, guest.Body)
	}
	hostedGrant(t, rg, "santosh", id, "mia", "view")
	guestList := rg.send("mia", http.MethodGet, "/v1/hosted/sessions", nil, nil)
	if guestList.Code != http.StatusOK || !strings.Contains(guestList.Body.String(), id) || !strings.Contains(guestList.Body.String(), ws.ID) {
		t.Fatalf("grantee's list: %d %s", guestList.Code, guestList.Body)
	}
	charge()
	space := myHostedSpace(t, rg, "santosh").Workstream.ID
	if rows := hostedSpendRows(t, rg, space); len(rows) != 2 || rows[0].Chat != "hosted:"+id || rows[1].Chat != "hosted:"+id {
		t.Fatalf("both charges should be on the session owner's allowance: %+v", rows)
	}
	if rows := hostedSpendRows(t, rg, ws.ID); len(rows) != 0 {
		t.Fatalf("the workstream budget received the session charge: %+v", rows)
	}
}

func TestHostedSessionStartsInAnEditableWorkstream(t *testing.T) {
	rg := newHostedRig(t)
	ws := rg.wsOrg.create(t, "santosh", api.WorkstreamNew{Name: "Destination"})
	contractWorkstreamShares(t, rg.wsOrg, ws.ID, "mia", "view")
	path := "/v1/hosted/sessions?workstream=" + ws.ID
	if w := rg.send("mia", http.MethodPost, path, nil, nil); w.Code != http.StatusForbidden {
		t.Fatalf("a viewer cannot start a session here: %d %s", w.Code, w.Body)
	}
	if w := rg.send("santosh", http.MethodPost, path, nil, nil); w.Code != http.StatusCreated || jsonField(w.Body.Bytes(), "workstream") != ws.ID {
		t.Fatalf("start here: %d %s", w.Code, w.Body)
	}
}
