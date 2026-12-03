package serve

import (
	"context"
	"errors"
	"math"
	"net/http"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/Agent-Field/agentfield/sdk/go/ai"
	"github.com/Agent-Field/codeaf/internal/catalog"
	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
	"github.com/Agent-Field/codeaf/internal/factory/store"
	"github.com/Agent-Field/codeaf/internal/knowledge"
	"github.com/Agent-Field/codeaf/internal/provider"
)

type OrgRecallModel func(context.Context, string) (provider.Config, catalog.TextRates, error)

var errOrgRecallMember = errors.New("the organization Library sign-in is no longer current")
var errOrgRecallSpaceLimit = errors.New("the estimate exceeds your remaining My space spending limit")
var errOrgRecallSpendCheck = errors.New("Library recall could not check spending limits")

type orgRecallState struct {
	quotes  knowledge.RecallQuotes
	running sync.Mutex
}

func (h *Handler) orgRecallInput(w http.ResponseWriter, p knowledge.RecallRequest) ([]knowledge.RecallSection, []byte, bool) {
	if len(p.Scope.Pages) == 0 {
		return h.orgWholeRecallInput(w, p)
	}
	if p.Scope.Space != "organization" || len(p.Scope.Pages) > knowledge.RecallPageMost ||
		strings.TrimSpace(p.Question) == "" || len(p.Question) > 4000 {
		h.fail(w, http.StatusUnprocessableEntity, "choose one to eight organization Library pages and enter a question under 4000 bytes")
		return nil, nil, false
	}
	lib, err := h.config.Store.OrgLibrary()
	if h.failed(w, err) {
		return nil, nil, false
	}
	lib = lib.Published()
	var sections []knowledge.RecallSection
	seen := map[string]bool{}
	total := 0
	for _, id := range p.Scope.Pages {
		page, ok := lib[id]
		if !ok {
			h.fail(w, http.StatusNotFound, "Library page not found")
			return nil, nil, false
		}
		if seen[id] {
			h.fail(w, http.StatusUnprocessableEntity, "choose distinct Library pages")
			return nil, nil, false
		}
		seen[id] = true
		total += len(page.Body)
		if total > knowledge.MaxScopedRecallPayload {
			h.fail(w, http.StatusUnprocessableEntity, "select fewer Library pages")
			return nil, nil, false
		}
		sections = append(sections, knowledge.OrgRecallSections(page.ID, page.Body)...)
	}
	raw, err := knowledge.RecallPayload(p, sections)
	if err != nil {
		h.fail(w, http.StatusUnprocessableEntity, err.Error())
		return nil, nil, false
	}
	return sections, raw, true
}

// orgWholeRecallInput is a recall over the whole published Library (D2-L01):
// the pages whose words best meet the question, at most
// [knowledge.RecallPageMost] of them within the payload bound. A held
// learned page is never among them. The choice is the same for the same
// question and Library, so an approved estimate still matches its answer.
func (h *Handler) orgWholeRecallInput(w http.ResponseWriter, p knowledge.RecallRequest) ([]knowledge.RecallSection, []byte, bool) {
	if p.Scope.Space != "organization" || strings.TrimSpace(p.Question) == "" || len(p.Question) > 4000 {
		h.fail(w, http.StatusUnprocessableEntity, "enter a question under 4000 bytes for the organization Library")
		return nil, nil, false
	}
	lib, err := h.config.Store.OrgLibrary()
	if h.failed(w, err) {
		return nil, nil, false
	}
	candidates := make([]knowledge.RecallCandidate, 0, len(lib))
	for _, page := range lib.Published() {
		candidates = append(candidates, knowledge.RecallCandidate{ID: page.ID, Title: page.Title, Body: page.Body, UpdatedAt: page.UpdatedAt})
	}
	var sections []knowledge.RecallSection
	var raw []byte
	read := 0
	for _, page := range knowledge.RankRecallPages(p.Question, candidates) {
		if read == knowledge.RecallPageMost {
			break
		}
		more := append(slices.Clone(sections), knowledge.OrgRecallSections(page.ID, page.Body)...)
		next, err := knowledge.RecallPayload(p, more)
		if err != nil {
			continue
		}
		sections, raw = more, next
		read++
	}
	if read == 0 {
		h.fail(w, http.StatusUnprocessableEntity, "no Library page mentions this yet")
		return nil, nil, false
	}
	return sections, raw, true
}

