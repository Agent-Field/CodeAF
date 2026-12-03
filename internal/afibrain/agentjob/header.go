package agentjob

import (
	"context"
	"errors"
	"fmt"
	"time"

	ab "github.com/Agent-Field/codeaf/internal/afibrain"
	"github.com/Agent-Field/codeaf/internal/afibrain/wire"
	"github.com/Agent-Field/codeaf/internal/automation"
)

// Header reads an agent channel's header: Job · Sources · Next run · Trust ·
// Spend. Sources and Missing are read against what is connected now; the
// next run, trust and spend come from the Automation and its runs. A channel
// no agent job backs answers nil, nil.
func (j *Jobs) Header(ctx context.Context, scope ab.Scope, channelID string) (*wire.AgentHeader, error) {
	_, job, err := j.channel(ctx, scope, channelID)
	if errors.Is(err, ErrNotAgent) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	h := &wire.AgentHeader{Job: job.Job, Summary: job.Summary, BudgetUSD: job.BudgetUSD,
		Trust: string(automation.TrustAsksFirst)}
	h.Sources, h.Missing = splitConnected(append(append([]string(nil), job.Sources...), job.Missing...), j.d.Connected(ctx))
	if h.Sources == nil {
		h.Sources = []string{}
	}
	if j.d.Automations == nil {
		return h, nil
	}
	a, err := j.d.Automations.Get(job.AutomationID)
	if err != nil {
		return nil, fmt.Errorf("afibrain: the automation: %w", err)
	}
	if !a.Next.IsZero() && (a.Status == automation.StatusActive || a.Status == "") {
		next := a.Next
		h.NextRunAt = &next
	}
	h.Trust = string(automation.TrustTrusted)
	if a.Trust != "" {
		h.Trust = string(a.Trust)
	}
	h.Approved = a.Approved
	runs, err := j.d.Automations.Runs(a.ID, automation.KeepRuns)
	if err != nil {
		return nil, err
	}
	h.SpendMonthUSD = spentThisMonth(runs, j.d.Now())
	return h, nil
}

// spentThisMonth adds up what runs cost in now's calendar month.
func spentThisMonth(runs []automation.Run, now time.Time) float64 {
	y, m, _ := now.Date()
	start := time.Date(y, m, 1, 0, 0, 0, 0, now.Location())
	total := 0.0
	for _, r := range runs {
		at := r.Finished
		if at.IsZero() {
			at = r.Started
		}
		if at.IsZero() {
			at = r.Due
		}
		if !at.Before(start) {
			total += r.USD
		}
	}
	return total
}
