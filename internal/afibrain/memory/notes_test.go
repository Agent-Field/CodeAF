package memory

import (
	"errors"
	"testing"

	"github.com/Agent-Field/codeaf/internal/afibrain"
	"github.com/Agent-Field/codeaf/internal/afibrain/store"
	notes "github.com/Agent-Field/codeaf/internal/store"
)

// Only the person's active manual notes migrate.
func TestNotesFromStoreKeepsManualNotes(t *testing.T) {
	rows := []notes.Memory{
		{ID: "n1", Owner: notes.OwnerUser, Origin: notes.OriginPerson, Status: notes.MemoryActive, Text: "I prefer aisle seats", UpdatedAt: t0},
		{ID: "n2", Owner: notes.OwnerUser, Origin: notes.OriginModel, Status: notes.MemoryActive, Text: "model noticed"},
		{ID: "n3", Owner: notes.OwnerUser, Origin: notes.OriginPerson, Status: notes.MemoryActive, SourceSession: "s1", Text: "from a chat"},
		{ID: "n4", Owner: notes.OwnerUser, Origin: notes.OriginPerson, Status: "forgotten", Text: "gone"},
	}
	got := NotesFromStore(rows)
	if len(got) != 1 || got[0].ID != "n1" || got[0].Text != "I prefer aisle seats" || !got[0].UpdatedAt.Equal(t0) {
		t.Fatalf("notes %+v", got)
	}
}

// Migration is idempotent; an edit supersedes the note's fact (keeping its
// note key), a forget hard-deletes it, and many notes never supersede each other.
func TestMigrateNotesAndSync(t *testing.T) {
	st, _ := openStore(t, t0)
	ns := []Note{{ID: "n1", Text: "I prefer aisle seats", UpdatedAt: t0}, {ID: "n2", Text: "Call me Sam"}}
	for i := 0; i < 2; i++ {
		if _, err := MigrateNotes(bg, st, me, ns); err != nil {
			t.Fatal(err)
		}
	}
	cur, _ := st.CurrentFacts(bg, me, store.FactFilter{Subject: "you", Predicate: "note"})
	if len(cur) != 2 {
		t.Fatalf("migrated %+v", cur)
	}
	for _, f := range cur {
		if f.Origin != afibrain.OriginMigrated || f.Confidence != 1 || f.MigratedFrom == "" {
			t.Fatalf("migrated fact %+v", f)
		}
	}

	edited, err := SyncNoteEdit(bg, st, me, "n1", "I prefer window seats")
	if err != nil || edited.Value != "I prefer window seats" || edited.MigratedFrom != "note:n1" {
		t.Fatalf("edit %+v, %v", edited, err)
	}
	hist, _ := st.MemoryHistory(bg, me, "you", "note")
	if len(hist) != 3 {
		t.Fatalf("history %+v", hist)
	}
	// Re-running the migration with the edited text changes nothing.
	ns[0].Text = "I prefer window seats"
	if n, _ := MigrateNotes(bg, st, me, ns); n != 0 {
		t.Fatalf("re-migration wrote %d", n)
	}

	if err := SyncNoteForget(bg, st, me, "n1"); err != nil {
		t.Fatal(err)
	}
	if hist, _ := st.MemoryHistory(bg, me, "you", "note"); len(hist) != 1 || hist[0].MigratedFrom != "note:n2" {
		t.Fatalf("after forget %+v", hist)
	}
	// A forgotten note does not come back on the next migration.
	if _, err := MigrateNotes(bg, st, me, ns); err != nil {
		t.Fatal(err)
	}
	if cur, _ := st.CurrentFacts(bg, me, store.FactFilter{Predicate: "note"}); len(cur) != 1 {
		t.Fatalf("forgotten note came back: %+v", cur)
	}
	if err := SyncNoteForget(bg, st, me, "n1"); err != nil {
		t.Fatalf("second forget: %v", err)
	}
	// An edit the person made on the memory page is not undone by re-migrating
	// the older note text.
	n2, _ := st.MigratedFact(bg, me, "note:n2")
	if _, err := st.EditFact(bg, me, n2.ID, "Call me Samantha"); err != nil {
		t.Fatal(err)
	}
	if _, err := MigrateNotes(bg, st, me, ns); err != nil {
		t.Fatal(err)
	}
	if got, _ := st.MigratedFact(bg, me, "note:n2"); got.Value != "Call me Samantha" || got.Origin != afibrain.OriginUser {
		t.Fatalf("re-migration undid the person's edit: %+v", got)
	}
	if _, err := SyncNoteEdit(bg, st, afibrain.OrgScope("acme"), "n2", "x"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("cross-scope note edit: %v", err)
	}
}

// Every row on "What Afi remembers" carries a source label.
func TestListMemoryLabelsEveryRow(t *testing.T) {
	st, _ := openStore(t, t0)
	_, _ = MigrateNotes(bg, st, me, []Note{{ID: "n1", Text: "Call me Sam"}})
	_, _ = st.AddFact(bg, me, store.MemoryInput{Subject: "you", Predicate: "home city", Value: "Toronto", Origin: afibrain.OriginUser})
	_, _ = st.AddFact(bg, me, store.MemoryInput{Subject: "@raj", Predicate: "org", Value: "Acme", Origin: afibrain.OriginInferred})
	_, _ = st.AddCommitment(bg, me, store.CommitmentInput{By: "me", To: "@raj", What: "spec"})
	_, _ = st.RecordPolicy(bg, me, store.Policy{ActionType: "file_receipt", Effect: store.EffectAct, Origin: store.PolicyAnswer})
	_, _ = st.RecordApproval(bg, me, "file_receipt", false)
	_, _ = st.AddFact(bg, afibrain.OrgScope("acme"), store.MemoryInput{Subject: "x", Predicate: "y", Value: "org only", Origin: afibrain.OriginUser})

	v, err := ListMemory(bg, st, me)
	if err != nil {
		t.Fatal(err)
	}
	if len(v.Facts) != 3 || len(v.Commitments) != 1 || len(v.Policies) != 1 || len(v.Trust) != 1 {
		t.Fatalf("view %+v", v)
	}
	labels := map[string]string{}
	for _, f := range v.Facts {
		labels[f.Fact.Value] = f.SourceLabel
	}
	if labels["Call me Sam"] != "memory note" || labels["Toronto"] != "you" || labels["Acme"] == "" {
		t.Fatalf("fact labels %+v", labels)
	}
	if v.Commitments[0].SourceLabel == "" || v.Policies[0].SourceLabel == "" || v.Trust[0].SourceLabel == "" {
		t.Fatalf("unlabelled rows %+v", v)
	}
}
