package session

import (
	"context"
	"database/sql"
	"testing"
)

// "✓ 91 Invoice rounding": a written Morning brief names tasks of its
// Personal project, and those become references with the id, title and state
// the project holds. A title two tasks share, a deleted task and a task the
// brief does not name are not referenced.
func TestMorningBriefReferencesNameOnlyRowsTheProjectHolds(t *testing.T) {
	path := briefDeskFixture(t)
	seedMorningBriefTask(t, path, "the-project", "t-91", "Invoice rounding")
	seedMorningBriefTask(t, path, "the-project", "t-92", "Release notes")
	seedMorningBriefTask(t, path, "the-project", "t-93", "Release notes")
	seedMorningBriefTask(t, path, "the-project", "t-94", "Retired task")
	seedMorningBriefTask(t, path, "the-project", "t-95", "Not mentioned")
	seedMorningBriefTask(t, path, "other-project", "t-96", "Payroll export")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("INSERT INTO workstream_task_deletions VALUES('the-project','t-94')"); err != nil {
		t.Fatal(err)
	}
	db.Close()

	text := "Good morning. Invoice rounding is done. Release notes moved twice. Retired task closed. Payroll export waits."
	refs, err := MorningBriefReferences(context.Background(), "the-project", text)
	if err != nil {
		t.Fatal(err)
	}
	if len(refs) != 1 || refs[0] != (BriefTaskReference{ID: "t-91", Title: "Invoice rounding", State: "done"}) {
		t.Fatalf("references = %+v", refs)
	}

	none, err := MorningBriefReferences(context.Background(), "the-project", "Nothing changed.")
	if err != nil || len(none) != 0 {
		t.Fatalf("a brief naming no task got %+v, %v", none, err)
	}
}
