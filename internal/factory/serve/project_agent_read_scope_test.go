package serve

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/Agent-Field/codeaf/internal/factory/api"
)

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