func (h *Handler) recallViewer(w http.ResponseWriter, r *http.Request) (string, bool) {
	v, ok := h.libraryCaller(w, r)
	if !ok {
		return "", false
	}
	if !h.signedInMember(r, v.Handle) || v.Agent != nil {
		h.fail(w, http.StatusForbidden, "a signed-in person approves Library recall")
		return "", false
	}
	return v.Handle, true
}

func (h *Handler) orgRecallRoute(w http.ResponseWriter, r *http.Request) (provider.Config, catalog.TextRates, bool) {
	key := h.orgModelKey()
	if h.config.OrgRecallModel != nil && key != "" {
		cfg, rates, err := h.config.OrgRecallModel(r.Context(), key)
		if err == nil && cfg.Model != "" {
			return cfg, rates, true
		}
	}
	h.fail(w, http.StatusServiceUnavailable, "the organization Library model is unavailable, disallowed or unpriced")
	return provider.Config{}, catalog.TextRates{}, false
}

func (h *Handler) organizationRecallEstimate(w http.ResponseWriter, r *http.Request) {
	viewer, ok := h.recallViewer(w, r)
	if !ok {
		return
	}
	var p knowledge.RecallRequest
	if !h.decode(w, r, &p, false) {
		return
	}
	_, raw, ok := h.orgRecallInput(w, p)
	if !ok {
		return
	}
	cfg, rates, ok := h.orgRecallRoute(w, r)
	if !ok {
		return
	}
	estimate, err := h.orgRecall.quotes.Issue(viewer, h.clock(), cfg, rates, raw)
	if errors.Is(err, knowledge.ErrRecallQuoteLimit) {
		h.fail(w, http.StatusTooManyRequests, err.Error())
		return
	}
	if err != nil {
		h.fail(w, http.StatusServiceUnavailable, err.Error())
		return
	}
	h.write(w, http.StatusOK, estimate)
}

