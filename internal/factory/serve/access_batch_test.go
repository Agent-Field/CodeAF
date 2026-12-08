package serve

import (
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/acl"
	"github.com/Agent-Field/codeaf/internal/factory/api"
	"github.com/Agent-Field/codeaf/internal/factory/record"
	"github.com/Agent-Field/codeaf/internal/factory/store"
)

// heldOn lists a workstream's shares and stored grants as words, sorted: who,
// how, which role.
func heldOn(t *testing.T, o *wsOrg, id string) []string {
	t.Helper()
	var listed api.ResourceGrants
	o.do(t, "santosh", "GET", accessWorkstreamPath(id)+"/grants", -1, nil, 200, &listed)
	out := []string{}
	for _, g := range listed.Grants {
		if g.Source == "owner" {
			continue
		}
		out = append(out, g.Source+" "+g.Subject.Kind+":"+g.Subject.ID+"="+g.Role)
	}
	slices.Sort(out)
	return out
}

func shareTo(role string) *string { return &role }

// ONE BATCH, ONE TRANSACTION: a grant added, another removed and a share set
// land together, and the answer names the grant it stored.
func TestAccessBatchWritesItsGrantsAndSharesTogether(t *testing.T) {
	o := newWSOrg(t)
	ws := o.create(t, "santosh", api.WorkstreamNew{Name: "Launch"})
	grants := accessWorkstreamPath(ws.ID) + "/grants"
	var mia acl.Grant
	o.do(t, "santosh", "POST", grants, -1, personGrant("mia", "view"), 201, &mia)

	var done api.GrantBatchDone
	o.do(t, "santosh", "POST", grants+"/batch", -1, api.GrantBatch{
		Expect: []api.GrantExpect{{Subject: acl.Subject{Kind: "person", ID: "mia"}, Grants: []string{mia.ID}, Share: shareTo("")}},
		Add:    []api.GrantNew{personGrant("abir", "comment")},
		Remove: []string{mia.ID},
		Shares: []api.ShareSet{{Kind: "person", ID: "mia", Role: "edit"}},
	}, 200, &done)
	if len(done.Added) != 1 || done.Added[0].ID == "" || done.Added[0].Subject.ID != "abir" || !slices.Equal(done.Removed, []string{mia.ID}) {
		t.Fatalf("answer = %+v", done)
	}
	if got, want := heldOn(t, o, ws.ID), []string{"grant person:abir=comment", "share person:mia=edit"}; !slices.Equal(got, want) {
		t.Fatalf("held = %v, want %v", got, want)
	}
	var features api.Features
	o.do(t, "santosh", "GET", "/v1/features", -1, nil, 200, &features)
	for _, word := range []string{api.FeatureOrgAccessBatch, api.FeatureOrgAccessExact} {
		if !slices.Contains(features.Features, word) {
			t.Fatalf("features lack %s: %v", word, features.Features)
		}
	}
}

// AN UNDO IS HELD TO WHAT IT WAS WORKED OUT FROM WHERE IT IS WRITTEN: Abir's
// share was lowered to a grant; the Undo puts the share back and removes the
// grant, expecting the grant still there. Another admin revokes that grant
// between the Undo's read and its write: the batch is refused and nothing of
// it lands, so no older access comes back.
func TestAccessBatchRefusesAnUndoWhoseReplacementWasRevoked(t *testing.T) {
	o := newWSOrg(t)
	ws := o.create(t, "santosh", api.WorkstreamNew{Name: "Launch"})
	grants := accessWorkstreamPath(ws.ID) + "/grants"
	var lowered acl.Grant
	o.do(t, "santosh", "POST", grants, -1, personGrant("abir", "comment"), 201, &lowered)
	// The Undo was worked out here; then the replacement is revoked.
	o.do(t, "santosh", "DELETE", grants+"/"+lowered.ID, -1, nil, 204, nil)
	undo := api.GrantBatch{
		Expect: []api.GrantExpect{{Subject: acl.Subject{Kind: "person", ID: "abir"}, Grants: []string{lowered.ID}, Share: shareTo("")}},
		Remove: []string{lowered.ID},
		Shares: []api.ShareSet{{Kind: "person", ID: "abir", Role: "edit"}},
	}
	w := o.raw(t, "santosh", "POST", grants+"/batch", undo)
	if w.Code != 412 {
		t.Fatalf("revoked replacement: %d %s, want 412", w.Code, w.Body)
	}
	// The same with grants to put back and nothing to remove: refused on the expectation alone.
	undo.Remove, undo.Shares = nil, nil
	undo.Add = []api.GrantNew{personGrant("abir", "edit"), personGrant("abir", "full")}
	if w := o.raw(t, "santosh", "POST", grants+"/batch", undo); w.Code != 412 {
		t.Fatalf("revoked replacement, grants to put back: %d %s, want 412", w.Code, w.Body)
	}
	if got := heldOn(t, o, ws.ID); len(got) != 0 {
		t.Fatalf("a refused batch left %v", got)
	}
}

