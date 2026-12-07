package serve

import (
	"context"
	"crypto/rand"
	"errors"
	"math"
	"net/http"
	"strings"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/store"
	"github.com/Agent-Field/codeaf/internal/provider"
)

var (
	errAfiPreviewQuote = errors.New("approve an unexpired preview quote for this exact style")
	errAfiPreviewCap   = errors.New("a preview would pass today's Afi spending cap")
	errAfiPreviewPrice = errors.New("the model's price rose since the quote; ask for a new one")
)

const afiPreviewQuotesMost = 4

func (h *Handler) afiBriefPreviewRoutes() {
	h.route("/v1/afi/brief/preview/quote", map[string]http.HandlerFunc{http.MethodPost: h.afiBriefPreviewQuote})
	h.route("/v1/afi/brief/preview", map[string]http.HandlerFunc{http.MethodPost: h.afiBriefPreview, http.MethodGet: h.afiBriefPreviewLast})
}

// afiPreviewRequest reads and checks a preview request for the signed-in
// person.
func (h *Handler) afiPreviewRequest(w http.ResponseWriter, r *http.Request) (Viewer, factory.AfiBriefPreviewRequest, bool) {
	var body factory.AfiBriefPreviewRequest
	if !h.decode(w, r, &body, false) {
		return Viewer{}, body, false
	}
	v, ok := h.afiViewer(w, r)
	if !ok {
		return v, body, false
	}
	_, zoneErr := time.LoadLocation(body.Timezone)
	if body.Space != "org" || body.Timezone == "" || body.Timezone == "Local" || zoneErr != nil || !body.AfiBriefStyle.Valid() {
		h.fail(w, http.StatusUnprocessableEntity, "use org space, an IANA timezone, tone direct or warm and brief_length short, standard or detailed")
		return v, body, false
	}
	if h.config.AfiBriefModel == nil || h.config.AfiBriefPrice == nil || h.config.AfiBriefPreviewRun == nil {
		h.fail(w, http.StatusConflict, "this server has no Afi model route")
		return v, body, false
	}
	return v, body, true
}

// afiBriefPreviewQuote prices one sample brief. It spends nothing.
func (h *Handler) afiBriefPreviewQuote(w http.ResponseWriter, r *http.Request) {
	v, body, ok := h.afiPreviewRequest(w, r)
	if !ok {
		return
	}
	model := h.config.AfiBriefModel()
	price, err := h.config.AfiBriefPrice(r.Context(), h.orgModelKey(), model)
	usd := afiRunPrice(price)
	if err != nil || model == "" || !factory.ModelID(model) || price.Prompt < 0 || price.Completion < 0 || !(usd > 0) || math.IsInf(usd, 0) {
		h.fail(w, http.StatusUnprocessableEntity, "the configured model needs a permitted price")
		return
	}
	now := h.clock()
	quote := factory.AfiBriefPreviewQuote{ID: rand.Text(), Space: body.Space, Timezone: body.Timezone, AfiBriefStyle: body.AfiBriefStyle,
		Model: model, PriceUSD: usd, ExpiresAt: now.Add(15 * time.Minute), Ledger: "afi:org"}
	err = h.config.Store.EditAfi(v.Handle, func(state *store.AfiViewer) error {
		for id, old := range state.PreviewQuotes {
			if !now.Before(old.Quote.ExpiresAt) {
				delete(state.PreviewQuotes, id)
			}
		}
		if len(state.PreviewQuotes) >= afiPreviewQuotesMost {
			return errAfiQuotesFull
		}
		if state.PreviewQuotes == nil {
			state.PreviewQuotes = map[string]store.AfiPreviewApproval{}
		}
		state.PreviewQuotes[quote.ID] = store.AfiPreviewApproval{Quote: quote, Price: price}
		return nil
	})
	h.afiPreviewReply(w, quote, err)
}

