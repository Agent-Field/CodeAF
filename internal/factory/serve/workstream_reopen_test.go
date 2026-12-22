package serve

import (
	"net/http"
	"slices"
	"testing"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/acl"
	"github.com/Agent-Field/codeaf/internal/factory/api"
	"github.com/Agent-Field/codeaf/internal/factory/record"
)

// REOPENING PUTS BACK THE STAGE A PROJECT HAD WHEN IT WAS MARKED DONE
// (api.FeatureOrgWorkstreamReopen). Marking done again keeps the first stage;
// a reopen of one that is not done answers it as it is and counts nothing;
// one marked done before the stage was kept goes back to building; an
// archived one is brought back first; and the server lists the word.
func TestReopeningAProjectPutsBackItsStage(t *testing.T) {
	o := newWSOrg(t)
	ws := o.create(t, "santosh", api.WorkstreamNew{Name: "Pantry"})
	path := "/v1/workstreams/" + ws.ID
	stage := func(s string) *string { return &s }
	var got api.Workstream
	o.do(t, "santosh", http.MethodPatch, path, ws.Rev, api.WorkstreamPatch{Stage: stage(api.WorkstreamOngoing)}, 200, &got)
	o.do(t, "santosh", http.MethodPatch, path, got.Rev, api.WorkstreamPatch{Stage: stage(api.WorkstreamDone)}, 200, &got)
	o.do(t, "santosh", http.MethodPatch, path, got.Rev, api.WorkstreamPatch{Stage: stage(api.WorkstreamDone)}, 200, &got)
	if got.Stage != api.WorkstreamDone {
		t.Fatalf("not done: %q", got.Stage)
	}
	o.do(t, "santosh", http.MethodPost, path+"/reopen", -1, nil, 200, &got)
	if got.Stage != api.WorkstreamOngoing {
		t.Fatalf("reopened to %q, want the ongoing it had", got.Stage)
	}
	rev := got.Rev
	o.do(t, "santosh", http.MethodPost, path+"/reopen", -1, nil, 200, &got)
	if got.Stage != api.WorkstreamOngoing || got.Rev != rev {
		t.Fatalf("a reopen of an open project changed it: %q rev %d, want rev %d", got.Stage, got.Rev, rev)
	}
	var activity struct {
		Events []record.Event `json:"events"`
	}
	o.do(t, "santosh", http.MethodGet, path+"/activity", -1, nil, 200, &activity)
	if !slices.ContainsFunc(activity.Events, func(e record.Event) bool { return e.Verb == "reopened workstream" }) {
		t.Fatalf("the reopen is not on the record: %+v", activity.Events)
	}

	// Marked done before the stage was kept: building.
	if _, err := o.st.EditWorkstreams(func(all factory.OrgWorkstreams) ([]string, error) {
		cur := all[ws.ID]
		cur.Stage, cur.DoneFrom = api.WorkstreamDone, ""
		all[ws.ID] = cur
		return []string{ws.ID}, nil
	}); err != nil {
		t.Fatal(err)
	}
	o.do(t, "santosh", http.MethodPost, path+"/reopen", -1, nil, 200, &got)
	if got.Stage != api.WorkstreamBuilding {
		t.Fatalf("an older done reopened to %q, want building", got.Stage)
	}

	// Archived and done: bring it back first.
	o.do(t, "santosh", http.MethodPatch, path, got.Rev, api.WorkstreamPatch{Stage: stage(api.WorkstreamDone)}, 200, &got)
	o.do(t, "santosh", http.MethodDelete, path, -1, nil, 204, nil)
	o.do(t, "santosh", http.MethodPost, path+"/reopen", -1, nil, 409, nil)
	o.do(t, "santosh", http.MethodPost, path+"/unarchive", -1, nil, 200, &got)
	o.do(t, "santosh", http.MethodPost, path+"/reopen", -1, nil, 200, &got)
	if got.Stage != api.WorkstreamBuilding {
		t.Fatalf("reopened after bringing back to %q", got.Stage)
	}
	o.do(t, "santosh", http.MethodPost, "/v1/workstreams/ws_nothing/reopen", -1, nil, 404, nil)

	var features api.Features
	o.do(t, "santosh", http.MethodGet, "/v1/features", -1, nil, 200, &features)
	if !slices.Contains(features.Features, api.FeatureOrgWorkstreamReopen) {
		t.Fatalf("features lack %s: %v", api.FeatureOrgWorkstreamReopen, features.Features)
	}
}

