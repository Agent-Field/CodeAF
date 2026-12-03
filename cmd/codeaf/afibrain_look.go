package main

import (
	"context"
	"errors"
	"sync"

	"github.com/Agent-Field/codeaf/internal/afibrain/agentjob"
	"github.com/Agent-Field/codeaf/internal/afibrain/store"
	"github.com/Agent-Field/codeaf/internal/automation"
)

// afiClockLooks are the clock's own look tools: "afi.signals", the look of
// an Afi agent watch, reads the signals the brain already ingested
// (agentjob.LookSignals). The brain's store is opened on the first such
// look, so a clock with no agent watch never touches it; the answer closes
// it. With the brain off (CODEAF_AFI_BRAIN=0) there are none.
func afiClockLooks(getenv func(string) string) (map[string]automation.LookFunc, func()) {
	if afiOff(getenv) {
		return nil, func() {}
	}
	var (
		once sync.Once
		mu   sync.Mutex
		st   *store.Store
		jobs *agentjob.Jobs
		err  error
	)
	look := func(ctx context.Context, a automation.Automation) (automation.Sight, error) {
		once.Do(func() {
			mu.Lock()
			defer mu.Unlock()
			st, err = store.Open(afiRoot())
			if err == nil {
				jobs = agentjob.New(agentjob.Deps{Store: st})
			}
		})
		if err != nil {
			return automation.Sight{}, errors.New("afibrain: the brain's store could not open")
		}
		return jobs.LookSignals(ctx, a)
	}
	return map[string]automation.LookFunc{agentjob.LookTool: look}, func() {
		mu.Lock()
		defer mu.Unlock()
		if st != nil {
			_ = st.Close()
		}
	}
}
