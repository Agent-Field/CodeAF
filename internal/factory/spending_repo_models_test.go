package factory

import "testing"

func TestSpendingModelForPrefersTheRepositorysOwn(t *testing.T) {
	s := Spending{DefaultModel: "a/base", RepoModels: map[string]string{"acme/api": "b/fast"}}
	if got := s.ModelFor("Acme/API"); got != "b/fast" {
		t.Fatalf("ModelFor(acme/api) = %q", got)
	}
	if got := s.ModelFor("acme/web"); got != "a/base" {
		t.Fatalf("ModelFor(acme/web) = %q", got)
	}
	if err := (Spending{RepoModels: map[string]string{"Acme/API": "b/fast"}}).Check(); err == nil {
		t.Fatal("an uppercase repository key was kept")
	}
	if err := (Spending{RepoModels: map[string]string{"acme/api": ""}}).Check(); err == nil {
		t.Fatal("an empty repository model was kept")
	}
}
