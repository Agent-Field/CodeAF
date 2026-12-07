package main

// ── codeaf app: THE FACTORY'S OWN RULES ─────────────────────────────────────
//
// The engine's half of appwire.FactoryRulesKeeper. The read is one GET of
// /v1/rules; the write is ONE PUT of the same route, spelled here as a
// constant, with a body of exactly the three lists, so nothing else can be
// sent. Only the operator may write, and the refusal is made here, in words,
// before anything leaves (the factory would answer 403, which can read as
// "signed out").
//
// A WRITE IS SENT ONCE, never retried. Only a refusal carrying the phase
// marker (api.PhaseHeader) proves nothing was saved; any other failure is
// appwire.CodeUncertain, and factory.rules says what the factory kept.

import (
	"context"
	"encoding/json"
	"maps"
	"net/http"

	"github.com/Agent-Field/codeaf/internal/appwire"
	"github.com/Agent-Field/codeaf/internal/factory"
)

var _ appwire.FactoryRulesKeeper = (*appBackend)(nil)

const appFactoryRulesRoute = "/v1/rules"

func (b *appBackend) FactoryRules(ctx context.Context, id string) (appwire.FactoryRules, error) {
	var kept factory.KeptRules
	if err := b.factoryHub().read(ctx, id, appFactoryRulesRoute, appFactorySmall, &kept); err != nil {
		return appwire.FactoryRules{}, err
	}
	clean, err := kept.HouseRules.Clean()
	if err != nil {
		return appwire.FactoryRules{}, appwire.Errorf(appwire.CodeEngine, "the factory sent rules this app cannot read")
	}
	return appwire.FactoryRules{Factory: id, Rules: clean, RulesChange: kept.RulesChange}, nil
}

func (b *appBackend) FactoryRulesSet(ctx context.Context, p appwire.FactoryRulesSetParams) (appwire.FactoryRules, error) {
	none := appwire.FactoryRules{}
	p, clean, err := appwire.CheckRulesSet(p)
	if err != nil {
		return none, err
	}
	h := b.factoryHub()
	release, err := h.claimAdmin(p.Factory)
	if err != nil {
		return none, err
	}
	defer release()
	who, err := b.heldWho(ctx, p.Factory)
	if err != nil {
		return none, err
	}
	if !who.me.Operator {
		return none, appwire.Errorf(appwire.CodeForbidden, "only the operator can change the factory's rules")
	}
	if !h.callerIs(p.Factory, who.token) {
		return none, appwire.Errorf(appwire.CodeConflict, "the sign-in changed while this was loading; try again")
	}
	// THE ADAPT WORD IS SENT ONLY WHEN IT WAS ASKED, "" included: omitted, the
	// factory keeps its word as it is.
	body := struct {
		Rules    []string            `json:"rules"`
		AskFirst []string            `json:"ask_first"`
		Never    []string            `json:"never"`
		Adapt    *string             `json:"adapt,omitempty"`
		Start    *bool               `json:"start_on_its_own,omitempty"`
		Labels   *[]string           `json:"start_labels,omitempty"`
		Approver *string             `json:"approver,omitempty"`
		Pass     *string             `json:"pass,omitempty"`
		Approve  *map[string]string  `json:"approvers,omitempty"`
		Expect   *factory.HouseRules `json:"expect,omitempty"`
		StepPass *map[string]string  `json:"step_pass,omitempty"`
		AtBudget *string             `json:"at_budget,omitempty"`
		// Merge is sent only when it was asked; {} clears the conditions.
		Merge *factory.MergeConditions `json:"merge,omitempty"`
	}{clean.Rules, clean.AskFirst, clean.Never, p.Adapt, p.StartOnItsOwn, nil, nil, nil, nil, p.Expect, nil, nil, nil}
	// The step pass is sent only when asked, cleaned, {} included.
	if p.StepPass != nil {
		steps := map[string]string{}
		maps.Copy(steps, clean.StepPass)
		body.StepPass = &steps
	}
	// The approver and pass rule are sent only when asked, cleaned, "" included.
	if p.Approver != nil {
		body.Approver = &clean.Approver
	}
	if p.Pass != nil {
		body.Pass = &clean.Pass
	}
	if p.Approvers != nil {
		approvers := map[string]string{}
		maps.Copy(approvers, clean.Approvers)
		body.Approve = &approvers
	}
	if p.AtBudget != nil {
		word := clean.AtBudget
		body.AtBudget = &word
	}
	if p.Merge != nil {
		merge := factory.MergeConditions{}
		if clean.Merge != nil {
			merge = *clean.Merge
		}
		body.Merge = &merge
	}
	if p.StartLabels != nil {
		labels := append([]string{}, clean.StartLabels...)
		body.Labels = &labels
	}
	r, err := h.linkDo(ctx, who, http.MethodPut, appFactoryRulesRoute, body, appFactorySmall)
	switch {
	case err == errLinkNotSent:
		return none, appwire.Errorf(appwire.CodeUnreachable, "the factory is not answering; nothing was changed")
	case err != nil:
		return none, rulesUncertain()
	}
	if !h.callerIs(p.Factory, who.token) {
		return none, appwire.Errorf(appwire.CodeUncertain, "the sign-in changed while this was saving, and the result is not known; read the rules before trying again")
	}
	if r.provedNoWrite() {
		if r.status == http.StatusConflict {
			return none, appwire.Errorf(appwire.CodeStale, "the factory's rules changed since they were read; nothing was changed")
		}
		return none, linkRefusal(r, "the factory refused these rules")
	}
	if r.status != http.StatusOK {
		return none, rulesUncertain()
	}
	var saved struct {
		factory.KeptRules
		StoppedJobs *int `json:"stopped_jobs"`
	}
	if r.bodyBad || json.Unmarshal(r.body, &saved) != nil {
		return none, rulesUncertain()
	}
	clean, err = saved.HouseRules.Clean()
	if err != nil {
		return none, rulesUncertain()
	}
	h.touch(p.Factory)
	return appwire.FactoryRules{Factory: p.Factory, Rules: clean, RulesChange: saved.RulesChange, StoppedJobs: saved.StoppedJobs}, nil
}

func rulesUncertain() error {
	return appwire.Errorf(appwire.CodeUncertain, "the factory did not confirm the change; it may have happened, so read the rules before trying again")
}