// A share expectation is the subject's share as it stands inside the save: one
// someone changed since is refused.
func TestAccessBatchRefusesWhenAShareIsNotWhatItExpects(t *testing.T) {
	o := newWSOrg(t)
	ws := o.create(t, "santosh", api.WorkstreamNew{Name: "Launch"})
	grants := accessWorkstreamPath(ws.ID) + "/grants"
	shares := []factory.Share{{Kind: "person", ID: "abir", Role: "view"}}
	o.do(t, "santosh", "PUT", "/v1/workstreams/"+ws.ID+"/shares", -1, api.WorkstreamSharesPut{Shares: &shares}, 200, nil)
	batch := api.GrantBatch{
		Expect: []api.GrantExpect{{Subject: acl.Subject{Kind: "person", ID: "abir"}, Share: shareTo("edit")}},
		Add:    []api.GrantNew{personGrant("abir", "comment")},
	}
	if w := o.raw(t, "santosh", "POST", grants+"/batch", batch); w.Code != 412 {
		t.Fatalf("share expected edit, held view: %d %s", w.Code, w.Body)
	}
	if got, want := heldOn(t, o, ws.ID), []string{"share person:abir=view"}; !slices.Equal(got, want) {
		t.Fatalf("held = %v, want %v", got, want)
	}
	batch.Expect[0].Share = shareTo("view")
	o.do(t, "santosh", "POST", grants+"/batch", -1, batch, 200, nil)
}

// Each write is allowed as its own route allows it, and a removal of a grant
// that is gone, or a share on an item without workstream shares, writes nothing.
func TestAccessBatchRefusals(t *testing.T) {
	o := newWSOrg(t)
	ws := o.create(t, "santosh", api.WorkstreamNew{Name: "Launch"})
	grants := accessWorkstreamPath(ws.ID) + "/grants"
	var mia acl.Grant
	o.do(t, "santosh", "POST", grants, -1, personGrant("mia", "view"), 201, &mia)
	// Mia may view, not share.
	o.do(t, "mia", "POST", grants+"/batch", -1, api.GrantBatch{Add: []api.GrantNew{personGrant("abir", "view")}}, 403, nil)
	o.do(t, "mia", "POST", grants+"/batch", -1, api.GrantBatch{Shares: []api.ShareSet{{Kind: "person", ID: "abir", Role: "view"}}}, 403, nil)
	// A grant to remove that is gone: nothing else of the batch lands.
	w := o.raw(t, "santosh", "POST", grants+"/batch", api.GrantBatch{Add: []api.GrantNew{personGrant("abir", "view")}, Remove: []string{"g_gone"}})
	if w.Code != 412 {
		t.Fatalf("gone grant: %d %s", w.Code, w.Body)
	}
	o.do(t, "santosh", "POST", grants+"/batch", -1, api.GrantBatch{Remove: []string{"share:person:abir"}}, 422, nil)
	o.do(t, "santosh", "POST", grants+"/batch", -1, api.GrantBatch{Add: []api.GrantNew{personGrant("abir", "admin")}}, 422, nil)
	o.do(t, "santosh", "POST", grants+"/batch", -1, api.GrantBatch{Shares: []api.ShareSet{{Kind: "org", ID: "*", Role: "view"}}}, 422, nil)
	if got, want := heldOn(t, o, ws.ID), []string{"grant person:mia=view"}; !slices.Equal(got, want) {
		t.Fatalf("held = %v, want %v", got, want)
	}
	// A canvas keeps its shares on its own route.
	cv := o.raw(t, "santosh", "POST", "/v1/resources/canvas/cv_none/grants/batch", api.GrantBatch{Shares: []api.ShareSet{{Kind: "person", ID: "abir", Role: "view"}}})
	if cv.Code != 404 && cv.Code != 422 {
		t.Fatalf("canvas shares: %d %s", cv.Code, cv.Body)
	}
}

