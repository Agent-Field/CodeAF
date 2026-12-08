package main

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/Agent-Field/agentfield/sdk/go/ai"
	"github.com/Agent-Field/codeaf/internal/appwire"
	"github.com/Agent-Field/codeaf/internal/catalog"
	"github.com/Agent-Field/codeaf/internal/config"
	"github.com/Agent-Field/codeaf/internal/knowledge"
	"github.com/Agent-Field/codeaf/internal/provider"
	"github.com/Agent-Field/codeaf/internal/redact"
)

type appKnowledgeRecall struct {
	quotes    knowledge.RecallQuotes
	transport *http.Client
	run       sync.Mutex
}

func (b *appBackend) recallInput(p appwire.RecallRequest) ([]knowledge.RecallSection, []byte, map[string]knowledge.PageDetail, error) {
	var sections []knowledge.RecallSection
	pages := map[string]knowledge.PageDetail{}
	for _, id := range p.Scope.Pages {
		page, err := b.KnowledgeRead(id)
		if err != nil {
			return nil, nil, nil, err
		}
		pages[id] = page
		sections = append(sections, knowledge.LibraryRecallSections(id, page.Sections)...)
	}
	raw, err := knowledge.RecallPayload(p, sections)
	if err != nil {
		return nil, nil, nil, appwire.Errorf(appwire.CodeBadParams, "%s", err)
	}
	return sections, raw, pages, nil
}

// citeOrigins names where each citation's words came from, and the chat or
// job they are in by the title this engine knows it by.
func (b *appBackend) citeOrigins(out *appwire.RecallResult, pages map[string]knowledge.PageDetail) {
	knowledge.CiteOrigins(out, pages)
	b.locked(func() {
		for i := range out.Citations {
			c := &out.Citations[i]
			if c.OriginTitle != "" || (c.OriginKind != "chat" && c.OriginKind != "job") {
				continue
			}
			if a := b.agents[c.Origin]; a != nil {
				c.OriginTitle = strings.TrimSpace(a.view.Title)
			}
		}
	})
}

func (b *appBackend) recallRoute() (config.Config, provider.Config, catalog.TextRates, error) {
	settings, err := b.roleBuildSettings()
	if err != nil {
		return settings, provider.Config{}, catalog.TextRates{}, err
	}
	model, err := roleBuildRoute(settings, config.KnowledgeModelAt(b.profileDir, settings.Model))
	if err != nil {
		return settings, provider.Config{}, catalog.TextRates{}, err
	}
	cc := settings.ClientConfig(model)
	if b.knowledgeRecall.transport != nil {
		cc.HTTPClient = b.knowledgeRecall.transport
	}
	rates, known := roleDraftRates(settings, cc)
	if !known {
		return settings, cc, rates, appwire.Errorf(appwire.CodeModelNotAllowed, "the Library model has no available price")
	}
	return settings, cc, rates, nil
}

func (b *appBackend) KnowledgeRecallEstimate(p appwire.RecallRequest) (appwire.RecallEstimate, error) {
	_, raw, _, err := b.recallInput(p)
	if err != nil {
		return appwire.RecallEstimate{}, err
	}
	_, cc, rates, err := b.recallRoute()
	if err != nil {
		return appwire.RecallEstimate{}, err
	}
	estimate, err := b.knowledgeRecall.quotes.Issue("", b.now(), cc, rates, raw)
	if errors.Is(err, knowledge.ErrRecallQuoteLimit) {
		return estimate, appwire.Errorf(appwire.CodeConflict, "%s", err)
	}
	if err != nil {
		return estimate, appwire.Errorf(appwire.CodeModelNotAllowed, "%s", err)
	}
	return estimate, nil
}

func (b *appBackend) KnowledgeRecallApproved(p appwire.RecallApproval) (appwire.RecallResult, error) {
	var out appwire.RecallResult
	if !p.Approve || p.Quote == "" {
		return out, appwire.Errorf(appwire.CodeBadParams, "approve a Library recall estimate first")
	}
	if err := b.pairingWorkRefusal(); err != nil {
		return out, err
	}
	state := &b.knowledgeRecall
	q, ok := state.quotes.Take(p.Quote, "", b.now())
	stale := appwire.Errorf(appwire.CodeConflict, "get a fresh Library estimate for this question and these pages")
	if !ok {
		return out, stale
	}
	sections, raw, pages, err := b.recallInput(p.RecallRequest)
	if err != nil {
		return out, err
	}
	if !q.ForInput(raw) {
		return out, stale
	}
	settings, cc, rates, err := b.recallRoute()
	if err != nil {
		return out, err
	}
	if !q.ForRoute(cc, rates) {
		return out, stale
	}
	cc.OverflowOnPlanPause = false
	previousGate := cc.RouteGate
	var sent atomic.Bool
	cc.RouteGate = func(ctx context.Context, model, tag string) error {
		now := b.now()
		if model != cc.Model || !now.Before(q.Estimate.ExpiresAt) || !sent.CompareAndSwap(false, true) {
			return errors.New("approval covers one request on the quoted model before expiry")
		}
		if previousGate != nil {
			if err := previousGate(ctx, model, tag); err != nil {
				return err
			}
		}
		cap, err := b.dayCap(now)
		if err != nil || cap <= 0 {
			return err
		}
		spent, err := b.spentTodayChecked(now)
		if err != nil {
			return err
		}
		if spent+q.Estimate.USD > cap {
			return errors.New("recall exceeds your remaining daily spending limit")
		}
		return nil
	}
	client, err := provider.NewClient(cc)
	if err != nil {
		return out, libraryError(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	ctx = provider.WithQuoteBudget(provider.WithCallTag(ctx, "auxiliary"), q.Budget(rates))
	if effort, ok := provider.ParseEffort(config.KnowledgeEffortAt(b.profileDir)); ok && effort != provider.EffortNone {
		ctx = provider.WithConfiguredReasoningEffort(ctx, effort)
	} else {
		// The quote limits completion tokens. A reasoning model's default
		// can spend that entire allowance before it emits any answer.
		ctx = provider.WithRequiredReasoningEffort(ctx, provider.EffortOff)
	}
	ctx, record := factoryAIAccounting(ctx, settings, cc.Model, "knowledge.recall", nil)
	state.run.Lock()
	defer state.run.Unlock()
	response, err := client.CompleteWithMessages(ctx, []ai.Message{judgeMessage("system", knowledge.ScopedRecallPrompt), judgeMessage("user", string(raw))},
		ai.WithMaxTokens(knowledge.ScopedRecallTokens), ai.WithTemperature(0), ai.WithJSONMode())
	record(response)
	var overrun *provider.QuoteOverrun
	if errors.As(err, &overrun) {
		return out, &appwire.Error{Code: appwire.CodeQuoteOverrun, Message: overrun.Error(), Detail: overrun}
	}
	if provider.IsQuoteRefusal(err) {
		return out, appwire.Errorf(appwire.CodeConflict, "%s", err)
	}
	if err != nil {
		return out, appwire.Errorf(appwire.CodeEngine, "Library recall could not complete: %s", redact.Secrets(plainWords(err.Error())))
	}
	if response == nil || !afiQuotedModel(settings, cc.Model, response.Model) {
		return out, appwire.Errorf(appwire.CodeEngine, "the quoted model did not return a Library answer")
	}
	out, err = knowledge.DecodeRecallResult(response.Text(), response.Model, sections)
	if err != nil {
		return out, appwire.Errorf(appwire.CodeEngine, "%s", err)
	}
	b.citeOrigins(&out, pages)
	return out, nil
}
