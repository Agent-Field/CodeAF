package store

import (
	"testing"
	"time"
)

// A repository's keeper is the latest person to turn it on, read back by its
// name in any case.
func TestRepoKeepersKeepTheLatestTurnOn(t *testing.T) {
	st, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if got, err := st.RepoKeepers(); err != nil || len(got) != 0 {
		t.Fatalf("before any: %v %v", got, err)
	}
	at := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	if err := st.KeepRepos([]string{"Acme/API", "acme/web"}, "priya", at); err != nil {
		t.Fatal(err)
	}
	if err := st.KeepRepos([]string{"acme/api"}, "sam", at.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	got, err := st.RepoKeepers()
	if err != nil {
		t.Fatal(err)
	}
	if k := got["acme/api"]; k.By != "sam" || !k.At.Equal(at.Add(time.Hour)) {
		t.Fatalf("acme/api = %+v", k)
	}
	if k := got["acme/web"]; k.By != "priya" || !k.At.Equal(at) {
		t.Fatalf("acme/web = %+v", k)
	}
}
