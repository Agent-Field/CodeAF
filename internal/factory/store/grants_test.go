package store

import (
	"errors"
	"reflect"
	"regexp"
	"slices"
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/acl"
)

// Contract B1, B2, F1. Registrations and every grant row survive reopening the database.
func TestGrantRegistryPersists(t *testing.T) {
	root := t.TempDir()
	st, err := Open(root)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	ref := acl.Resource{Kind: "chat", ID: "chat-1"}
	person := acl.Subject{Kind: "person", ID: "reader"}
	row := Resource{Resource: ref, Parent: acl.Resource{Kind: "workstream", ID: "work-1"},
		Owner: acl.Subject{Kind: "person", ID: "writer"}, Visibility: acl.Owner, Label: "Project chat", CreatedAt: now}
	if err := st.PutResource(row); err != nil {
		t.Fatal(err)
	}
	expired := now.Add(-time.Second)
	added, err := st.AddGrant(acl.Grant{Subject: person, Role: "view", Resource: ref, ExpiresAt: &expired,
		GrantedBy: acl.Principal{Kind: "agent", ID: "assistant", Sponsor: "writer"}})
	if err != nil {
		t.Fatal(err)
	}
	if !regexp.MustCompile(`^g_[0-9A-Za-z]{26}$`).MatchString(added.ID) {
		t.Fatalf("grant id = %q", added.ID)
	}
	st, err = Open(root)
	if err != nil {
		t.Fatal(err)
	}
	if got, found, err := st.Resource(ref.Kind, ref.ID); err != nil || !found || got != row {
		t.Fatalf("resource = %+v, %v, %v", got, found, err)
	}
	on, err := st.GrantsOn(ref.Kind, ref.ID)
	if err != nil || len(on) != 1 || on[0].ID != added.ID || on[0].Live(now) || on[0].GrantedBy != added.GrantedBy {
		t.Fatalf("grants = %+v, %v", on, err)
	}
	many, err := st.GrantsOnMany([]acl.Resource{ref, {Kind: "canvas", ID: "irrelevant"}})
	if err != nil || len(many[ref]) != 1 {
		t.Fatalf("batch = %+v, %v", many, err)
	}
	subject, err := st.GrantsOfSubject(person.Kind, person.ID)
	if err != nil || len(subject) != 1 {
		t.Fatalf("subject grants = %+v, %v", subject, err)
	}
	refs, err := st.GrantedResources()
	if err != nil || !slices.Equal(refs, []acl.Resource{ref}) {
		t.Fatalf("granted resources = %+v, %v", refs, err)
	}
	if err := st.DeleteResource(ref.Kind, ref.ID); err != nil {
		t.Fatal(err)
	}
	if on, err := st.GrantsOn(ref.Kind, ref.ID); err != nil || len(on) != 0 {
		t.Fatalf("grants after deletion = %+v, %v", on, err)
	}
}

// Contract C4. The initial grant and chat registration succeed or fail together.
func TestResourceRegistrationRollsBackWithGrant(t *testing.T) {
	st, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	ref := acl.Resource{Kind: "chat", ID: "chat-1"}
	row := Resource{Resource: ref, CreatedAt: time.Now(), Visibility: acl.Org}
	forbidden := acl.Grant{Subject: acl.Subject{Kind: "agent", ID: "assistant"}, Role: "view"}
	if err := st.RegisterResource(row, &forbidden, 0, nil); err == nil {
		t.Fatal("stored a grant to an agent")
	}
	if _, found, err := st.Resource(ref.Kind, ref.ID); err != nil || found {
		t.Fatalf("registration persisted despite failure: found = %v, err = %v", found, err)
	}
}

