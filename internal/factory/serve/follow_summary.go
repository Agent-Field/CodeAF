package serve

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
	"github.com/Agent-Field/codeaf/internal/factory/docs"
	"github.com/Agent-Field/codeaf/internal/factory/store"
	"github.com/Agent-Field/codeaf/internal/provider"
)

const dailyFollowSummaryUSD = 0.25

func (h *Handler) summaryInput(w http.ResponseWriter, r *http.Request, draft api.FollowSummaryDraft) (store.FollowSummary, string, string, string, bool) {
	source, ok := h.summarySource(w, r, draft)
	if !ok {
		return store.FollowSummary{}, "", "", "", false
	}
	rev, ok := h.ifMatch(w, r)
	if !ok {
		return store.FollowSummary{}, "", "", "", false
	}
	if rev != source.rev {
		h.taskRefused(w, store.ErrTaskStale)
		return store.FollowSummary{}, "", "", "", false
	}
	key := h.orgModelKey()
	if !source.viewer.canWrite(source.ws) || source.ws.ArchivedAt != nil ||
		h.config.FollowSummary == nil || h.config.FollowSummaryEstimate == nil || key == "" {
		h.fail(w, http.StatusForbidden, "Summaries need edit access and an enabled model route")
		return store.FollowSummary{}, "", "", "", false
	}
	if !source.followed {
		h.fail(w, http.StatusNotFound, "Follow this item before generating its summary")
		return store.FollowSummary{}, "", "", "", false
	}
	q := store.FollowSummary{
		WS: source.ws.ID, Object: source.id, Kind: source.kind, Person: source.viewer.Handle,
		Rev: rev, Version: source.version, DraftRevision: draft.DraftRevision,
	}
	if q.DraftRevision != nil {
		sum := sha256.Sum256([]byte(source.text))
		q.DraftDigest = hex.EncodeToString(sum[:])
	}
	return q, key, source.text, source.doc, true
}

type summaryContent struct {
	ws             factory.OrgWorkstream
	viewer         Viewer
	id, kind, text string
	doc            string
	rev, version   int
	followed       bool
}

