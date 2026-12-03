package store

import (
	"testing"
	"time"
)

// A repository's job branch prefix is the latest the operator set, read back
// by its name in any case; "" takes it back to the factory's default.
func TestRepoBranchPrefixesKeepTheLatestAndClear(t *testing.T) {
	st, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if got, err := st.RepoBranchPrefixes(); err != nil || len(got) != 0 {
		t.Fatalf("before any: %v %v", got, err)
	}
	at := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	if err := st.SetRepoBranchPrefix("Acme/API", "fx/", "sam", at); err != nil {
		t.Fatal(err)
	}
	if err := st.SetRepoBranchPrefix("acme/web", "web/", "sam", at); err != nil {
		t.Fatal(err)
	}
	if err := st.SetRepoBranchPrefix("acme/api", "team/", "sam", at.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if err := st.SetRepoBranchPrefix("acme/web", "", "sam", at.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	got, err := st.RepoBranchPrefixes()
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got["acme/api"] != "team/" {
		t.Fatalf("prefixes = %v, want only acme/api team/", got)
	}
}
