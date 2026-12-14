package main

import (
	"errors"
	"hash/fnv"
	"sync"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/store"
	"github.com/Agent-Field/codeaf/internal/provider"
)

var factoryQuoteLocks [64]sync.Mutex
var factoryUnsettledQuotes sync.Map

// A job's stages and manager meet the same quote lock on its owning worker.
func modelQuoteForJob(st *store.Store, it factory.Item) *provider.QuoteBudget {
	if it.ModelQuote == nil {
		return nil
	}
	approval := *it.ModelQuote
	key := fnv.New32a()
	_, _ = key.Write([]byte(approval.ID))
	assertCurrent := func(current factory.Item) error {
		if current.ModelQuote == nil || current.ModelQuote.ID != approval.ID || current.Repo != it.Repo {
			return provider.ErrQuoteUnsupported
		}
		return nil
	}
	return &provider.QuoteBudget{
		ID: approval.ID, Model: approval.Model, USD: approval.USD, StrictLimit: true, UseClientRates: true,
		ScopeLock: &factoryQuoteLocks[key.Sum32()%uint32(len(factoryQuoteLocks))],
		LoadSpend: func() (float64, error) {
			if held, ok := factoryUnsettledQuotes.Load(approval.ID); ok {
				return 0, held.(error)
			}
			current, err := st.Get(it.ID)
			if err != nil {
				return 0, err
			}
			if err := assertCurrent(current); err != nil {
				return 0, err
			}
			q := current.ModelQuote
			if q.Hold == factory.QuoteHoldOverrun {
				return 0, provider.ErrQuoteOverrun
			}
			if q.Hold != "" {
				return 0, provider.ErrQuoteUnconfirmed
			}
			return q.Spent(current), nil
		},
		SaveSpend: func(spent float64, hold error) error {
			err := st.Annotate(it.ID, func(current *factory.Item) error {
				if err := assertCurrent(*current); err != nil {
					return err
				}
				q := current.ModelQuote
				q.ChargedUSD = max(q.ChargedUSD, spent)
				switch {
				case errors.Is(hold, provider.ErrQuoteOverrun):
					q.Hold = factory.QuoteHoldOverrun
				case hold == nil && q.Hold == factory.QuoteHoldUnconfirmed:
					q.Hold = ""
				case hold != nil && q.Hold == "":
					q.Hold = factory.QuoteHoldUnconfirmed
				}
				return nil
			})
			if err != nil {
				if hold == nil {
					hold = provider.ErrQuoteUnconfirmed
				}
				factoryUnsettledQuotes.Store(approval.ID, hold)
			}
			return err
		},
	}
}

func (b *stageBudget) ModelQuote() (*provider.QuoteBudget, error) {
	if b.item.ModelQuote == nil || b.floor == nil {
		return nil, nil
	}
	return modelQuoteForJob(b.floor, b.item), nil
}

func (c *jobChat) ModelQuote() (*provider.QuoteBudget, error) {
	for _, st := range c.holders() {
		it, err := st.Get(c.id)
		if err == nil && c.owns(st, it) {
			return modelQuoteForJob(st, it), nil
		}
	}
	return nil, provider.ErrQuoteUnsupported
}

func (c ownedStageBudget) ModelQuote() (*provider.QuoteBudget, error) {
	if owner, ok := c.JobChat.(*jobChat); ok {
		return owner.ModelQuote()
	}
	return nil, nil
}
