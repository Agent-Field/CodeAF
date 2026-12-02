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

func TestSpendingAlertingNamesCappedReposPastTheirPercent(t *testing.T) {
	s := Spending{
		RepoDailyCapsUSD:  map[string]float64{"acme/api": 10, "acme/web": 10},
		RepoDailyAlertPct: map[string]int{"acme/api": 80, "acme/web": 80, "acme/docs": 50},
	}
	got := s.Alerting(map[string]float64{"acme/api": 8, "acme/web": 7.9, "acme/docs": 100})
	if len(got) != 1 || got[0] != "acme/api" {
		t.Fatalf("Alerting = %v, want only acme/api (docs has no cap)", got)
	}
	if err := (Spending{RepoDailyAlertPct: map[string]int{"acme/api": 100}}).Check(); err == nil {
		t.Fatal("a 100 percent alert was kept")
	}
}
