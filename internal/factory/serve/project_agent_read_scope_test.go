package serve

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
)

func TestProjectAgentScopeRefusesIntegratedRecallAndConnectorRoutes(t *testing.T) {
	o, path := taskOrg(t, "edit")
	o.serverMode(t, spaceRunner(0, nil))
	var ws api.Workstream
	o.do(t, "santosh", "GET", path, -1, nil, 200, &ws)
	scope := factory.AgentReadScope{FileIDs: []string{}, RepositoryIDs: []string{}, CollectionIDs: []string{}}
	o.do(t, "santosh", "PUT", path+"/agent-read-scope", ws.Rev, map[string]any{"scope": scope}, 200, nil)
	door := &agentDoor{h: o.h, id: ws.ID, asker: "santosh", turn: "scope-test"}
	for _, route := range []struct {
		method  string
		path    string
		handler http.HandlerFunc
		words   string
	}{
		{http.MethodPost, "/v1/library/recall/estimate", o.h.organizationRecallEstimate, "a signed-in person approves Library recall"},
		{http.MethodPost, "/v1/library/recall", o.h.organizationRecallApply, "a signed-in person approves Library recall"},
		{http.MethodGet, "/v1/afi/sources/snapshot", o.h.afiSources, "Afi settings belong to the signed-in person"},
		{http.MethodGet, "/v1/afi/today", o.h.afiToday, "Afi settings belong to the signed-in person"},
	} {
		t.Run(route.path, func(t *testing.T) {
			_, err := door.call(t.Context(), route.handler, route.method, route.path, nil, nil, -1)
			var refusal agentRefusal
			if !errors.As(err, &refusal) || refusal.status != http.StatusForbidden || refusal.msg != route.words {
				t.Fatalf("project agent got %v, want source refusal", err)
			}
		})
	}
}

func TestProjectAgentReadScopeRefusesSources(t *testing.T) {
	o, path := taskOrg(t, "edit")
	o.serverMode(t, spaceRunner(0, nil))
	var visible, hidden, repo api.WorkstreamFile
	o.do(t, "santosh", "POST", path+"/files", -1, api.FileNew{Kind: "document", Name: "Allowed document", BodyMD: "Allowed words"}, 201, &visible)
	o.do(t, "santosh", "POST", path+"/files", -1, api.FileNew{Kind: "document", Name: "Hidden document", BodyMD: "Private words"}, 201, &hidden)
	o.do(t, "santosh", "POST", path+"/files", -1, api.FileNew{Kind: "repo", Repo: "private/repository"}, 201, &repo)
	var ws api.Workstream
	o.do(t, "santosh", "GET", path, -1, nil, 200, &ws)
	policy := map[string]any{"scope": map[string]any{
		"file_ids": []string{visible.ID, repo.ID}, "repository_ids": []string{}, "collection_ids": []string{},
	}}
	o.do(t, "mia", "PUT", path+"/agent-read-scope", ws.Rev, policy, 404, nil)
	o.do(t, "santosh", "PUT", path+"/agent-read-scope", ws.Rev, policy, 200, nil)
	o.do(t, "santosh", "PUT", path+"/agent-read-scope", ws.Rev, policy, 412, nil)

	d := &agentDoor{h: o.h, id: ws.ID, asker: "santosh"}
	ctx := context.Background()
	for _, tc := range []struct{ kind, id string }{
		{"file", "fi_private"}, {"repo", "private/repository"}, {"collection", "organization-library"},
		{"recall", "library"}, {"connector", "mcp"}, {"web", "https://example.test"},
	} {
		t.Run(tc.kind, func(t *testing.T) {
			type sourceGate interface {
				CanReadProjectSource(context.Context, string, string) bool
			}
			gate, ok := any(d).(sourceGate)
			if !ok || gate.CanReadProjectSource(ctx, tc.kind, tc.id) {
				t.Fatalf("restricted agent opened the %s gate", tc.kind)
			}
		})
	}
	if _, err := (libraryDoor{d}).Library(ctx, "private", "", 0); err == nil {
		t.Fatal("restricted agent searched the organization library")
	}
	got, err := d.Work(ctx, "ws_files", json.RawMessage(`{}`))
	if err != nil || !strings.Contains(got, visible.ID) || strings.Contains(got, hidden.ID) || strings.Contains(got, repo.ID) {
		t.Fatalf("restricted agent file list = %s (%v)", got, err)
	}
	for _, denied := range []string{hidden.ID, repo.ID} {
		args, _ := json.Marshal(map[string]string{"file": denied})
		if got, err := d.Work(ctx, "ws_file_read", args); err == nil {
			t.Fatalf("direct file read passed for %s: %s", denied, got)
		}
	}
	project, err := d.Workstream(ctx)
	if err != nil || len(project.Pages) != 1 || project.Pages[0].BodyMD != "Allowed words" {
		t.Fatalf("restricted project pages = %+v (%v)", project.Pages, err)
	}
}