// ONLY WHOEVER MAY MARK A PROJECT DONE MAY REOPEN IT: the same check as a
// PATCH of its stage. Edit marks it done and reopens it; comment and view do
// neither; a role with manage but not edit does neither; the owner does both.
func TestReopenTakesWhoeverMayMarkItDone(t *testing.T) {
	o := newWSOrg(t)
	o.setAccessPolicy(t, func(p *acl.Policy) {
		p.Roles = append(p.Roles, acl.Role{Name: "keeper", Verbs: []string{acl.VerbView, acl.VerbManage}})
	})
	ws := o.create(t, "santosh", api.WorkstreamNew{Name: "Pantry"})
	path := "/v1/workstreams/" + ws.ID
	done := api.WorkstreamDone
	rev := func() int {
		t.Helper()
		var got api.Workstream
		o.do(t, "santosh", http.MethodGet, path, -1, nil, 200, &got)
		return got.Rev
	}
	stageOf := func() string {
		t.Helper()
		var got api.Workstream
		o.do(t, "santosh", http.MethodGet, path, -1, nil, 200, &got)
		return got.Stage
	}
	share := func(role string) {
		t.Helper()
		o.do(t, "santosh", http.MethodPut, path+"/shares", -1, sharesPut(factory.Share{Kind: "person", ID: "abir", Role: role}), 200, nil)
	}

	share("edit")
	o.do(t, "abir", http.MethodPatch, path, rev(), api.WorkstreamPatch{Stage: &done}, 200, nil)
	o.do(t, "abir", http.MethodPost, path+"/reopen", -1, nil, 200, nil)
	if stageOf() != api.WorkstreamShaping {
		t.Fatalf("edit's reopen left %q, want the shaping it had", stageOf())
	}

	for _, role := range []string{"comment", "view"} {
		share(role)
		o.do(t, "abir", http.MethodPatch, path, rev(), api.WorkstreamPatch{Stage: &done}, 403, nil)
		o.do(t, "santosh", http.MethodPatch, path, rev(), api.WorkstreamPatch{Stage: &done}, 200, nil)
		o.do(t, "abir", http.MethodPost, path+"/reopen", -1, nil, 403, nil)
		if stageOf() != api.WorkstreamDone {
			t.Fatalf("%s reopened it", role)
		}
		o.do(t, "santosh", http.MethodPost, path+"/reopen", -1, nil, 200, nil)
	}

	none := []factory.Share{}
	o.do(t, "santosh", http.MethodPut, path+"/shares", -1, api.WorkstreamSharesPut{Shares: &none}, 200, nil)
	o.do(t, "santosh", http.MethodPost, accessWorkstreamPath(ws.ID)+"/grants", -1, personGrant("abir", "keeper"), 201, nil)
	o.do(t, "abir", http.MethodPatch, path, rev(), api.WorkstreamPatch{Stage: &done}, 403, nil)
	o.do(t, "santosh", http.MethodPatch, path, rev(), api.WorkstreamPatch{Stage: &done}, 200, nil)
	o.do(t, "abir", http.MethodPost, path+"/reopen", -1, nil, 403, nil)
	o.do(t, "santosh", http.MethodPost, path+"/reopen", -1, nil, 200, nil)
	if stageOf() != api.WorkstreamShaping {
		t.Fatalf("the owner's reopen left %q", stageOf())
	}
	// Someone it is not shared with is told it does not exist.
	o.do(t, "mia", http.MethodPost, path+"/reopen", -1, nil, 404, nil)
}
