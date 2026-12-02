package skills

import (
	"testing"
	"time"
)

// Each carried skill counts once per turn, newest use first, by name in any case.
func TestNoteUsesCountsAndKeepsRecent(t *testing.T) {
	dir := t.TempDir()
	at := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	if err := NoteUses(dir, []string{"Review", "deploy"}, "c1", at); err != nil {
		t.Fatal(err)
	}
	if err := NoteUses(dir, []string{"review"}, "c2", at.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	u := UsesOf(dir, "REVIEW")
	if u == nil || u.Count != 2 || u.Recent[0].Chat != "c2" {
		t.Fatalf("uses = %+v", u)
	}
	if UsesOf(dir, "never") != nil {
		t.Fatal("an unused skill has uses")
	}
}
