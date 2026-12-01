package main

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"math"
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
	mu     sync.Mutex
	quotes map[string]libraryRecallQuote
	run    sync.Mutex
}

type libraryRecallQuote struct {
	estimate          appwire.RecallEstimate
	input             [32]byte
	rates             catalog.TextRates
	provider, address string
	keyDigest         [32]byte
}

func (b *appBackend) recallInput(p appwire.RecallRequest) ([]knowledge.RecallSection, []byte, error) {
	var sections []knowledge.RecallSection
	for _, id := range p.Scope.Pages {
		page, err := b.KnowledgeRead(id)
		if err != nil {
			return nil, nil, err
		}
		sections = append(sections, knowledge.LibraryRecallSections(id, page.Sections)...)
	}
	raw, err := knowledge.RecallPayload(p, sections)
	if err != nil {
		return nil, nil, appwire.Errorf(appwire.CodeBadParams, "%s", err)
	}
	return sections, raw, nil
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
	rates, known := roleDraftRates(settings, cc)
	if !known {
		return settings, cc, rates, appwire.Errorf(appwire.CodeModelNotAllowed, "the Library model has no available price")
	}
	return settings, cc, rates, nil
}

func (b *appBackend) KnowledgeRecallEstimate(p appwire.RecallRequest) (appwire.RecallEstimate, error) {
	_, raw, err := b.recallInput(p)
	if err != nil {
		return appwire.RecallEstimate{}, err
	}
	_, cc, rates, err := b.recallRoute()
	if err != nil {
		return appwire.RecallEstimate{}, err
	}
	usd := knowledge.RecallPrice(raw, rates)
	if usd < 0 || math.IsNaN(usd) || math.IsInf(usd, 0) {
		return appwire.RecallEstimate{}, appwire.Errorf(appwire.CodeModelNotAllowed, "the Library model has no valid price")
	}
	now := b.now()
	estimate := appwire.RecallEstimate{Quote: rand.Text(), Model: cc.Model, USD: usd, ExpiresAt: now.Add(2 * time.Minute)}
	state := &b.knowledgeRecall
	state.mu.Lock()
	defer state.mu.Unlock()
	if state.quotes == nil {
		state.quotes = map[string]libraryRecallQuote{}
	}
	for id, q := range state.quotes {
		if !now.Before(q.estimate.ExpiresAt) {
			delete(state.quotes, id)
		}
	}
	if len(state.quotes) >= 32 {
		return appwire.RecallEstimate{}, appwire.Errorf(appwire.CodeConflict, "too many pending Library quotes")
	}
	state.quotes[estimate.Quote] = libraryRecallQuote{estimate: estimate, input: sha256.Sum256(raw), rates: rates, provider: cc.SourceID, address: cc.BaseURL, keyDigest: sha256.Sum256([]byte(cc.APIKey))}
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
	state.mu.Lock()
	q, ok := state.quotes[p.Quote]
	delete(state.quotes, p.Quote)
	state.mu.Unlock()
	stale := appwire.Errorf(appwire.CodeConflict, "get a fresh Library estimate for this question and these pages")
	if !ok || !b.now().Before(q.estimate.ExpiresAt) {
		return out, stale
	}
	sections, raw, err := b.recallInput(p.RecallRequest)
	if err != nil {
		return out, err
	}
	if sha256.Sum256(raw) != q.input {
		return out, stale
	}
	settings, cc, rates, err := b.recallRoute()
	if err != nil {
		return out, err
	}
	if cc.Model != q.estimate.Model || cc.SourceID != q.provider || cc.BaseURL != q.address || sha256.Sum256([]byte(cc.APIKey)) != q.keyDigest ||
		rates.Input > q.rates.Input || rates.Output > q.rates.Output || rates.Request > q.rates.Request {
		return out, stale
	}
	cc.OverflowOnPlanPause = false
	previousGate := cc.RouteGate
	var sent atomic.Bool
	cc.RouteGate = func(ctx context.Context, model, tag string) error {
		now := b.now()
		if model != cc.Model || !now.Before(q.estimate.ExpiresAt) || !sent.CompareAndSwap(false, true) {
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
		if spent+q.estimate.USD > cap {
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
	ctx = provider.WithoutStream(provider.WithCallTag(ctx, "auxiliary"))
	ctx, record := factoryAIAccounting(ctx, settings, cc.Model, "knowledge.recall", nil)
	state.run.Lock()
	response, err := client.CompleteWithMessages(ctx, []ai.Message{judgeMessage("system", knowledge.ScopedRecallPrompt), judgeMessage("user", string(raw))},
		ai.WithMaxTokens(knowledge.ScopedRecallTokens), ai.WithTemperature(0), ai.WithJSONMode())
	record(response)
	state.run.Unlock()
	if err != nil {
		return out, appwire.Errorf(appwire.CodeEngine, "Library recall could not complete: %s", redact.Secrets(plainWords(err.Error())))
	}
	if response == nil || response.Model != cc.Model {
		return out, appwire.Errorf(appwire.CodeEngine, "the quoted model did not return a Library answer")
	}
	out, err = knowledge.DecodeRecallResult(response.Text(), response.Model, sections)
	if err != nil {
		return out, appwire.Errorf(appwire.CodeEngine, "%s", err)
	}
	return out, nil
}
