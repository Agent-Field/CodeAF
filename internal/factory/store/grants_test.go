package store

import (
	"errors"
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
