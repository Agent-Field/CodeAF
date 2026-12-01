package serve

import (
	"context"
	"errors"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
	"github.com/Agent-Field/codeaf/internal/factory/store"
	"github.com/Agent-Field/codeaf/internal/provider"
)

const dailyFollowSummaryUSD = 0.25

func (h *Handler) summaryInput(w http.ResponseWriter, r *http.Request) (store.FollowSummary, string, string, bool) {
	source, ok := h.summarySource(w, r)
	if !ok {
		return store.FollowSummary{}, "", "", false
	}
	rev, ok := h.ifMatch(w, r)
	if !ok {
		return store.FollowSummary{}, "", "", false
	}
	if rev != source.rev {
		h.taskRefused(w, store.ErrTaskStale)
		return store.FollowSummary{}, "", "", false
	}
	key := h.orgModelKey()
	if !source.viewer.canWrite(source.ws) || source.ws.ArchivedAt != nil ||
		h.config.FollowSummary == nil || h.config.FollowSummaryEstimate == nil || key == "" {
		h.fail(w, http.StatusForbidden, "Summaries need edit access and an enabled model route")
		return store.FollowSummary{}, "", "", false
	}
	if !source.followed {
		h.fail(w, http.StatusNotFound, "Follow this item before generating its summary")
		return store.FollowSummary{}, "", "", false
	}
	q := store.FollowSummary{
		WS: source.ws.ID, Object: source.id, Kind: source.kind, Person: source.viewer.Handle,
		Rev: rev, Version: source.version,
	}
	return q, key, cutRunes(source.text, 1000), true
}

type summaryContent struct {
	ws             factory.OrgWorkstream
	viewer         Viewer
	id, kind, text string
	rev, version   int
	followed       bool
}

func (h *Handler) summarySource(w http.ResponseWriter, r *http.Request) (summaryContent, bool) {
	if r.PathValue("kind") != "" {
		ws, v, obj, ok := h.objectFollowParts(w, r)
		if !ok || h.failed(w, h.loadObjectFollow(ws.ID, v.Handle, &obj)) {
			return summaryContent{}, false
		}
		source := summaryContent{ws: ws, viewer: v, id: obj.ID, kind: obj.Kind, rev: obj.Rev, followed: obj.Following}
		if !source.followed {
			return source, true
		}
		if obj.Kind == "project" {
			source.text = ws.Name + "\n\n" + ws.Purpose
			return source, true
		}
		version, err := strconv.Atoi(r.URL.Query().Get("version"))
		if err != nil || version <= 0 {
			h.fail(w, http.StatusPreconditionRequired, "Supply the saved version whose words should be summarized")
			return summaryContent{}, false
		}
		saved, found, err := h.config.Store.PageVersionAt(ws.ID, obj.page, version)
		if h.failed(w, err) {
			return summaryContent{}, false
		}
		if !found {
			h.taskRefused(w, store.ErrTaskStale)
			return summaryContent{}, false
		}
		if strings.TrimSpace(saved.BodyMD) == "" {
			h.fail(w, http.StatusUnprocessableEntity, "This saved version has no text to summarize")
			return summaryContent{}, false
		}
		source.version, source.text = version, saved.Title+"\n\n"+saved.BodyMD
		return source, true
	}
	ws, v, task, _, ok := h.oneTask(w, r)
	if !ok || !h.followViewer(w, r, v) {
		return summaryContent{}, false
	}
	follows, err := h.config.Store.FollowedTasks(ws.ID, v.Handle)
	if h.failed(w, err) {
		return summaryContent{}, false
	}
	return summaryContent{
		ws: ws, viewer: v, id: task.ID, kind: "task", rev: task.Rev, text: task.Title + "\n\n" + task.Request,
		followed: follows[task.ID],
	}, true
}

func (h *Handler) quoteFollowSummary(w http.ResponseWriter, r *http.Request) {
	q, key, text, ok := h.summaryInput(w, r)
	if !ok {
		return
	}
	var body api.FollowSummaryQuoteRequest
	if !h.decode(w, r, &body, false) {
		return
	}
	if body.Model == "" || !factory.ModelID(body.Model) {
		h.fail(w, http.StatusUnprocessableEntity, "Select a model for the summary")
		return
	}
	if err := h.checkAfiSpend(q.WS, q.Person, true); h.afiSpendPolicyRefused(w, err) || h.failed(w, err) {
		return
	}
	price, err := h.config.FollowSummaryEstimate(r.Context(), key, body.Model, text)
	if err != nil || !validSummaryCost(price) || price > dailyFollowSummaryUSD {
		h.fail(w, http.StatusUnprocessableEntity, "The selected summary model is unavailable or too expensive")
		return
	}
	now := h.clock()
	expires := now.Add(2 * time.Minute)
	q.ID, q.Model, q.USD = h.newTaskID("summary_")(), body.Model, price
	if h.summaryRefused(w, h.config.Store.QuoteFollowSummary(q, now, expires)) {
		return
	}
	h.write(w, http.StatusOK, api.FollowSummaryQuote{QuoteID: q.ID, Version: q.Version, Rev: q.Rev, Model: q.Model, USD: q.USD, ExpiresAt: expires})
}

