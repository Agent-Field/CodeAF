package run

import (
	"context"
	ab "github.com/Agent-Field/codeaf/internal/afibrain"
	"github.com/Agent-Field/codeaf/internal/afibrain/channels"
	"github.com/Agent-Field/codeaf/internal/afibrain/store"
	"github.com/Agent-Field/codeaf/internal/afibrain/triage"
)

// rules runs the free filter. Mail the bulk rule would drop gets a second
// look with the sender's Relationship, read from the signal store (no model
// call): bulk mail from a sender you know reaches triage.
func (r *Runner) rules(ctx context.Context, scope ab.Scope, sig ab.Signal) (triage.RuleVerdict, error) {
	v := triage.Rules(sig)
	if !v.Drop || v.Reason != triage.ReasonBulk {
		return v, nil
	}
	rel, err := r.relationship(ctx, scope, sig)
	if err != nil {
		return v, err
	}
	return triage.RulesWith(sig, rel), nil
}

// relationship is what you have with the sender's domain, from the mail
// before this one: Known when the domain mailed you outside a list and the
// rules kept it (a person, an account or billing mail; not bot chatter or
// promotions) or you wrote to it, Paying when it sent you a receipt.
func (r *Runner) relationship(ctx context.Context, scope ab.Scope, sig ab.Signal) (triage.Relationship, error) {
	var rel triage.Relationship
	if len(sig.Actors) == 0 {
		return rel, nil
	}
	domain := store.AddressDomain(sig.Actors[0])
	if domain == "" {
		return rel, nil
	}
	prior, err := r.d.Store.MailWithDomain(ctx, scope, domain, sig.OccurredAt)
	if err != nil {
		return rel, err
	}
	for _, p := range prior {
		if p.ID == sig.ID || len(p.Actors) == 0 {
			continue
		}
		switch {
		case store.AddressDomain(p.Actors[0]) == domain:
			rel.Paying = rel.Paying || triage.IsReceipt(p)
			rel.Known = rel.Known || !triage.IsBulk(p) && !triage.Rules(p).Drop
		case fromYou(p):
			rel.Known = true // you wrote to the domain
		}
	}
	return rel, nil
}

// fromYou reports mail you sent: its sender is the mailbox's owner.
func fromYou(sig ab.Signal) bool {
	from := channels.ActorAddress(sig.Actors[0])
	owner := channels.ActorAddress(sig.Owner)
	return from == "me" || owner != "" && from == owner
}
