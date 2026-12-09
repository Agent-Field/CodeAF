package serve

import (
	"net/http"
	"testing"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/acl"
	"github.com/Agent-Field/codeaf/internal/factory/api"
)

// A NEW NAME TAKES MANAGE (api.FeatureOrgRenameManage). Edit changes the
// purpose and the look but not the name; the same name sent back with the
// purpose is no rename; full access renames; and a role with manage but not
// edit renames and changes nothing else.
func TestRenamingAProjectTakesManage(t *testing.T) {
	o := newWSOrg(t)
	o.setAccessPolicy(t, func(p *acl.Policy) {
		p.Roles = append(p.Roles, acl.Role{Name: "namer", Verbs: []string{acl.VerbView, acl.VerbManage}})
	})
	ws := o.create(t, "santosh", api.WorkstreamNew{Name: "Pantry"})
	path := "/v1/workstreams/" + ws.ID
	rev := func() int {
		t.Helper()
		var got api.Workstream
		o.do(t, "santosh", http.MethodGet, path, -1, nil, 200, &got)
		return got.Rev
	}
	share := func(role string) {
		t.Helper()
		o.do(t, "santosh", http.MethodPut, path+"/shares", -1, sharesPut(factory.Share{Kind: "person", ID: "abir", Role: role}), 200, nil)
	}
	words := func(s string) *string { return &s }
	glyph := "flag"

	share("edit")
	o.do(t, "abir", http.MethodPatch, path, rev(), api.WorkstreamPatch{Name: words("Larder")}, 403, nil)
	o.do(t, "abir", http.MethodPatch, path, rev(), api.WorkstreamPatch{Name: words("Larder"), Purpose: words("Feed the team")}, 403, nil)
	var got api.Workstream
	o.do(t, "abir", http.MethodPatch, path, rev(), api.WorkstreamPatch{Purpose: words("Feed the team")}, 200, &got)
	if got.Purpose != "Feed the team" || got.Name != "Pantry" {
		t.Fatalf("edit's purpose: %+v", got.WorkstreamSummary)
	}
	o.do(t, "abir", http.MethodPatch, path, rev(), api.WorkstreamPatch{Name: words(" Pantry "), Purpose: words("Feed everyone")}, 200, nil)
	o.do(t, "abir", http.MethodPatch, path, rev(), map[string]any{"appearance": map[string]*string{"glyph": &glyph}}, 200, nil)

	share("comment")
	o.do(t, "abir", http.MethodPatch, path, rev(), api.WorkstreamPatch{Name: words("Larder")}, 403, nil)

	share("full")
	got = api.Workstream{}
	o.do(t, "abir", http.MethodPatch, path, rev(), api.WorkstreamPatch{Name: words("Larder")}, 200, &got)
	if got.Name != "Larder" {
		t.Fatalf("full access did not rename: %q", got.Name)
	}

	none := []factory.Share{}
	o.do(t, "santosh", http.MethodPut, path+"/shares", -1, api.WorkstreamSharesPut{Shares: &none}, 200, nil)
	o.do(t, "santosh", http.MethodPost, accessWorkstreamPath(ws.ID)+"/grants", -1, personGrant("abir", "namer"), 201, nil)
	got = api.Workstream{}
	o.do(t, "abir", http.MethodPatch, path, rev(), api.WorkstreamPatch{Name: words("Stores")}, 200, &got)
	if got.Name != "Stores" {
		t.Fatalf("manage without edit did not rename: %q", got.Name)
	}
	o.do(t, "abir", http.MethodPatch, path, rev(), api.WorkstreamPatch{Name: words("Cellar"), Purpose: words("x")}, 403, nil)
	o.do(t, "abir", http.MethodPatch, path, rev(), api.WorkstreamPatch{Purpose: words("x")}, 403, nil)

	// The owner renames, as ever.
	o.do(t, "santosh", http.MethodPatch, path, rev(), api.WorkstreamPatch{Name: words("Pantry")}, 200, nil)
}