func (h *Handler) summarySource(w http.ResponseWriter, r *http.Request, draft api.FollowSummaryDraft) (summaryContent, bool) {
	if draft.DraftRevision != nil || draft.DraftText != nil {
		kind := r.PathValue("kind")
		if (kind != "page" && kind != "document") || draft.DraftRevision == nil || *draft.DraftRevision < 0 ||
			draft.DraftText == nil || strings.TrimSpace(*draft.DraftText) == "" || r.URL.Query().Has("version") {
			h.fail(w, http.StatusUnprocessableEntity, "Supply a document draft revision and its non-empty text")
			return summaryContent{}, false
		}
	}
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
		if draft.DraftRevision != nil {
			source.doc = "ws/" + ws.ID + "/page/" + obj.page
			source.text = *draft.DraftText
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
	var body api.FollowSummaryQuoteRequest
	if !h.decode(w, r, &body, false) {
		return
	}
	q, key, text, doc, ok := h.summaryInput(w, r, body.FollowSummaryDraft)
	if !ok {
		return
	}
	if body.Model == "" || !factory.ModelID(body.Model) {
		h.fail(w, http.StatusUnprocessableEntity, "Select a model for the summary")
		return
	}
	if err := h.checkAfiSpend(q.WS, q.Person, true); h.afiSpendPolicyRefused(w, err) || h.failed(w, err) {
		return
	}
	model := h.textModel(body.Model)
	price, err := h.config.FollowSummaryEstimate(r.Context(), key, model, text)
	if err != nil || !validSummaryCost(price) || price > dailyFollowSummaryUSD {
		h.fail(w, http.StatusUnprocessableEntity, "The selected summary model is unavailable or too expensive")
		return
	}
	now := h.clock()
	expires := now.Add(2 * time.Minute)
	q.ID, q.Model, q.USD = h.newTaskID("summary_")(), model, price
	if h.summaryRefused(w, h.withSummaryHead(q, doc, func() error {
		return h.config.Store.QuoteFollowSummary(q, now, expires)
	})) {
		return
	}
	h.write(w, http.StatusOK, api.FollowSummaryQuote{QuoteID: q.ID, DraftRevision: q.DraftRevision, Version: q.Version, Rev: q.Rev, Model: q.Model, USD: q.USD, ExpiresAt: expires})
}

var errSummaryWorkstreamCap = errors.New("the workstream's spending cap has been reached")

func validSummaryCost(v float64) bool { return v >= 0 && !math.IsInf(v, 0) && !math.IsNaN(v) }

func (h *Handler) summaryRefused(w http.ResponseWriter, err error) bool {
	switch {
	case errors.Is(err, store.ErrSummaryQuote), errors.Is(err, store.ErrSummaryPending):
		h.fail(w, http.StatusConflict, err.Error())
	case errors.Is(err, store.ErrSummaryBudget), errors.Is(err, errSummaryWorkstreamCap), errors.Is(err, errOrgMonthlyCap), errors.Is(err, errProjectMonthlyCap):
		h.fail(w, http.StatusPaymentRequired, err.Error())
	default:
		return h.taskRefused(w, err)
	}
	return true
}

func (h *Handler) withSummaryHead(q store.FollowSummary, doc string, check func() error) error {
	if q.DraftRevision == nil {
		return check()
	}
	journal, err := h.docStore()
	if err != nil {
		return err
	}
	err = journal.WithHead(doc, *q.DraftRevision, check)
	if errors.Is(err, docs.ErrAhead) {
		return store.ErrTaskStale
	}
	return err
}

type followSummaryDispatchKey struct{}

// CheckFollowSummaryDispatch rechecks access and source revision before each paid request.
func CheckFollowSummaryDispatch(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if check, ok := ctx.Value(followSummaryDispatchKey{}).(func() error); ok {
		return check()
	}
	return nil
}

func (h *Handler) getFollowSummary(w http.ResponseWriter, r *http.Request) {
	var body api.FollowSummaryGet
	if !h.decode(w, r, &body, false) {
		return
	}
	q, key, text, doc, ok := h.summaryInput(w, r, body.FollowSummaryDraft)
	if !ok {
		return
	}
	if !body.Approved || body.QuoteID == "" {
		h.summaryRefused(w, store.ErrSummaryQuote)
		return
	}
	q.ID = body.QuoteID
	err := h.withSummaryHead(q, doc, func() error {
		var err error
		q, err = h.config.Store.ReserveFollowSummary(q, h.clock(), dailyFollowSummaryUSD, func(quoted store.FollowSummary) error {
			// The approved quote keeps its model. A pin that moved since
			// then needs a new quote, never a rewritten one.
			if h.textModel(quoted.Model) != quoted.Model {
				return store.ErrSummaryQuote
			}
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
			if ws.Space {
				if limit, spent := h.spaceMonth(ws.ID); spent+quoted.USD >= limit {
					return errSummaryWorkstreamCap
				}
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
			if err := h.checkProjectMonthlyCap(ws.ID, quoted.USD); err != nil {
				return err
			}
			return h.checkOrgMonthlyCap(quoted.USD)
		})
		return err
	})
	if h.afiSpendPolicyRefused(w, err) || h.summaryRefused(w, err) {
		return
	}
	current := func() error {
		ws, found, err := h.config.Store.Workstream(q.WS)
		if err != nil {
			return err
		}
		viewer, err := h.wsViewer(r)
		if err != nil {
			return err
		}
		if !found || ws.ArchivedAt != nil || viewer.Handle != q.Person || viewer.Agent != nil || !viewer.canWrite(ws) {
			return store.ErrTaskGone
		}
		return h.withSummaryHead(q, doc, func() error {
			if !h.config.Store.FollowSummaryCurrent(q) {
				return store.ErrTaskStale
			}
			return nil
		})
	}
	if q.Prose == "" {
		ctx, cancel := context.WithTimeout(r.Context(), 45*time.Second)
		budget := &provider.QuoteBudget{ID: q.ID, Model: q.Model, USD: q.USD, StrictLimit: true,
			RecordOverrun: h.recordWorkstreamQuoteOverrun(q.Person, q.WS)}
		ctx = context.WithValue(ctx, followSummaryDispatchKey{}, current)
		var prose, model string
		var usd float64
		runErr := CheckFollowSummaryDispatch(ctx)
		if runErr == nil {
			prose, model, usd, runErr = h.config.FollowSummary(provider.WithQuoteBudget(ctx, budget), key, q.Model, text, q.USD)
		}
		cancel()
		if model != "" {
			q.Model = model
		}
		if errors.Is(runErr, provider.ErrQuoteUnconfirmed) && validSummaryCost(usd) {
			usd = max(usd, q.USD)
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
		if errors.Is(runErr, store.ErrTaskStale) || errors.Is(runErr, store.ErrTaskGone) {
			h.taskRefused(w, runErr)
			return
		}
		if q.Prose == "" {
			h.fail(w, http.StatusBadGateway, "The summary model did not return a summary")
			return
		}
	}
	if h.summaryRefused(w, current()) {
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
	h.write(w, http.StatusOK, api.FollowSummaryResult{Version: q.Version, DraftRevision: q.DraftRevision, Rev: q.Rev, Model: q.Model, Prose: q.Prose, USD: q.USD})
}
