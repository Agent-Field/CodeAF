package serve

import (
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/Agent-Field/codeaf/internal/cell"
	"github.com/Agent-Field/codeaf/internal/factory/acl"
	"github.com/Agent-Field/codeaf/internal/factory/api"
)

// grantsOf is the ids of subject's stored grants on a workstream.
func grantsOf(t *testing.T, o *wsOrg, ws string, subject acl.Subject) []string {
	t.Helper()
	all, err := o.st.GrantsOn(ItemWorkstream, ws)
	if err != nil {
		t.Fatal(err)
	}
	out := []string{}
	for _, g := range all {
		if g.Subject == subject {
			out = append(out, g.ID)
		}
	}
	slices.Sort(out)
	return out
}

// A SUBJECT HOLDING MORE THAN A HUNDRED GRANTS IS TAKEN OFF IN ONE BATCH
// (review round 6, D5): Abir holds 101 live grants on Launch. One batch that
// removes all 101, held to exactly those 101, lands, and he holds none after.
// Each id it names must be its own live grant on the item: one named twice is
// 422, one gone is 412, and neither writes anything.
func TestAccessBatchRemovesASubjectsHundredAndOneGrants(t *testing.T) {
	o := newWSOrg(t)
	ws := o.create(t, "santosh", api.WorkstreamNew{Name: "Launch"})
	grants := accessWorkstreamPath(ws.ID) + "/grants"
	abir := acl.Subject{Kind: "person", ID: "abir"}
	var ids []string
	for i := range 102 {
		var g acl.Grant
		o.do(t, "santosh", "POST", grants, -1, personGrant("abir", []string{"view", "comment"}[i%2]), 201, &g)
		ids = append(ids, g.ID)
	}
	slices.Sort(ids)
	// One of them is taken away first; Abir holds 101.
	gone, live := ids[0], ids[1:]
	o.do(t, "santosh", "DELETE", grants+"/"+gone, -1, nil, 204, nil)
	var listed api.ResourceGrants
	o.do(t, "santosh", "GET", grants, -1, nil, 200, &listed)
	if n := len(slices.DeleteFunc(listed.Grants, func(g api.GrantTuple) bool { return g.Subject != abir })); n != len(live) {
		t.Fatalf("Abir is listed with %d grants, want %d", n, len(live))
	}

	refused := func(what string, batch api.GrantBatch, status int) {
		t.Helper()
		if w := o.raw(t, "santosh", "POST", grants+"/batch", batch); w.Code != status {
			t.Fatalf("%s: %d %s, want %d", what, w.Code, w.Body, status)
		}
		if got := grantsOf(t, o, ws.ID, abir); !slices.Equal(got, live) {
			t.Fatalf("%s: Abir holds %d grants, want the %d he had", what, len(got), len(live))
		}
	}
	twice := append(slices.Clone(live), live[7])
	refused("a removal named twice", api.GrantBatch{Remove: twice}, http.StatusUnprocessableEntity)
	refused("an expected grant named twice", api.GrantBatch{Expect: []api.GrantExpect{{Subject: abir, Grants: twice, Exact: true}}, Remove: live},
		http.StatusUnprocessableEntity)
	refused("a gone grant among the removals", api.GrantBatch{Remove: ids}, http.StatusPreconditionFailed)
	refused("a gone grant among those expected exactly", api.GrantBatch{Expect: []api.GrantExpect{{Subject: abir, Grants: ids, Exact: true}}, Remove: live},
		http.StatusPreconditionFailed)
	refused("a gone grant among those expected", api.GrantBatch{Expect: []api.GrantExpect{{Subject: abir, Grants: ids}}, Remove: live},
		http.StatusPreconditionFailed)
	// What names new rows or subjects stays at a hundred.
	many := make([]api.GrantExpect, 101)
	for i := range many {
		many[i] = api.GrantExpect{Subject: abir}
	}
	refused("101 expectations", api.GrantBatch{Expect: many}, http.StatusUnprocessableEntity)
	adds := make([]api.GrantNew, 101)
	for i := range adds {
		adds[i] = personGrant("mia", "view")
	}
	refused("101 adds", api.GrantBatch{Add: adds}, http.StatusUnprocessableEntity)

	var done api.GrantBatchDone
	o.do(t, "santosh", "POST", grants+"/batch", -1, api.GrantBatch{Expect: []api.GrantExpect{{Subject: abir, Grants: live, Exact: true}}, Remove: live}, 200, &done)
	if got := slices.Sorted(slices.Values(done.Removed)); !slices.Equal(got, live) {
		t.Fatalf("the batch answered %d removed, want all %d", len(done.Removed), len(live))
	}
	if got := grantsOf(t, o, ws.ID, abir); len(got) != 0 {
		t.Fatalf("Abir still holds %d grants", len(got))
	}

	var features api.Features
	o.do(t, "santosh", "GET", "/v1/features", -1, nil, 200, &features)
	for _, word := range []string{api.FeatureOrgAccessBatchLarge, api.FeatureOrgSharesExpect} {
		if !slices.Contains(features.Features, word) {
			t.Fatalf("features lack %s: %v", word, features.Features)
		}
	}
}

// THE LARGEST BATCH THE ENGINE RELAYS FITS THE BODY THE ROUTE READS, with room
// to spare: api.AccessBatchRowsMost removals with an exact expectation naming
// the same grants, a hundred expectations, a hundred adds with full notes and
// a hundred shares is under half of the 1 MiB every JSON route reads, and the
// route reads it to the end (it answers for the grants, not for the size).
func TestAccessBatchBodyHoldsTheLargestRelayedBatch(t *testing.T) {
	o := newWSOrg(t)
	ws := o.create(t, "santosh", api.WorkstreamNew{Name: "Launch"})
	ids := make([]string, api.AccessBatchRowsMost)
	for i := range ids {
		id, err := cell.NewID(o.h.clock())
		if err != nil {
			t.Fatal(err)
		}
		ids[i] = "g_" + id
	}
	handle := strings.Repeat("a", 39)
	batch := api.GrantBatch{Remove: ids, Expect: []api.GrantExpect{{Subject: acl.Subject{Kind: "person", ID: handle}, Grants: ids, Exact: true}}}
	for len(batch.Expect) < api.AccessBatchMost {
		batch.Expect = append(batch.Expect, api.GrantExpect{Subject: acl.Subject{Kind: "team", ID: strings.Repeat("t", 128)}, Exact: true})
	}
	for range api.AccessBatchMost {
		g := personGrant(handle, "comment")
		g.Note = strings.Repeat("n", 500)
		batch.Add = append(batch.Add, g)
		batch.Shares = append(batch.Shares, api.ShareSet{Kind: "team", ID: strings.Repeat("t", 128), Role: "comment"})
	}
	raw, err := json.Marshal(batch)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("the largest relayed batch is %d bytes", len(raw))
	if len(raw) >= (1<<20)/2 {
		t.Fatalf("the largest relayed batch is %d bytes, more than half the 1 MiB the route reads", len(raw))
	}
	w := o.raw(t, "santosh", "POST", accessWorkstreamPath(ws.ID)+"/grants/batch", batch)
	if w.Code == http.StatusRequestEntityTooLarge || w.Code != http.StatusUnprocessableEntity && w.Code != http.StatusPreconditionFailed {
		t.Fatalf("the largest relayed batch answered %d %s, want it read and judged on its grants", w.Code, w.Body)
	}
}