// afiBriefPreview writes the sample its approved quote priced. The quote is
// used up and its full price reserved before the model is called.
func (h *Handler) afiBriefPreview(w http.ResponseWriter, r *http.Request) {
	v, body, ok := h.afiPreviewRequest(w, r)
	if !ok {
		return
	}
	key := h.orgModelKey()
	if key == "" {
		h.fail(w, http.StatusConflict, "this organization has no model key")
		return
	}
	now := h.clock()
	viewers, err := h.config.Store.AfiViewers()
	if h.failed(w, err) {
		return
	}
	approval, found := viewers[v.Handle].PreviewQuotes[body.QuoteID]
	if !afiPreviewMatches(approval, found, body, now, h.config.AfiBriefModel()) {
		h.fail(w, http.StatusConflict, errAfiPreviewQuote.Error())
		return
	}
	price, err := h.config.AfiBriefPrice(r.Context(), key, approval.Quote.Model)
	if err != nil || price.Prompt > approval.Price.Prompt || price.Input > approval.Price.Input || price.Completion > approval.Price.Completion {
		h.fail(w, http.StatusConflict, errAfiPreviewPrice.Error())
		return
	}
	loc, _ := time.LoadLocation(body.Timezone)
	day := factory.AfiToday{Space: body.Space, Timezone: body.Timezone, Date: now.In(loc).Format(time.DateOnly), RecordedAt: now,
		Entries: []factory.AfiBriefEntry{}, References: []factory.AfiReference{}, Completed: []factory.AfiReference{},
		OrderRuns: []factory.AfiOrderRun{}, Counts: map[string]int{}}
	input, refs, err := h.afiInput(v.Handle, &day)
	if h.failed(w, err) {
		return
	}
	if strings.TrimSpace(input) == "" {
		h.fail(w, http.StatusConflict, "there are no recorded tasks to brief yet")
		return
	}
	debit := "preview:" + approval.Quote.ID
	err = h.config.Store.EditAfi(v.Handle, func(cur *store.AfiViewer) error {
		again, ok := cur.PreviewQuotes[body.QuoteID]
		if !afiPreviewMatches(again, ok, body, h.clock(), h.config.AfiBriefModel()) {
			return errAfiPreviewQuote
		}
		if cap := cur.Brief.Quote.DailyCapUSD; cap > 0 && afiSpentSince(cur.Debits, now.Add(-24*time.Hour))+again.Quote.PriceUSD > cap {
			return errAfiPreviewCap
		}
		delete(cur.PreviewQuotes, body.QuoteID)
		cur.Debits = append(cur.Debits, store.AfiDebit{ID: debit, At: now, USD: again.Quote.PriceUSD})
		return nil
	})
	if err != nil {
		h.afiPreviewReply(w, nil, err)
		return
	}
	call, cancel := context.WithTimeout(r.Context(), time.Minute)
	defer cancel()
	approved := approval.Price
	approved.QuoteID, approved.RunUSD = approval.Quote.ID, approval.Quote.PriceUSD
	text, usd, runErr := h.config.AfiBriefPreviewRun(call, key, approval.Quote.Model, input, approved, body.AfiBriefStyle)
	known := usd >= 0 && !math.IsInf(usd, 0)
	preview := factory.AfiBriefPreview{Sample: true, At: now, AfiBriefStyle: body.AfiBriefStyle, References: refs,
		Paragraphs: strings.FieldsFunc(text, func(r rune) bool { return r == '\n' }), Model: approval.Quote.Model, QuoteID: approval.Quote.ID, SpendUSD: max(usd, 0)}
	if known {
		// Settle the reservation to what the call cost; an unknown receipt
		// keeps the full price reserved.
		_ = h.config.Store.EditAfi(v.Handle, func(cur *store.AfiViewer) error {
			for i := range cur.Debits {
				if cur.Debits[i].ID == debit {
					cur.Debits[i].USD = usd
				}
			}
			if runErr == nil && strings.TrimSpace(text) != "" {
				cur.LastPreview = &preview
			}
			return nil
		})
	}
	if runErr != nil || strings.TrimSpace(text) == "" {
		if errors.Is(runErr, provider.ErrQuotePrompt) || errors.Is(runErr, provider.ErrQuoteUnsupported) {
			h.fail(w, http.StatusConflict, "the preview would cost more than its quote; nothing was written")
			return
		}
		h.fail(w, http.StatusBadGateway, "the model did not write a preview")
		return
	}
	h.write(w, http.StatusOK, preview)
}

// afiBriefPreviewLast is the person's latest sample, or 404.
func (h *Handler) afiBriefPreviewLast(w http.ResponseWriter, r *http.Request) {
	v, ok := h.afiViewer(w, r)
	if !ok {
		return
	}
	viewers, err := h.config.Store.AfiViewers()
	if h.failed(w, err) {
		return
	}
	if last := viewers[v.Handle].LastPreview; last != nil {
		h.write(w, http.StatusOK, last)
		return
	}
	h.fail(w, http.StatusNotFound, "no preview yet")
}

// afiPreviewMatches is the exact-approval check: same style, space and zone,
// unexpired, and still the model the server would run.
func afiPreviewMatches(a store.AfiPreviewApproval, found bool, body factory.AfiBriefPreviewRequest, now time.Time, model string) bool {
	q := a.Quote
	return found && q.ID == body.QuoteID && q.Space == body.Space && q.Timezone == body.Timezone &&
		q.AfiBriefStyle == body.AfiBriefStyle && now.Before(q.ExpiresAt) && q.Model == model
}

// afiSpentSince totals the debits at or after cutoff.
func afiSpentSince(debits []store.AfiDebit, cutoff time.Time) float64 {
	var spent float64
	for _, d := range debits {
		if !d.At.Before(cutoff) {
			spent += d.USD
		}
	}
	return spent
}

func (h *Handler) afiPreviewReply(w http.ResponseWriter, body any, err error) {
	switch {
	case errors.Is(err, errAfiPreviewQuote):
		h.fail(w, http.StatusConflict, err.Error())
	case errors.Is(err, errAfiPreviewCap):
		h.fail(w, http.StatusConflict, err.Error())
	default:
		h.afiReply(w, body, err)
	}
}
