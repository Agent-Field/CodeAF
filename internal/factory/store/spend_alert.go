package store

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
)

// spendAlertsFile keeps the days a repository's spend reached its alert share
// ([factory.Spending.RepoDailyAlertPct]).
const spendAlertsFile = "spend-alerts.json"

// spendAlertsKept is how many crossings the file keeps, newest last.
const spendAlertsKept = 200

// SpendAlert is a crossing as the factory records it.
type SpendAlert = factory.SpendAlert

// SpendAlerts are the crossings recorded for day (2006-01-02, UTC).
func (st *Store) SpendAlerts(day string) ([]SpendAlert, error) {
	all, err := st.spendAlerts()
	var out []SpendAlert
	for _, a := range all {
		if a.Day == day {
			out = append(out, a)
		}
	}
	return out, err
}

func (st *Store) spendAlerts() ([]SpendAlert, error) {
	var all []SpendAlert
	raw, err := os.ReadFile(filepath.Join(st.root, spendAlertsFile))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if json.Unmarshal(raw, &all) != nil {
		return nil, errors.New("the factory's spend alerts cannot be read")
	}
	return all, nil
}

// noteSpendAlert records the day's crossing when a write adds spend placed
// today to a repository whose alert share is set and not yet reached today.
func (st *Store) noteSpendAlert(before, after factory.Item) {
	now := st.now().UTC()
	y, m, d := now.Date()
	today := time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
	tomorrow := today.AddDate(0, 0, 1)
	usd, in := factory.SpentIn(after, today, tomorrow)
	was, wasIn := factory.SpentIn(before, today, tomorrow)
	if !in || (wasIn && usd <= was) {
		return
	}
	repo := strings.ToLower(factory.RepoOf(after))
	policy, err := st.Spending()
	if err != nil || repo == "" {
		return
	}
	pct, limit := policy.RepoDailyAlertPct[repo], policy.RepoDailyCapsUSD[repo]
	if pct <= 0 || limit <= 0 {
		return
	}
	day := today.Format(time.DateOnly)
	_ = st.underLock(filepath.Join(st.root, "spend-alerts.lock"), func() error {
		all, err := st.spendAlerts()
		if err != nil {
			return err
		}
		for _, a := range all {
			if a.Repo == repo && a.Day == day {
				return nil
			}
		}
		items, err := st.ListReadOnly()
		if err != nil {
			return err
		}
		var spent float64
		for _, it := range items {
			if strings.ToLower(factory.RepoOf(it)) != repo {
				continue
			}
			if usd, in := factory.SpentIn(it, today, tomorrow); in {
				spent += usd
			}
		}
		if spent < limit*float64(pct)/100 {
			return nil
		}
		all = append(all, SpendAlert{Repo: repo, Day: day, At: now, SpentUSD: spent, CapUSD: limit, Pct: pct})
		if len(all) > spendAlertsKept {
			all = all[len(all)-spendAlertsKept:]
		}
		raw, err := json.Marshal(all)
		if err != nil {
			return err
		}
		return writeAtomic(filepath.Join(st.root, spendAlertsFile), append(raw, '\n'))
	})
}