func (h *Handler) organizationRecallApply(w http.ResponseWriter, r *http.Request) {
	viewer, ok := h.recallViewer(w, r)
	if !ok {
		return
	}
	var p knowledge.RecallApproval
	if !h.decode(w, r, &p, false) {
		return
	}
	if !p.Approve || p.Quote == "" || len(p.Quote) > 128 {
		h.fail(w, http.StatusUnprocessableEntity, "approve a current Library estimate first")
		return
	}
	state := &h.orgRecall
	q, found := state.quotes.Take(p.Quote, viewer, h.clock())
	stale := func() {
		h.fail(w, http.StatusConflict, "get a fresh Library estimate for this question and these pages")
	}
	if !found {
		stale()
		return
	}
	sections, raw, ok := h.orgRecallInput(w, p.RecallRequest)
	if !ok {
		return
	}
	if !q.ForInput(raw) {
		stale()
		return
	}
	cfg, rates, ok := h.orgRecallRoute(w, r)
	if !ok {
		return
	}
	if !q.ForRoute(cfg, rates) {
		stale()
		return
	}
	if !state.running.TryLock() {
		h.fail(w, http.StatusConflict, "another organization Library answer is running")
		return
	}
	defer state.running.Unlock()
	if h.orgSpendRefused(w) {
		return
	}
	space, err := h.ensureSpace(viewer)
	if h.failed(w, err) {
		return
	}
	cfg.OverflowOnPlanPause = false
	previousGate := cfg.RouteGate
	var sent atomic.Bool
	cfg.RouteGate = func(ctx context.Context, model, tag string) error {
		if model != q.Estimate.Model || !h.clock().Before(q.Estimate.ExpiresAt) || !sent.CompareAndSwap(false, true) {
			return errors.New("approval covers one request on the quoted model before expiry")
		}
		if previousGate != nil {
			if err := previousGate(ctx, model, tag); err != nil {
				return err
			}
		}
		if !h.signedInMember(r, viewer) {
			return errOrgRecallMember
		}
		return h.checkOrgRecallSpend(space.ID, q.Estimate.USD)
	}
	client, err := provider.NewClient(cfg)
	if err != nil {
		h.fail(w, http.StatusServiceUnavailable, "the organization Library model could not be opened")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 90*time.Second)
	defer cancel()
	ctx = provider.WithQuoteBudget(provider.WithCallTag(ctx, "auxiliary"), q.Budget(rates))
	var billMu sync.Mutex
	var usd float64
	ctx = provider.WithBilling(ctx, func(b provider.Billed) {
		billMu.Lock()
		defer billMu.Unlock()
		if b.Cost > 0 {
			usd += b.Cost
		} else if b.PromptTokens+b.CompletionTokens > 0 {
			usd += float64(b.PromptTokens)*rates.Input + float64(b.CompletionTokens)*rates.Output + rates.Request
		}
	})
	reply, callErr := client.CompleteWithMessages(ctx, []ai.Message{
		{Role: "system", Content: []ai.ContentPart{{Type: "text", Text: knowledge.ScopedRecallPrompt}}},
		{Role: "user", Content: []ai.ContentPart{{Type: "text", Text: string(raw)}}},
	}, ai.WithMaxTokens(knowledge.ScopedRecallTokens), ai.WithTemperature(0), ai.WithJSONMode())
	billMu.Lock()
	charged := usd
	billMu.Unlock()
	if charged == 0 && reply != nil && reply.Usage != nil {
		usage := reply.Usage
		if usage.Cost != nil {
			charged = *usage.Cost
		} else {
			charged = float64(usage.PromptTokens)*rates.Input + float64(usage.CompletionTokens)*rates.Output + rates.Request
		}
	}
	if charged > 0 && !math.IsNaN(charged) && !math.IsInf(charged, 0) {
		_, err := h.config.Store.AddSpend(space.ID, store.Spend{At: h.clock().UTC().Format(time.RFC3339Nano),
			By: viewer, USD: charged, Chat: "library-recall", Key: "library-recall:" + p.Quote})
		if h.failed(w, err) {
			return
		}
	}
	var overrun *provider.QuoteOverrun
	switch {
	case errors.As(callErr, &overrun):
		h.write(w, http.StatusConflict, map[string]any{"error": overrun.Error(), "reason": "quote_overrun", "quote_overrun": overrun})
		return
	case errors.Is(callErr, errOrgRecallMember):
		h.fail(w, http.StatusForbidden, errOrgRecallMember.Error())
		return
	case errors.Is(callErr, errOrgMonthlyCap):
		h.fail(w, http.StatusPaymentRequired, orgMonthlyCapWords)
		return
	case errors.Is(callErr, errOrgRecallSpaceLimit):
		h.fail(w, http.StatusPaymentRequired, errOrgRecallSpaceLimit.Error())
		return
	case errors.Is(callErr, errOrgRecallSpendCheck):
		h.fail(w, http.StatusServiceUnavailable, errOrgRecallSpendCheck.Error())
		return
	}
	if provider.IsQuoteRefusal(callErr) {
		h.fail(w, http.StatusConflict, callErr.Error())
		return
	}
	if callErr != nil || reply == nil || reply.Model != q.Estimate.Model {
		h.fail(w, http.StatusBadGateway, "the quoted Library model could not complete the answer")
		return
	}
	out, err := knowledge.DecodeRecallResult(reply.Text(), reply.Model, sections)
	if err != nil {
		h.fail(w, http.StatusBadGateway, err.Error())
		return
	}
	// An organization page's words are its person's: each citation names
	// them, as every read of the page does.
	lib, err := h.config.Store.OrgLibrary()
	if h.failed(w, err) {
		return
	}
	lib = lib.Published()
	for i := range out.Citations {
		if page, ok := lib[out.Citations[i].Page]; ok {
			out.Citations[i].By = factory.NormalizeHandle(page.By)
		}
	}
	h.write(w, http.StatusOK, out)
}

func (h *Handler) checkOrgRecallSpend(space string, price float64) error {
	if err := h.checkOrgMonthlyCap(price); err != nil {
		if errors.Is(err, errOrgMonthlyCap) {
			return err
		}
		return errOrgRecallSpendCheck
	}
	settings, err := h.config.Store.MySpaceSettings()
	if err != nil {
		return errOrgRecallSpendCheck
	}
	limit := api.MySpaceLimitDefaultUSD
	if settings.LimitUSD != nil {
		limit = *settings.LimitUSD
	}
	spent, err := h.config.Store.WorkstreamSpendSince(monthStart(h.clock()))
	if err != nil {
		return errOrgRecallSpendCheck
	}
	if spent[space] >= limit || spent[space]+price > limit {
		return errOrgRecallSpaceLimit
	}
	return nil
}
