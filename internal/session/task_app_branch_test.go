package session

import "testing"

// W06: git's name-status and numstat answers become each file's kind of
// change, old path and line counts.
func TestNameStatusBecomesFileChanges(t *testing.T) {
	status := "A\x00new.go\x00M\x00main.go\x00D\x00gone.go\x00R087\x00old/name.go\x00new/name.go\x00"
	counts := numstatCounts("12\t0\tnew.go\x003\t1\tmain.go\x000\t9\tgone.go\x002\t2\t\x00old/name.go\x00new/name.go\x00")
	got := nameStatusChanges(status, counts)
	want := []AppFileChange{
		{Path: "new.go", Change: "added", Added: 12},
		{Path: "main.go", Change: "changed", Added: 3, Removed: 1},
		{Path: "gone.go", Change: "deleted", Removed: 9},
		{Path: "new/name.go", From: "old/name.go", Change: "moved", Added: 2, Removed: 2},
	}
	if len(got) != len(want) {
		t.Fatalf("got %+v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("file %d = %+v, want %+v", i, got[i], want[i])
		}
	}
}
