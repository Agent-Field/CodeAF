package serve

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
)

func TestCreateTaskWithCrewDoer(t *testing.T) {
	o, path := taskOrg(t, "edit")
	o.h.config.WorkstreamAgents = func(factory.OrgWorkstream) []WorkstreamAgent {
		return []WorkstreamAgent{{ID: "ag-copy", Name: "Copy crew", Crew: true}, {ID: "ag-solo", Name: "Solo"}}
	}
	for _, id := range []string{"ag-solo", "ag-other"} {
		o.do(t, "santosh", "POST", path+"/tasks", -1, map[string]any{
			"title": "Draft release notes", "done_by": map[string]string{"kind": "crew", "crew_id": id},
		}, 422, nil)
	}
	var made api.WorkstreamTask
	o.do(t, "santosh", "POST", path+"/tasks", -1, map[string]any{
		"title": "Draft release notes", "done_by": map[string]string{"kind": "crew", "crew_id": "ag-copy", "name": "Untrusted name"},
	}, 201, &made)
	var read api.WorkstreamTask
	o.do(t, "santosh", "GET", path+"/tasks/"+made.ID, -1, nil, 200, &read)
	if read.DoneBy.Kind != "crew" || read.DoneBy.Name != "Copy crew" || read.Owner.ID != "santosh" {
		t.Fatalf("task has doer %+v and owner %+v", read.DoneBy, read.Owner)
	}
	legacy := httptest.NewRequest(http.MethodGet, path+"/tasks/"+made.ID, nil)
	legacy.Header.Set("Authorization", "Bearer "+o.tokens["santosh"])
	legacy.Header.Set("User-Agent", "codeaf-app")
	rec := httptest.NewRecorder()
	o.h.ServeHTTP(rec, legacy)
	var before api.WorkstreamTask
	if rec.Code != 200 || json.Unmarshal(rec.Body.Bytes(), &before) != nil ||
		before.DoneBy.Kind != "agent" || !before.DoneBy.Crew || before.DoneBy.AgentID != "ag-copy" {
		t.Fatalf("older app read %d %s", rec.Code, rec.Body)
	}
	legacy.Header.Set(api.TaskCrewDoerHeader, "1")
	rec = httptest.NewRecorder()
	o.h.ServeHTTP(rec, legacy)
	if rec.Code != 200 || json.Unmarshal(rec.Body.Bytes(), &read) != nil ||
		read.DoneBy.Kind != "crew" || read.DoneBy.CrewID != "ag-copy" {
		t.Fatalf("new app read %d %s", rec.Code, rec.Body)
	}
}
