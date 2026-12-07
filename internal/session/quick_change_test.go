package session

import "testing"

// A quick task's file says whether it was made, removed or edited, from the
// capture itself.
func TestQuickChangeKind(t *testing.T) {
	for _, c := range []struct {
		before, after bool
		want          string
	}{{false, true, "added"}, {true, false, "deleted"}, {true, true, "changed"}} {
		if got := quickChange(c.before, c.after); got != c.want {
			t.Fatalf("before=%v after=%v: got %q, want %q", c.before, c.after, got, c.want)
		}
	}
}