func TestProjectAgentReadScopeIntersectsAncestorFileRules(t *testing.T) {
	o, parentPath := taskOrg(t, "edit")
	o.serverMode(t, spaceRunner(0, nil))
	var parent api.Workstream
	o.do(t, "santosh", "GET", parentPath, -1, nil, 200, &parent)
	child := o.create(t, "santosh", api.WorkstreamNew{Name: "Child project", Parent: parent.ID})
	var file api.WorkstreamFile
	o.do(t, "santosh", "POST", parentPath+"/files", -1, api.FileNew{Kind: "document", Name: "Parent document", BodyMD: "Parent-only words"}, 201, &file)
	o.do(t, "santosh", "GET", parentPath, -1, nil, 200, &parent)
	o.do(t, "santosh", "PUT", parentPath+"/agent-read-scope", parent.Rev, map[string]any{"scope": map[string]any{
		"file_ids": []string{}, "repository_ids": []string{}, "collection_ids": []string{},
	}}, 200, nil)
	scopePath := "/v1/workstreams/" + child.ID + "/agent-read-scope"
	var receipt api.ProjectAgentReadScope
	o.do(t, "santosh", "PUT", scopePath, child.Rev, map[string]any{"scope": map[string]any{
		"file_ids": []string{file.ID}, "repository_ids": []string{}, "collection_ids": []string{},
	}}, 200, &receipt)
	if !receipt.Inherited {
		t.Fatal("scope did not report an inherited limit")
	}
	d := &agentDoor{h: o.h, id: child.ID, asker: "santosh"}
	args, _ := json.Marshal(map[string]string{"file": file.ID})
	if wire, err := d.Work(context.Background(), "ws_file_read", args); err == nil {
		t.Fatalf("child scope widened its ancestor: %s", wire)
	}
}

func TestAgentSourceReadRechecksSponsorProjectAccess(t *testing.T) {
	o, path := taskOrg(t, "view")
	o.serverMode(t, spaceRunner(0, nil))
	var ws api.Workstream
	o.do(t, "santosh", "GET", path, -1, nil, 200, &ws)
	scope := factory.AgentReadScope{FileIDs: []string{}, RepositoryIDs: []string{}, CollectionIDs: []string{factory.OrgLibraryCollection}}
	o.do(t, "santosh", "PUT", path+"/agent-read-scope", ws.Rev, map[string]any{"scope": scope}, 200, nil)
	d := &agentDoor{h: o.h, id: ws.ID, asker: "abir"}
	ctx := context.Background()
	if _, err := (libraryDoor{d}).Library(ctx, "", "", 0); err != nil {
		t.Fatal(err)
	}
	shares := []factory.Share{}
	o.do(t, "santosh", "PUT", path+"/shares", -1, api.WorkstreamSharesPut{Shares: &shares}, 200, nil)
	if _, err := (libraryDoor{d}).Library(ctx, "", "", 0); err == nil {
		t.Fatal("revoked sponsor can still read the Library through the project agent")
	}
}