// Contract F1. A chat is registered inside its workstream and goes with it,
// grants included, so no label is left showing for a conversation that is gone.
func TestRemovingAWorkstreamRemovesTheChatsRegisteredInIt(t *testing.T) {
	st, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.EditWorkstreams(func(all factory.OrgWorkstreams) ([]string, error) {
		all["ws_a"] = factory.OrgWorkstream{Name: "A"}
		all["ws_b"] = factory.OrgWorkstream{Name: "B"}
		return []string{"ws_a", "ws_b"}, nil
	}); err != nil {
		t.Fatal(err)
	}
	inA := acl.Resource{Kind: "chat", ID: "chat-a"}
	inB := acl.Resource{Kind: "chat", ID: "chat-b"}
	for _, row := range []struct {
		ref, parent acl.Resource
	}{{inA, acl.Resource{Kind: "workstream", ID: "ws_a"}}, {inB, acl.Resource{Kind: "workstream", ID: "ws_b"}}} {
		if err := st.PutResource(Resource{Resource: row.ref, Parent: row.parent, Visibility: acl.Org, CreatedAt: time.Now()}); err != nil {
			t.Fatal(err)
		}
		if _, err := st.AddGrant(acl.Grant{Subject: acl.Subject{Kind: "org", ID: "*"}, Role: "view", Resource: row.ref}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := st.EditWorkstreams(func(all factory.OrgWorkstreams) ([]string, error) {
		delete(all, "ws_a")
		return []string{"ws_a"}, nil
	}); err != nil {
		t.Fatal(err)
	}
	if _, found, err := st.Resource(inA.Kind, inA.ID); err != nil || found {
		t.Fatalf("the removed workstream's chat is still registered: found = %v, err = %v", found, err)
	}
	if on, err := st.GrantsOn(inA.Kind, inA.ID); err != nil || len(on) != 0 {
		t.Fatalf("the removed workstream's chat keeps grants: %+v, %v", on, err)
	}
	if _, found, err := st.Resource(inB.Kind, inB.ID); err != nil || !found {
		t.Fatalf("another workstream's chat was removed: found = %v, err = %v", found, err)
	}
	if on, err := st.GrantsOn(inB.Kind, inB.ID); err != nil || len(on) != 1 {
		t.Fatalf("another workstream's chat lost its grant: %+v, %v", on, err)
	}
}

// A BATCH LANDS WHOLE OR NOT AT ALL: one whose expected grant was removed
// writes none of its adds or removals, and one that holds writes them all.
func TestAccessBatchIsOneTransaction(t *testing.T) {
	st, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	ref := acl.Resource{Kind: "chat", ID: "chat-1"}
	if err := st.PutResource(Resource{Resource: ref, Owner: acl.Subject{Kind: "person", ID: "writer"}, Visibility: acl.Owner, CreatedAt: now}); err != nil {
		t.Fatal(err)
	}
	by := acl.Principal{Kind: "person", ID: "writer"}
	reader := acl.Subject{Kind: "person", ID: "reader"}
	replacement, err := st.AddGrant(acl.Grant{Subject: reader, Role: "comment", Resource: ref, GrantedBy: by})
	if err != nil {
		t.Fatal(err)
	}
	other, err := st.AddGrant(acl.Grant{Subject: reader, Role: "view", Resource: ref, GrantedBy: by})
	if err != nil {
		t.Fatal(err)
	}
	if err := st.RemoveGrant(replacement.ID); err != nil {
		t.Fatal(err)
	}
	undo := AccessBatch{Resource: ref, Now: func() time.Time { return now }, Present: []string{replacement.ID},
		Add: []acl.Grant{{Subject: reader, Role: "edit", Resource: ref, GrantedBy: by}}, Remove: []string{other.ID}}
	if _, _, err := st.WriteAccessBatch(undo, nil); err != ErrAccessChanged {
		t.Fatalf("expected grant gone: %v", err)
	}
	on, err := st.GrantsOn(ref.Kind, ref.ID)
	if err != nil || len(on) != 1 || on[0].ID != other.ID {
		t.Fatalf("a refused batch wrote: %+v, %v", on, err)
	}
	undo.Present = []string{other.ID}
	added, _, err := st.WriteAccessBatch(undo, nil)
	if err != nil || len(added) != 1 || added[0].ID == "" {
		t.Fatalf("batch = %+v, %v", added, err)
	}
	on, err = st.GrantsOn(ref.Kind, ref.ID)
	if err != nil || len(on) != 1 || on[0].ID != added[0].ID || on[0].Role != "edit" {
		t.Fatalf("after the batch = %+v, %v", on, err)
	}
}

// ONLY THE REMOVAL THAT DELETED THE ROW IS ONE: removing a grant that another
// removal already took away answers ErrGrantGone, never success.
func TestRemovingAGrantThatIsGoneAnswersGone(t *testing.T) {
	st, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	ref := acl.Resource{Kind: "chat", ID: "chat-1"}
	if err := st.PutResource(Resource{Resource: ref, Owner: acl.Subject{Kind: "person", ID: "writer"}, Visibility: acl.Owner, CreatedAt: time.Now().UTC()}); err != nil {
		t.Fatal(err)
	}
	g, err := st.AddGrant(acl.Grant{Subject: acl.Subject{Kind: "person", ID: "reader"}, Role: "comment", Resource: ref, GrantedBy: acl.Principal{Kind: "person", ID: "writer"}})
	if err != nil {
		t.Fatal(err)
	}
	policy, err := st.OrgPolicy()
	if err != nil {
		t.Fatal(err)
	}
	if err := st.RemoveGrantAtPolicy(g.ID, policy.Rev); err != nil {
		t.Fatalf("first removal: %v", err)
	}
	if err := st.RemoveGrantAtPolicy(g.ID, policy.Rev); !errors.Is(err, ErrGrantGone) {
		t.Fatalf("second removal of the same grant = %v, want ErrGrantGone", err)
	}
	if err := st.RemoveGrant(g.ID); !errors.Is(err, ErrGrantGone) {
		t.Fatalf("RemoveGrant of a gone grant = %v, want ErrGrantGone", err)
	}
}

// AN EXACT EXPECTATION IS THE SUBJECT'S WHOLE SET OF LIVE GRANTS: a grant given
// since, or one of them gone, refuses the batch, and nothing of it is written.
func TestAccessBatchExactlyRefusesAGrantGivenOrGoneSince(t *testing.T) {
	st, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	ref := acl.Resource{Kind: "chat", ID: "chat-1"}
	if err := st.PutResource(Resource{Resource: ref, Owner: acl.Subject{Kind: "person", ID: "writer"}, Visibility: acl.Owner, CreatedAt: now}); err != nil {
		t.Fatal(err)
	}
	by := acl.Principal{Kind: "person", ID: "writer"}
	reader := acl.Subject{Kind: "person", ID: "reader"}
	replacement, err := st.AddGrant(acl.Grant{Subject: reader, Role: "reviewer", Resource: ref, GrantedBy: by})
	if err != nil {
		t.Fatal(err)
	}
	// Someone else's grant to another subject never matters.
	if _, err := st.AddGrant(acl.Grant{Subject: acl.Subject{Kind: "person", ID: "other"}, Role: "view", Resource: ref, GrantedBy: by}); err != nil {
		t.Fatal(err)
	}
	undo := func(exactly ...string) AccessBatch {
		return AccessBatch{Resource: ref, Now: func() time.Time { return now }, Exactly: []GrantsExactly{{Subject: reader, Grants: exactly}},
			Add: []acl.Grant{{Subject: reader, Role: "comment", Resource: ref, GrantedBy: by}}, Remove: []string{replacement.ID}}
	}
	// A restoration someone else wrote since: the reader now holds a grant the batch did not count.
	given, err := st.AddGrant(acl.Grant{Subject: reader, Role: "comment", Resource: ref, GrantedBy: by})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := st.WriteAccessBatch(undo(replacement.ID), nil); err != ErrAccessChanged {
		t.Fatalf("a grant given since: %v, want ErrAccessChanged", err)
	}
	// Counted, then revoked before the write: the grant the batch relies on is gone.
	if err := st.RemoveGrant(given.ID); err != nil {
		t.Fatal(err)
	}
	relies := undo(replacement.ID, given.ID)
	relies.Add = nil
	if _, _, err := st.WriteAccessBatch(relies, nil); err != ErrAccessChanged {
		t.Fatalf("a relied-on grant gone: %v, want ErrAccessChanged", err)
	}
	on, err := st.GrantsOn(ref.Kind, ref.ID)
	if err != nil || len(on) != 2 || !slices.ContainsFunc(on, func(g acl.Grant) bool { return g.ID == replacement.ID }) {
		t.Fatalf("a refused batch wrote: %+v, %v", on, err)
	}
	if _, _, err := st.WriteAccessBatch(undo(replacement.ID), nil); err != nil {
		t.Fatalf("the set as it stands: %v", err)
	}
}

// A CANVAS'S SHARE SET BY THE BATCH (round 5, D3 on the first Save): the
// older share a grant replaced is taken out in the same transaction that
// checks the replacement still stands, so a replacement someone took away
// since leaves the share where it was. The owner holds no share, and a share
// that gives a role does not open a canvas made private since.
func TestAccessBatchSetsACanvasShareHeldToItsReplacement(t *testing.T) {
	st, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	put := func(c factory.OrgCanvas) {
		t.Helper()
		if _, err := st.EditCanvases(func(all factory.OrgCanvases) (bool, error) { all[c.ID] = c; return true, nil }); err != nil {
			t.Fatal(err)
		}
	}
	owner := factory.WorkstreamOwner{Kind: "person", ID: "writer"}
	put(factory.OrgCanvas{ID: "cv_a", Owner: owner, CreatedBy: "writer", CreatedAt: now,
		Shares: []factory.Share{{Kind: "person", ID: "reader", Role: "view"}, {Kind: "person", ID: "zed", Role: "edit"}}})
	ref := acl.Resource{Kind: "canvas", ID: "cv_a"}
	by := acl.Principal{Kind: "person", ID: "writer"}
	reader := acl.Subject{Kind: "person", ID: "reader"}
	replacement, err := st.AddGrant(acl.Grant{Subject: reader, Role: "comment", Resource: ref, GrantedBy: by})
	if err != nil {
		t.Fatal(err)
	}
	cleanup := AccessBatch{Resource: ref, Now: func() time.Time { return now }, CanvasBy: "writer",
		Exactly:      []GrantsExactly{{Subject: reader, Grants: []string{replacement.ID}}},
		CanvasShares: []ShareExpect{{Subject: reader, Role: "view"}},
		CanvasSets:   []factory.Share{{Kind: "person", ID: "Reader", Role: ""}, {Kind: "person", ID: "writer", Role: "edit"}}}
	shares := func() []factory.Share {
		t.Helper()
		c, ok, err := st.Canvas("cv_a")
		if err != nil || !ok {
			t.Fatalf("canvas: %v %v", ok, err)
		}
		return c.Shares
	}
	// The replacement was taken away first: nothing is written.
	if err := st.RemoveGrant(replacement.ID); err != nil {
		t.Fatal(err)
	}
	if _, _, err := st.WriteAccessBatch(cleanup, nil); err != ErrAccessChanged {
		t.Fatalf("replacement gone: %v, want ErrAccessChanged", err)
	}
	if got := shares(); len(got) != 2 || got[0].ID != "reader" {
		t.Fatalf("a refused batch set the shares: %+v", got)
	}
	if replacement, err = st.AddGrant(acl.Grant{Subject: reader, Role: "comment", Resource: ref, GrantedBy: by}); err != nil {
		t.Fatal(err)
	}
	cleanup.Exactly[0].Grants = []string{replacement.ID}
	if _, _, err := st.WriteAccessBatch(cleanup, nil); err != nil {
		t.Fatalf("cleanup: %v", err)
	}
	c, _, _ := st.Canvas("cv_a")
	if got := c.Shares; len(got) != 1 || got[0] != (factory.Share{Kind: "person", ID: "zed", Role: "edit"}) || c.UpdatedBy != "writer" {
		t.Fatalf("after the cleanup: %+v by %q (the reader's share out, the owner given none)", got, c.UpdatedBy)
	}
	// A share that gives a role, on a canvas made private since it was read.
	c.Private = true
	put(c)
	give := AccessBatch{Resource: ref, Now: func() time.Time { return now }, CanvasSets: []factory.Share{{Kind: "person", ID: "mia", Role: "view"}}}
	if _, _, err := st.WriteAccessBatch(give, nil); err != ErrAccessChanged {
		t.Fatalf("a share opening a private canvas: %v, want ErrAccessChanged", err)
	}
	if got := shares(); len(got) != 1 {
		t.Fatalf("a refused share landed: %+v", got)
	}
	// Only a canvas keeps its shares here.
	give.Resource = acl.Resource{Kind: "chat", ID: "chat-1"}
	if _, _, err := st.WriteAccessBatch(give, nil); err == nil {
		t.Fatal("a canvas share set on a chat was taken")
	}
}

// A CANVAS'S SHARES SAVE IS HELD TO GRANTS IN ITS OWN TRANSACTION (review round
// 6, D3): the hand-over's edit gives the canvas away and takes the reader's
// share out while a replacement grant stands. Taken away first, the edit is
// refused and nothing of it is written; standing, it lands. A canvas edit is
// held to a batch's expectations only, never to its writes.
func TestEditCanvasesExpectingWritesNothingWhenAGrantIsGone(t *testing.T) {
	st, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	owner := factory.WorkstreamOwner{Kind: "person", ID: "writer"}
	was := factory.OrgCanvas{ID: "cv_a", Owner: owner, CreatedBy: "writer", CreatedAt: now,
		Shares: []factory.Share{{Kind: "person", ID: "reader", Role: "edit"}}}
	if _, err := st.EditCanvases(func(all factory.OrgCanvases) (bool, error) { all[was.ID] = was; return true, nil }); err != nil {
		t.Fatal(err)
	}
	ref := acl.Resource{Kind: "canvas", ID: "cv_a"}
	reader := acl.Subject{Kind: "person", ID: "reader"}
	replacement, err := st.AddGrant(acl.Grant{Subject: reader, Role: "comment", Resource: ref, GrantedBy: acl.Principal{Kind: "person", ID: "writer"}})
	if err != nil {
		t.Fatal(err)
	}
	handOver := func(all factory.OrgCanvases) (bool, error) {
		c := all["cv_a"]
		c.Owner, c.Shares = factory.WorkstreamOwner{Kind: "person", ID: "mia"}, []factory.Share{}
		all["cv_a"] = c
		return true, nil
	}
	clock := func() time.Time { return now }
	if err := st.RemoveGrant(replacement.ID); err != nil {
		t.Fatal(err)
	}
	for _, held := range []AccessBatch{
		{Resource: ref, Now: clock, Present: []string{replacement.ID}},
		{Resource: ref, Now: clock, Exactly: []GrantsExactly{{Subject: reader, Grants: []string{replacement.ID}}}},
	} {
		if _, err := st.EditCanvasesExpecting(held, handOver); err != ErrAccessChanged {
			t.Fatalf("held to a revoked grant: %v, want ErrAccessChanged", err)
		}
		if c, _, _ := st.Canvas("cv_a"); !reflect.DeepEqual(c, was) {
			t.Fatalf("a refused edit wrote the canvas: %+v", c)
		}
	}
	if _, err := st.EditCanvasesExpecting(AccessBatch{Resource: ref, Now: clock, Remove: []string{replacement.ID}}, handOver); err == nil {
		t.Fatal("a canvas edit took a batch's writes")
	}
	if replacement, err = st.AddGrant(acl.Grant{Subject: reader, Role: "comment", Resource: ref, GrantedBy: acl.Principal{Kind: "person", ID: "writer"}}); err != nil {
		t.Fatal(err)
	}
	saved, err := st.EditCanvasesExpecting(AccessBatch{Resource: ref, Now: clock, Exactly: []GrantsExactly{{Subject: reader, Grants: []string{replacement.ID}}}}, handOver)
	if err != nil {
		t.Fatal(err)
	}
	if c := saved["cv_a"]; c.Owner.ID != "mia" || len(c.Shares) != 0 {
		t.Fatalf("after the hand-over: %+v", c)
	}
}
