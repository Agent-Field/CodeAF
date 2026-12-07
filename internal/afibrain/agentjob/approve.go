package agentjob

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"

	ab "github.com/Agent-Field/codeaf/internal/afibrain"
	"github.com/Agent-Field/codeaf/internal/afibrain/store"
)

// ActionSteer is the action type a yes to a loosening steer records on the
// trust ladder.
const ActionSteer = "agent_steer"

// Approve is the person's answer to a steer that waited for them
// (ErrNeedsApproval). This call is their explicit yes, or their "not now":
//
//   - yes applies exactly the proposal they were shown to the Automation,
//     over the revision it was proposed against, posts the change line and
//     records one approval of ActionSteer (the ladder moves one rung at a
//     time, never skipping). It still refuses a budget past MaxBudgetUSD.
//   - no settles the change as declined and posts nothing; the same
//     proposal is not asked again.
//
// A pending change already settled, or made against an Automation that has
// changed since, is store.ErrStale. One of another channel or scope is
// store.ErrNotFound.
func (j *Jobs) Approve(ctx context.Context, scope ab.Scope, channelID, pendingID string, approve bool) (string, error) {
	ch, cur, err := j.channel(ctx, scope, channelID)
	if err != nil {
		return "", err
	}
	p, err := j.d.Store.GetPending(ctx, scope, pendingID)
	if err != nil {
		return "", err
	}
	if p.ChannelID != ch.ID {
		return "", store.ErrNotFound
	}
	if p.Status != store.PendingOpen {
		return "", fmt.Errorf("%w: that change was already answered", store.ErrStale)
	}
	if !approve {
		_, err := j.d.Store.SettlePending(ctx, scope, p.ID, store.PendingDeclined)
		return "", err
	}
	if j.d.Automations == nil {
		return "", errors.New("afibrain: agent channels are off")
	}
	var proposed ab.AgentJob
	if err := json.Unmarshal(p.Proposed, &proposed); err != nil {
		return "", fmt.Errorf("afibrain: the pending change did not read: %w", err)
	}
	if proposed.BudgetUSD > MaxBudgetUSD || math.IsNaN(proposed.BudgetUSD) {
		return "", fmt.Errorf("afibrain: a budget of %s a month is over the %s cap", usd(proposed.BudgetUSD), usd(MaxBudgetUSD))
	}
	// What the person said yes to may act alone; check would hold it to the
	// sentence the channel was made from, which did not grant it.
	alone := clean(proposed.MayAlone)
	next, err := j.check(ctx, proposed)
	if err != nil {
		return "", err
	}
	next.MayAlone, next.AutomationID, next.Sentence, next.Job = alone, cur.AutomationID, cur.Sentence, cur.Job
	a, err := j.d.Automations.Get(cur.AutomationID)
	if err != nil {
		return "", fmt.Errorf("afibrain: the automation: %w", err)
	}
	if a.Revision != p.BaseRev {
		if _, err := j.d.Store.SettlePending(ctx, scope, p.ID, store.PendingStale); err != nil && !errors.Is(err, store.ErrStale) {
			return "", err
		}
		return "", fmt.Errorf("%w: #%s changed since that was asked", store.ErrStale, ch.Title)
	}
	// Claim the answer first, so two yeses apply it once.
	if _, err := j.d.Store.SettlePending(ctx, scope, p.ID, store.PendingApproved); err != nil {
		return "", err
	}
	line, err := j.apply(ctx, scope, ch, *cur, next, a)
	if err != nil && line == "" {
		if rerr := j.d.Store.ReopenPending(ctx, scope, p.ID); rerr != nil {
			return "", errors.Join(err, rerr)
		}
		return "", err
	}
	if _, terr := j.d.Store.RecordApproval(ctx, scope, ActionSteer, false); terr != nil {
		return line, errors.Join(err, terr)
	}
	return line, err
}
