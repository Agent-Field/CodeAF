package main

import (
	"context"
	"strings"

	"github.com/Agent-Field/codeaf/internal/appwire"
	"github.com/Agent-Field/codeaf/internal/session"
)

func (b *appBackend) RerunTaskPart(p appwire.TaskPartRetryParams, estimate bool) (appwire.TaskPartRetryResult, error) {
	var out appwire.TaskPartRetryResult
	agent, local, ok := appSplitID(p.ID)
	if !ok {
		return out, appwire.Errorf(appwire.CodeBadParams, "name the run's task ID")
	}
	part := p.PartID
	if strings.Contains(part, ":") {
		owner, id, ok := appSplitID(part)
		if !ok || owner != agent {
			return out, appwire.Errorf(appwire.CodeBadParams, "the part must belong to the run's agent")
		}
		part = id
	}
	a, err := b.find(agent)
	if err != nil {
		return out, err
	}
	a.gate.Lock()
	defer a.gate.Unlock()
	_, live, err := b.heldLiveLocked(a)
	if err != nil {
		return out, err
	}
	if err := b.workAllowed(a); err != nil {
		return out, err
	}
	got, err := live.conn.Conv.TaskRoutingAct(context.Background(), local, session.TaskRoutingAction{
		PartRetry: &session.TaskPartRetry{PartID: part, Revision: p.Revision, QuoteID: p.QuoteID, CapUSD: p.CapUSD, Estimate: estimate},
	})
	if err != nil {
		return out, appRoutingError(err)
	}
	r := got.Part
	if r == nil {
		return out, appwire.Errorf(appwire.CodeEngine, "the engine returned no part retry receipt")
	}
	out = appwire.TaskPartRetryResult{Revision: r.Revision, Model: r.Model, USD: r.USD, QuoteID: r.QuoteID, Siblings: []appwire.TaskPartOutcome{}}
	if !r.ExpiresAt.IsZero() {
		out.ExpiresAt = &r.ExpiresAt
	}
	if r.Attempt != 0 {
		out.Attempt = appTaskID(agent, r.Attempt)
	}
	for _, s := range r.Siblings {
		out.Siblings = append(out.Siblings, appwire.TaskPartOutcome{ID: agent + ":" + s.ID, State: s.State, Result: s.Result, Error: s.Error})
	}
	return out, nil
}
