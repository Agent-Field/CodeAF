package serve

import (
	"context"
	"net/http"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/acl"
	"github.com/Agent-Field/codeaf/internal/factory/api"
	"github.com/Agent-Field/codeaf/internal/factory/live"
	"github.com/Agent-Field/codeaf/internal/factory/store"
)

// heard counts the live events and the records the server has kept so far,
// so a refused save can be shown to have said nothing and recorded nothing.
func heard(t *testing.T, o *wsOrg) (events, records int) {
	t.Helper()
	all, _, err := live.Read(o.st.Root())
	if err != nil {
		t.Fatal(err)
	}
	kept, err := o.h.config.Record.Since(context.Background(), time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	return len(all), len(kept)
}

// storedWorkstream is the workstream's document as the store keeps it.
func storedWorkstream(t *testing.T, o *wsOrg, id string) factory.OrgWorkstream {
	t.Helper()
	all, err := o.st.Workstreams()
	if err != nil {
		t.Fatal(err)
	}
	ws, ok := all[id]
	if !ok {
		t.Fatalf("workstream %s is gone", id)
	}
	return ws
}

// temporaryGrant is a grant that ends in a week, as the Share sheet gives one
// to replace a legacy share for a while.
func temporaryGrant(o *wsOrg, handle, role string) api.GrantNew {
	g := personGrant(handle, role)
	end := o.h.clock().Add(7 * 24 * time.Hour)
	g.ExpiresAt = &end
	return g
}

// A PROJECT HAND-OVER IS HELD TO THE GRANT THAT REPLACED A LEGACY SHARE
// (review round 6, D3): Santosh hands Launch to Mia, and the same save takes
// away Abir's older edit share because a temporary grant replaced it. Another
// editor revokes that grant after it was given and before the hand-over's
// final write. The write expects the grant, so it is refused (412) and
// nothing of it lands: the owner, Abir's share, private, the linked project,
// the events and the records are all as they were. With the grant standing,
// it lands.
func TestAProjectHandOverIsHeldToTheReplacementGrant(t *testing.T) {
	o := newWSOrg(t)
	ws := o.create(t, "santosh", api.WorkstreamNew{Name: "Launch"})
	linked := o.create(t, "santosh", api.WorkstreamNew{Name: "Pricing"})
	o.do(t, "santosh", "PATCH", "/v1/workstreams/"+ws.ID, ws.Rev, map[string]any{"links": []string{linked.ID}}, 200, nil)
	abirShare := []factory.Share{{Kind: "person", ID: "abir", Role: "edit"}}
	o.do(t, "santosh", "PUT", "/v1/workstreams/"+ws.ID+"/shares", -1, api.WorkstreamSharesPut{Shares: &abirShare}, 200, nil)
	grants := accessWorkstreamPath(ws.ID) + "/grants"
	var replacement acl.Grant
	o.do(t, "santosh", "POST", grants, -1, temporaryGrant(o, "abir", "comment"), 201, &replacement)
	// The replacement is taken away after it was given, as another editor would.
	o.do(t, "santosh", "DELETE", grants+"/"+replacement.ID, -1, nil, 204, nil)

	abir := acl.Subject{Kind: "person", ID: "abir"}
	design := []factory.Share{{Kind: "team", ID: "tm_design", Role: "view"}}
	handOver := func(expect []api.GrantExpect) api.WorkstreamSharesPut {
		rev := storedWorkstream(t, o, ws.ID).Rev
		return api.WorkstreamSharesPut{Shares: &design, Owner: &api.WorkstreamOwner{Kind: "person", ID: "mia"}, Rev: &rev,
			IncludeLinked: true, Expect: expect}
	}
	wasWS, wasLinked := storedWorkstream(t, o, ws.ID), storedWorkstream(t, o, linked.ID)
	events, records := heard(t, o)
	unchanged := func(what string) {
		t.Helper()
		if got := storedWorkstream(t, o, ws.ID); !reflect.DeepEqual(got, wasWS) {
			t.Fatalf("%s: the project changed: owner %+v shares %+v private %v rev %d, was owner %+v shares %+v private %v rev %d",
				what, got.Owner, got.Shares, got.Private, got.Rev, wasWS.Owner, wasWS.Shares, wasWS.Private, wasWS.Rev)
		}
		if got := storedWorkstream(t, o, linked.ID); !reflect.DeepEqual(got, wasLinked) {
			t.Fatalf("%s: the linked project changed: shares %+v rev %d", what, got.Shares, got.Rev)
		}
		if e, r := heard(t, o); e != events || r != records {
			t.Fatalf("%s: a refused save said or recorded something: %d events (was %d), %d records (was %d)", what, e, events, r, records)
		}
	}
	refused := func(what string, body api.WorkstreamSharesPut, status int) {
		t.Helper()
		w := o.raw(t, "santosh", "PUT", "/v1/workstreams/"+ws.ID+"/shares", body)
		if w.Code != status {
			t.Fatalf("%s: %d %s, want %d", what, w.Code, w.Body, status)
		}
		if status == http.StatusPreconditionFailed && !strings.Contains(w.Body.String(), store.ErrAccessChanged.Error()) {
			t.Fatalf("%s: words %s", what, w.Body)
		}
		unchanged(what)
	}

	refused("expecting the revoked replacement", handOver([]api.GrantExpect{{Subject: abir, Grants: []string{replacement.ID}}}), http.StatusPreconditionFailed)
	refused("expecting exactly the revoked replacement", handOver([]api.GrantExpect{{Subject: abir, Grants: []string{replacement.ID}, Exact: true}}), http.StatusPreconditionFailed)
	private := true
	refused("making it private, held to the revoked replacement", api.WorkstreamSharesPut{Private: &private,
		Expect: []api.GrantExpect{{Subject: abir, Grants: []string{replacement.ID}}}}, http.StatusPreconditionFailed)
	// The route sets the shares itself: a share is not expected here.
	refused("a share expected on the shares route", handOver([]api.GrantExpect{{Subject: abir, Grants: []string{replacement.ID}, Share: shareTo("edit")}}),
		http.StatusUnprocessableEntity)
	refused("a grant named twice", handOver([]api.GrantExpect{{Subject: abir, Grants: []string{replacement.ID, replacement.ID}}}), http.StatusUnprocessableEntity)

	// With the replacement standing, the hand-over lands whole.
	o.do(t, "santosh", "POST", grants, -1, temporaryGrant(o, "abir", "comment"), 201, &replacement)
	var shared api.WorkstreamShared
	o.do(t, "santosh", "PUT", "/v1/workstreams/"+ws.ID+"/shares", -1, handOver([]api.GrantExpect{{Subject: abir, Grants: []string{replacement.ID}, Exact: true}}), 200, &shared)
	got := storedWorkstream(t, o, ws.ID)
	if got.Owner != (factory.WorkstreamOwner{Kind: "person", ID: "mia"}) || !slices.Equal(got.Shares, design) {
		t.Fatalf("after the hand-over: owner %+v shares %+v", got.Owner, got.Shares)
	}
	if !slices.Equal(shared.AlsoShared, []string{linked.ID}) {
		t.Fatalf("also shared %v, want the linked project", shared.AlsoShared)
	}
	if g, err := o.st.GrantsOn(ItemWorkstream, ws.ID); err != nil || len(g) != 1 || g[0].ID != replacement.ID {
		t.Fatalf("the replacement moved: %+v %v", g, err)
	}
	if e, _ := heard(t, o); e == events {
		t.Fatal("the hand-over said nothing")
	}
}

// WITHOUT EXPECT THE SHARES ROUTE IS AS IT WAS: the same hand-over, sent by a
// client that holds it to nothing, lands whatever happened to the grant.
func TestASharesSaveWithoutExpectIsAsBefore(t *testing.T) {
	o := newWSOrg(t)
	ws := o.create(t, "santosh", api.WorkstreamNew{Name: "Launch"})
	abirShare := []factory.Share{{Kind: "person", ID: "abir", Role: "edit"}}
	o.do(t, "santosh", "PUT", "/v1/workstreams/"+ws.ID+"/shares", -1, api.WorkstreamSharesPut{Shares: &abirShare}, 200, nil)
	grants := accessWorkstreamPath(ws.ID) + "/grants"
	var replacement acl.Grant
	o.do(t, "santosh", "POST", grants, -1, temporaryGrant(o, "abir", "comment"), 201, &replacement)
	o.do(t, "santosh", "DELETE", grants+"/"+replacement.ID, -1, nil, 204, nil)
	rev := storedWorkstream(t, o, ws.ID).Rev
	none := []factory.Share{}
	o.do(t, "santosh", "PUT", "/v1/workstreams/"+ws.ID+"/shares", -1,
		api.WorkstreamSharesPut{Shares: &none, Owner: &api.WorkstreamOwner{Kind: "person", ID: "mia"}, Rev: &rev}, 200, nil)
	if got := storedWorkstream(t, o, ws.ID); got.Owner.ID != "mia" || len(got.Shares) != 0 {
		t.Fatalf("owner %+v shares %+v", got.Owner, got.Shares)
	}
}

// A CANVAS HAND-OVER IS HELD THE SAME WAY (review round 6, D3): the canvas
// shares route saves its owner, shares and private in the transaction that
// checks the replacement grant on the canvas still stands.
func TestACanvasHandOverIsHeldToTheReplacementGrant(t *testing.T) {
	o := canvasOrg(t)
	var cv map[string]any
	o.do(t, "santosh", "POST", "/v1/canvases", -1, api.CanvasNew{Title: "Launch board", Shares: []factory.Share{{Kind: "person", ID: "abir", Role: "edit"}}}, 201, &cv)
	id := cv["id"].(string)
	grants := "/v1/resources/canvas/" + id + "/grants"
	var replacement acl.Grant
	o.do(t, "santosh", "POST", grants, -1, temporaryGrant(o, "abir", "comment"), 201, &replacement)
	o.do(t, "santosh", "DELETE", grants+"/"+replacement.ID, -1, nil, 204, nil)

	stored := func() factory.OrgCanvas {
		t.Helper()
		c, ok, err := o.st.Canvas(id)
		if err != nil || !ok {
			t.Fatalf("canvas: %v %v", ok, err)
		}
		return c
	}
	abir := acl.Subject{Kind: "person", ID: "abir"}
	mia := &api.WorkstreamOwner{Kind: "person", ID: "mia"}
	handOver := func(expect []api.GrantExpect) api.CanvasSharesPut {
		return api.CanvasSharesPut{Shares: []factory.Share{}, Owner: mia, Expect: expect}
	}
	was := stored()
	events, records := heard(t, o)
	refused := func(what string, body api.CanvasSharesPut, status int) {
		t.Helper()
		w := o.raw(t, "santosh", "PUT", "/v1/canvases/"+id+"/shares", body)
		if w.Code != status {
			t.Fatalf("%s: %d %s, want %d", what, w.Code, w.Body, status)
		}
		if status == http.StatusPreconditionFailed && !strings.Contains(w.Body.String(), store.ErrAccessChanged.Error()) {
			t.Fatalf("%s: words %s", what, w.Body)
		}
		if got := stored(); !reflect.DeepEqual(got, was) {
			t.Fatalf("%s: the canvas changed: owner %+v shares %+v private %v, was owner %+v shares %+v private %v",
				what, got.Owner, got.Shares, got.Private, was.Owner, was.Shares, was.Private)
		}
		if e, r := heard(t, o); e != events || r != records {
			t.Fatalf("%s: a refused save said or recorded something: %d events (was %d), %d records (was %d)", what, e, events, r, records)
		}
	}
	refused("expecting the revoked replacement", handOver([]api.GrantExpect{{Subject: abir, Grants: []string{replacement.ID}}}), http.StatusPreconditionFailed)
	refused("expecting exactly the revoked replacement", handOver([]api.GrantExpect{{Subject: abir, Grants: []string{replacement.ID}, Exact: true}}), http.StatusPreconditionFailed)
	private := true
	refused("making it private, held to the revoked replacement", api.CanvasSharesPut{Shares: []factory.Share{}, Private: &private,
		Expect: []api.GrantExpect{{Subject: abir, Grants: []string{replacement.ID}}}}, http.StatusPreconditionFailed)
	refused("a share expected on the shares route", handOver([]api.GrantExpect{{Subject: abir, Grants: []string{replacement.ID}, Share: shareTo("edit")}}),
		http.StatusUnprocessableEntity)

	o.do(t, "santosh", "POST", grants, -1, temporaryGrant(o, "abir", "comment"), 201, &replacement)
	// Santosh gives it away and keeps nothing: the route answers 204.
	w := o.raw(t, "santosh", "PUT", "/v1/canvases/"+id+"/shares", handOver([]api.GrantExpect{{Subject: abir, Grants: []string{replacement.ID}, Exact: true}}))
	if w.Code != http.StatusOK && w.Code != http.StatusNoContent {
		t.Fatalf("with the replacement standing: %d %s", w.Code, w.Body)
	}
	if got := stored(); got.Owner != (factory.WorkstreamOwner{Kind: "person", ID: "mia"}) || len(got.Shares) != 0 {
		t.Fatalf("after the hand-over: owner %+v shares %+v", got.Owner, got.Shares)
	}
	if g, err := o.st.GrantsOn(ItemCanvas, id); err != nil || len(g) != 1 || g[0].ID != replacement.ID {
		t.Fatalf("the replacement moved: %+v %v", g, err)
	}

	// Without expect the canvas route is as it was.
	var other map[string]any
	o.do(t, "santosh", "POST", "/v1/canvases", -1, api.CanvasNew{Title: "Plain", Shares: []factory.Share{{Kind: "person", ID: "abir", Role: "edit"}}}, 201, &other)
	o.do(t, "santosh", "PUT", "/v1/canvases/"+other["id"].(string)+"/shares", -1, api.CanvasSharesPut{Shares: []factory.Share{}}, 200, nil)
}
