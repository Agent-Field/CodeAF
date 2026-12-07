package store_test

import (
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/store"
)

// THE FACTORY NOTES WHEN A REPOSITORY'S SPEND REACHES ITS ALERT SHARE. With a
// $10 daily cap and "tell me at 80%", a job write that brings today's spend
// on that repository to $8 or more records one alert for the day, with what
// was spent; spend below it, or on a repository without an alert, records
// nothing, and more spend the same day does not record it twice.
func TestTheFactoryNotesWhenARepositoryReachesItsDailyAlert(t *testing.T) {
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.ChangeSpending(func(s *factory.Spending) error {
		s.RepoDailyCapsUSD = map[string]float64{"acme/api": 10, "acme/web": 10}
		s.RepoDailyAlertPct = map[string]int{"acme/api": 80}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	spend := func(repo string, usd float64) {
		it, err := st.Create(factory.Item{Kind: factory.KindIssue, Title: "t", Repo: repo})
		if err != nil {
			t.Fatal(err)
		}
		if err := st.Update(it.ID, func(it *factory.Item) error {
			it.Stream = &factory.Stream{Started: now, Spent: usd}
			return nil
		}); err != nil {
			t.Fatal(err)
		}
	}
	today := now.Format(time.DateOnly)
	spend("acme/api", 5)
	spend("acme/web", 9.5)
	if got, _ := st.SpendAlerts(today); len(got) != 0 {
		t.Fatalf("below the share, or no alert: %+v", got)
	}
	spend("acme/api", 3.5)
	spend("acme/api", 1)
	got, err := st.SpendAlerts(today)
	if err != nil || len(got) != 1 || got[0].Repo != "acme/api" || got[0].Pct != 80 || got[0].CapUSD != 10 || got[0].SpentUSD < 8 {
		t.Fatalf("alerts %+v, %v", got, err)
	}
}