// A grant that has lapsed is gone: a batch that expects it is refused.
func TestAccessBatchRefusesALapsedExpectedGrant(t *testing.T) {
	o := newWSOrg(t)
	ws := o.create(t, "santosh", api.WorkstreamNew{Name: "Launch"})
	past := o.h.clock().Add(-time.Hour)
	lapsed, err := o.h.config.Store.AddGrant(acl.Grant{Subject: acl.Subject{Kind: "person", ID: "abir"}, Resource: acl.Resource{Kind: ItemWorkstream, ID: ws.ID},
		Role: "edit", GrantedBy: acl.Principal{Kind: "person", ID: "santosh"}, CreatedAt: past.Add(-time.Hour), ExpiresAt: &past})
	if err != nil {
		t.Fatal(err)
	}
	grants := accessWorkstreamPath(ws.ID) + "/grants"
	w := o.raw(t, "santosh", "POST", grants+"/batch", api.GrantBatch{
		Expect: []api.GrantExpect{{Subject: acl.Subject{Kind: "person", ID: "abir"}, Grants: []string{lapsed.ID}}},
		Add:    []api.GrantNew{personGrant("abir", "comment")},
	})
	if w.Code != 412 {
		t.Fatalf("lapsed grant expected: %d %s", w.Code, w.Body)
	}
	if got := heldOn(t, o, ws.ID); len(got) != 0 {
		t.Fatalf("held = %v", got)
	}
}

// AN UNDO THAT COUNTS SOMEONE ELSE'S GRANT AS ALREADY PUT BACK RELIES ON IT
// (review round 5, D2): Abir's Comment grant was replaced by Edit; Mia gave
// him Comment again, so the Undo only removes Edit, expecting exactly
// those two grants. Mia revokes hers before the Undo lands: the batch is
// refused and Edit stays, so Abir is never left with neither.
func TestAccessBatchExactRefusesWhenTheGrantItCountsIsRevoked(t *testing.T) {
	o := newWSOrg(t)
	ws := o.create(t, "santosh", api.WorkstreamNew{Name: "Launch"})
	grants := accessWorkstreamPath(ws.ID) + "/grants"
	var replacement, theirs acl.Grant
	o.do(t, "santosh", "POST", grants, -1, personGrant("abir", "edit"), 201, &replacement)
	o.do(t, "santosh", "POST", grants, -1, personGrant("abir", "comment"), 201, &theirs)
	abir := acl.Subject{Kind: "person", ID: "abir"}
	undo := api.GrantBatch{Expect: []api.GrantExpect{{Subject: abir, Grants: []string{replacement.ID, theirs.ID}, Exact: true}}, Remove: []string{replacement.ID}}
	o.do(t, "santosh", "DELETE", grants+"/"+theirs.ID, -1, nil, 204, nil)
	if w := o.raw(t, "santosh", "POST", grants+"/batch", undo); w.Code != 412 {
		t.Fatalf("the counted grant revoked: %d %s, want 412", w.Code, w.Body)
	}
	if got, want := heldOn(t, o, ws.ID), []string{"grant person:abir=edit"}; !slices.Equal(got, want) {
		t.Fatalf("held = %v, want %v", got, want)
	}
}

// A RESTORATION THAT ARRIVED SINCE THE UNDO WAS WORKED OUT REFUSES IT: the Undo
// puts Abir's Comment back expecting he holds only Edit; Mia gives him
// Comment first. Without Exact the batch would land a second Comment; with it,
// it is refused and Abir holds one.
func TestAccessBatchExactRefusesARestorationThatArrivedSince(t *testing.T) {
	o := newWSOrg(t)
	ws := o.create(t, "santosh", api.WorkstreamNew{Name: "Launch"})
	grants := accessWorkstreamPath(ws.ID) + "/grants"
	var replacement acl.Grant
	o.do(t, "santosh", "POST", grants, -1, personGrant("abir", "edit"), 201, &replacement)
	abir := acl.Subject{Kind: "person", ID: "abir"}
	undo := api.GrantBatch{Expect: []api.GrantExpect{{Subject: abir, Grants: []string{replacement.ID}, Exact: true}},
		Add: []api.GrantNew{personGrant("abir", "comment")}, Remove: []string{replacement.ID}}
	o.do(t, "santosh", "POST", grants, -1, personGrant("abir", "comment"), 201, nil)
	if w := o.raw(t, "santosh", "POST", grants+"/batch", undo); w.Code != 412 {
		t.Fatalf("a restoration since: %d %s, want 412", w.Code, w.Body)
	}
	if got, want := heldOn(t, o, ws.ID), []string{"grant person:abir=comment", "grant person:abir=edit"}; !slices.Equal(got, want) {
		t.Fatalf("held = %v, want %v", got, want)
	}
	// Without Exact, rows added since do not matter: the same batch lands.
	undo.Expect[0].Exact = false
	o.do(t, "santosh", "POST", grants+"/batch", -1, undo, 200, nil)
}