var errSummaryWorkstreamCap = errors.New("the workstream's spending cap has been reached")

func validSummaryCost(v float64) bool { return v >= 0 && !math.IsInf(v, 0) && !math.IsNaN(v) }

func (h *Handler) summaryRefused(w http.ResponseWriter, err error) bool {
	switch {
	case errors.Is(err, store.ErrSummaryQuote), errors.Is(err, store.ErrSummaryPending):
		h.fail(w, http.StatusConflict, err.Error())
	case errors.Is(err, store.ErrSummaryBudget), errors.Is(err, errSummaryWorkstreamCap), errors.Is(err, errOrgMonthlyCap):
		h.fail(w, http.StatusPaymentRequired, err.Error())
	default:
		return h.taskRefused(w, err)
	}
	return true
}

func (h *Handler) getFollowSummary(w http.ResponseWriter, r *http.Request) {
	q, key, text, ok := h.summaryInput(w, r)
	if !ok {
		return
	}
	var body api.FollowSummaryGet
	if !h.decode(w, r, &body, false) {
		return
	}
	if !body.Approved || body.QuoteID == "" {
		h.summaryRefused(w, store.ErrSummaryQuote)
		return
	}
	q.ID = body.QuoteID
	q, err := h.config.Store.ReserveFollowSummary(q, h.clock(), dailyFollowSummaryUSD, func(quoted store.FollowSummary) error {
		ws, found, err := h.config.Store.Workstream(quoted.WS)
		if err != nil {
			return err
		}
		v, err := h.wsViewer(r)
		if err != nil {
			return err
		}
		if !found || !v.canWrite(ws) || ws.ArchivedAt != nil {
			return store.ErrTaskGone
		}
		if ws.BudgetUSD != nil {
			spent, err := h.config.Store.WorkstreamSpend()
			if err != nil {
				return err
			}
			if spent[ws.ID]+quoted.USD >= *ws.BudgetUSD {
				return errSummaryWorkstreamCap
			}
		}
		if err := h.checkAfiSpend(quoted.WS, quoted.Person, true); err != nil {
			return err
		}
		return h.checkOrgMonthlyCap(quoted.USD)
	})
	if h.afiSpendPolicyRefused(w, err) || h.summaryRefused(w, err) {
		return
	}
	if q.Prose == "" {
		ctx, cancel := context.WithTimeout(r.Context(), 45*time.Second)
		budget := &provider.QuoteBudget{ID: q.ID, Model: q.Model, USD: q.USD, StrictLimit: true,
			RecordOverrun: h.recordWorkstreamQuoteOverrun(q.Person, q.WS)}
		prose, model, usd, runErr := h.config.FollowSummary(provider.WithQuoteBudget(ctx, budget), key, q.Model, text, q.USD)
		cancel()
		if model != "" {
			q.Model = model
		}
		withinQuote := validSummaryCost(usd) && usd <= q.USD
		if validSummaryCost(usd) {
			q.USD = usd
		}
		if runErr == nil && withinQuote {
			q.Prose = strings.TrimSpace(prose)
		}
		if h.failed(w, h.config.Store.SettleFollowSummary(q)) {
			return
		}
		var overrun *provider.QuoteOverrun
		if errors.As(runErr, &overrun) {
			h.write(w, http.StatusConflict, map[string]any{"error": overrun.Error(), "reason": "quote_overrun", "quote_overrun": overrun})
			return
		}
		if provider.IsQuoteRefusal(runErr) {
			h.fail(w, http.StatusConflict, runErr.Error())
			return
		}
		if q.Prose == "" {
			h.fail(w, http.StatusBadGateway, "The summary model did not return a summary")
			return
		}
	}
	if !h.config.Store.FollowSummaryCurrent(q) {
		h.taskRefused(w, store.ErrTaskStale)
		return
	}
	ws, v, ok := h.findWorkstream(w, r)
	if !ok {
		return
	}
	if !v.canWrite(ws) {
		h.fail(w, http.StatusForbidden, "The current viewer cannot retrieve this summary")
		return
	}
	h.write(w, http.StatusOK, api.FollowSummaryResult{Version: q.Version, Rev: q.Rev, Model: q.Model, Prose: q.Prose, USD: q.USD})
}