// A CANVAS'S SHARE MAY BE EXPECTED (round 5, D3): a removal that is safe only
// while Abir's share stands is written only while it does. A share is still
// set on the canvas's own route.
func TestAccessBatchExpectsAShareOnACanvas(t *testing.T) {
	o := newWSOrg(t)
	if _, err := o.st.EditCanvases(func(all factory.OrgCanvases) (bool, error) {
		all["cv_launch"] = factory.OrgCanvas{ID: "cv_launch", Owner: factory.WorkstreamOwner{Kind: "person", ID: "santosh"}, CreatedBy: "santosh",
			Shares: []factory.Share{{Kind: "person", ID: "abir", Role: "edit"}}, CreatedAt: o.h.clock()}
		return true, nil
	}); err != nil {
		t.Fatal(err)
	}
	grants := "/v1/resources/canvas/cv_launch/grants"
	var old acl.Grant
	o.do(t, "santosh", "POST", grants, -1, personGrant("abir", "comment"), 201, &old)
	abir := acl.Subject{Kind: "person", ID: "abir"}
	cleanup := api.GrantBatch{Expect: []api.GrantExpect{{Subject: abir, Share: shareTo("full")}}, Remove: []string{old.ID}}
	if w := o.raw(t, "santosh", "POST", grants+"/batch", cleanup); w.Code != 412 {
		t.Fatalf("share expected full, held edit: %d %s, want 412", w.Code, w.Body)
	}
	cleanup.Expect[0].Share = shareTo("edit")
	o.do(t, "santosh", "POST", grants+"/batch", -1, cleanup, 200, nil)
}

// A CANVAS'S OLDER SHARE IS DROPPED BY THE BATCH, HELD TO ITS REPLACEMENT
// (round 5, D3 on the first Save): the Share sheet gives the replacement grant
// first, then takes the older share out in one batch that lands only while
// that exact grant stands. A replacement taken away in between leaves the
// share. The batch sets a canvas's shares only as its shares route lets the
// caller (Share; under "only owners share", the owner), and says so.
func TestAccessBatchDropsACanvasShareHeldToItsReplacement(t *testing.T) {
	o := newWSOrg(t)
	share := func(role string) {
		t.Helper()
		if _, err := o.st.EditCanvases(func(all factory.OrgCanvases) (bool, error) {
			all["cv_launch"] = factory.OrgCanvas{ID: "cv_launch", Owner: factory.WorkstreamOwner{Kind: "person", ID: "santosh"}, CreatedBy: "santosh",
				Shares: []factory.Share{{Kind: "person", ID: "abir", Role: role}}, CreatedAt: o.h.clock()}
			return true, nil
		}); err != nil {
			t.Fatal(err)
		}
	}
	held := func() []factory.Share {
		t.Helper()
		c, ok, err := o.st.Canvas("cv_launch")
		if err != nil || !ok {
			t.Fatalf("canvas: %v %v", ok, err)
		}
		return c.Shares
	}
	share("view")
	grants := "/v1/resources/canvas/cv_launch/grants"
	abir := acl.Subject{Kind: "person", ID: "abir"}
	var replacement acl.Grant
	o.do(t, "santosh", "POST", grants, -1, personGrant("abir", "comment"), 201, &replacement)
	drop := func(id string) api.GrantBatch {
		return api.GrantBatch{Expect: []api.GrantExpect{{Subject: abir, Grants: []string{id}, Exact: true, Share: shareTo("view")}},
			Shares: []api.ShareSet{{Kind: "person", ID: "abir", Role: ""}}}
	}
	// Someone took the replacement away after it was given.
	o.do(t, "santosh", "DELETE", grants+"/"+replacement.ID, -1, nil, 204, nil)
	if w := o.raw(t, "santosh", "POST", grants+"/batch", drop(replacement.ID)); w.Code != 412 {
		t.Fatalf("replacement gone: %d %s, want 412", w.Code, w.Body)
	}
	if got := held(); len(got) != 1 || got[0].Role != "view" {
		t.Fatalf("a refused drop took the share: %+v", got)
	}
	o.do(t, "santosh", "POST", grants, -1, personGrant("abir", "comment"), 201, &replacement)
	o.do(t, "santosh", "POST", grants+"/batch", -1, drop(replacement.ID), 200, nil)
	if got := held(); len(got) != 0 {
		t.Fatalf("after the drop the canvas shares %+v", got)
	}
	if got, err := o.st.GrantsOn("canvas", "cv_launch"); err != nil || len(got) != 1 || got[0].ID != replacement.ID {
		t.Fatalf("the replacement moved: %+v %v", got, err)
	}
	if heard := lastCanvasAudience(t, o, "cv_launch"); heard.By != "santosh" || !slices.Contains(heard.Persons, "abir") {
		t.Fatalf("the drop was heard as %+v by %+v", heard.CanvasEvent, heard.itemAudience)
	}

	// As the shares route: someone without Share is refused, and under "only
	// owners share" so is anyone but the owner.
	share("view")
	o.do(t, "santosh", "POST", grants, -1, personGrant("mia", "view"), 201, nil)
	if w := o.raw(t, "mia", "POST", grants+"/batch", api.GrantBatch{Shares: []api.ShareSet{{Kind: "person", ID: "abir", Role: ""}}}); w.Code != 403 {
		t.Fatalf("a viewer's share set: %d %s, want 403", w.Code, w.Body)
	}
	o.do(t, "santosh", "POST", grants, -1, personGrant("abir", "full"), 201, nil)
	o.setAccessPolicy(t, func(p *acl.Policy) { p.Sharing.Who = acl.OwnerOnly })
	if w := o.raw(t, "abir", "POST", grants+"/batch", api.GrantBatch{Shares: []api.ShareSet{{Kind: "person", ID: "abir", Role: ""}}}); w.Code != 403 ||
		!strings.Contains(w.Body.String(), "only the owner can share this canvas") {
		t.Fatalf("a share set by someone not the owner: %d %s, want 403", w.Code, w.Body)
	}
	if got := held(); len(got) != 1 {
		t.Fatalf("a refused set took the share: %+v", got)
	}
}

// TWO REMOVALS OF ONE GRANT AT ONCE (round 5, D1): this removal reads the
// grant, then another removal (here another process on the same store) takes
// it away before this one's delete runs. Only a removal whose own transaction
// deleted the row answers done: this one answers 404, and records, announces
// and hands on nothing.
func TestARemovalThatLostTheRowToAnotherSaysNothing(t *testing.T) {
	o := newWSOrg(t)
	ws := o.create(t, "santosh", api.WorkstreamNew{Name: "Launch"})
	grants := accessWorkstreamPath(ws.ID) + "/grants"
	var mia acl.Grant
	o.do(t, "santosh", "POST", grants, -1, personGrant("mia", "view"), 201, &mia)
	policy, err := o.st.OrgPolicy()
	if err != nil {
		t.Fatal(err)
	}
	var audit struct {
		Events []record.Event `json:"events"`
	}
	removals := func() int {
		o.do(t, "santosh", "GET", "/v1/audit", -1, nil, 200, &audit)
		n := 0
		for _, e := range audit.Events {
			if e.Kind == record.ResourceAccessChanged && e.Verb == "removed access" {
				n++
			}
		}
		return n
	}
	before := removals()
	// When this removal reads the grants, the other one already holds the
	// store's writer lock with the grant deleted, not yet committed: this one
	// reads the grant, then waits for the lock, and its own delete finds no row.
	locked, other := make(chan struct{}), make(chan error, 1)
	var once sync.Once
	stop := store.Observe(func(op string) {
		if op != "GrantsOn" {
			return
		}
		once.Do(func() {
			go func() {
				_, _, err := o.st.WriteAccessBatch(store.AccessBatch{Resource: acl.Resource{Kind: ItemWorkstream, ID: ws.ID}, PolicyRev: policy.Rev,
					Now: o.h.clock, Remove: []string{mia.ID}}, func(factory.OrgWorkstreams) ([]string, error) {
					close(locked)
					time.Sleep(300 * time.Millisecond)
					return nil, nil
				})
				other <- err
			}()
			<-locked
		})
	})
	w := o.raw(t, "santosh", "DELETE", grants+"/"+mia.ID, nil)
	stop()
	if err := <-other; err != nil {
		t.Fatalf("the other removal: %v", err)
	}
	// The grant is known gone, on an item the caller still reaches (round 6, D4).
	if _, reason := refusalOf(t, w.Body.Bytes()); w.Code != http.StatusNotFound || reason != api.ReasonGrantGone {
		t.Fatalf("a removal whose delete found no row answered %d %s, want 404 with reason %s", w.Code, w.Body, api.ReasonGrantGone)
	}
	if n := removals(); n != before {
		t.Fatalf("a removal that deleted nothing was recorded (%d records, was %d)", n, before)
	}
	if got := heldOn(t, o, ws.ID); len(got) != 0 {
		t.Fatalf("held = %v", got)
	}
}
