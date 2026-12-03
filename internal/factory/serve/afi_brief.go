package serve

import (
	"crypto/rand"
	"errors"
	"math"
	"net/http"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/store"
)

var (
	errAfiRevision   = errors.New("read the current Afi revision")
	errAfiQuote      = errors.New("approve an unexpired quote for these exact settings")
	errAfiQuotesFull = errors.New("too many pending Afi quotes")
)

func (h *Handler) afiRoutes() {
	h.afiConnectionRoutes()
	h.route("/v1/afi/asks/{id}/context", map[string]http.HandlerFunc{http.MethodGet: h.afiAskContext})
	h.route("/v1/afi/asks/{id}/thread", map[string]http.HandlerFunc{http.MethodPost: h.afiAskThread})
	h.afiBriefPreviewRoutes()
	h.route("/v1/afi/permissions/{action}", map[string]http.HandlerFunc{http.MethodGet: h.afiPermissionDefault, http.MethodPut: h.afiPermissionDefault})
	h.route("/v1/afi/brief/quote", map[string]http.HandlerFunc{http.MethodPost: h.afiBriefQuote})
	h.route("/v1/afi/brief/configure", map[string]http.HandlerFunc{http.MethodPut: h.afiBriefConfigure})
	h.route("/v1/afi/brief", map[string]http.HandlerFunc{http.MethodGet: h.afiBriefGet})
	h.route("/v1/afi/glance", map[string]http.HandlerFunc{http.MethodGet: h.afiGlance})
	h.route("/v1/afi/today", map[string]http.HandlerFunc{http.MethodGet: h.afiToday})
	h.route("/v1/afi/today/quote", map[string]http.HandlerFunc{http.MethodPost: h.afiTodayCapture})
	h.route("/v1/afi/today/capture", map[string]http.HandlerFunc{http.MethodPost: h.afiTodayCapture})
	h.route("/v1/afi/today/{date}", map[string]http.HandlerFunc{http.MethodGet: h.afiToday})
	h.route("/v1/afi/sources", map[string]http.HandlerFunc{http.MethodGet: h.afiSources})
	h.route("/v1/afi/sources/snapshot", map[string]http.HandlerFunc{http.MethodGet: h.afiSources})
	h.route("/v1/afi/sources/configure", map[string]http.HandlerFunc{http.MethodPut: h.afiSourcesConfigure})
}

func (h *Handler) afiViewer(w http.ResponseWriter, r *http.Request) (Viewer, bool) {
	if !h.requireVerb(w, h.config.Store != nil) {
		return Viewer{}, false
	}
	v, err := h.itemViewer(r)
	if h.failed(w, err) {
		return Viewer{}, false
	}
	_, agent := agentCallOf(r)
	if !v.Member || v.Handle == "" || agent || v.Agent != nil {
		h.fail(w, http.StatusForbidden, "Afi settings belong to the signed-in person")
		return Viewer{}, false
	}
	v.Operator = false
	return v, true
}

func (h *Handler) afiWrite(w http.ResponseWriter, r *http.Request, settings factory.AfiBriefSettings) (Viewer, int, bool) {
	v, ok := h.afiViewer(w, r)
	if !ok {
		return v, 0, false
	}
	rev, ok := h.ifMatch(w, r)
	if !ok {
		return v, 0, false
	}
	_, zoneErr := time.LoadLocation(settings.Timezone)
	if settings.Space != "org" || settings.Timezone == "" || settings.Timezone == "Local" || zoneErr != nil ||
		!afiHHMM(settings.Morning) || !afiHHMM(settings.Wrap) || settings.NotesPerDay < 0 ||
		settings.NotesPerDay > 12 || settings.Morning != "" && settings.Morning == settings.Wrap || settings.WriteThrough && settings.NotesPerDay == 0 ||
		settings.DailyCapUSD < 0 || settings.DailyCapUSD > factory.BudgetMostUSD {
		h.fail(w, http.StatusUnprocessableEntity, "use org space, an IANA timezone, distinct HH:MM schedules, and a bounded daily cap and notes limit")
		return v, 0, false
	}
	return v, rev, true
}

func afiHHMM(value string) bool {
	parsed, err := time.Parse("15:04", value)
	return value == "" || err == nil && parsed.Format("15:04") == value
}

func (h *Handler) afiBriefQuote(w http.ResponseWriter, r *http.Request) {
	var settings factory.AfiBriefSettings
	if !h.decode(w, r, &settings, false) {
		return
	}
	v, rev, ok := h.afiWrite(w, r, settings)
	if !ok {
		return
	}
	if h.config.AfiBriefModel == nil || h.config.AfiBriefPrice == nil {
		h.fail(w, http.StatusConflict, "this server has no Afi model route")
		return
	}
	model := h.config.AfiBriefModel()
	price, err := h.config.AfiBriefPrice(r.Context(), h.orgModelKey(), model)
	runUSD := afiRunPrice(price)
	if err != nil || model == "" || !factory.ModelID(model) || price.Prompt < 0 || price.Completion < 0 ||
		!(runUSD > 0) || math.IsInf(runUSD, 0) || runUSD > settings.DailyCapUSD {
		h.fail(w, http.StatusUnprocessableEntity, "the configured model needs a permitted price within the daily cap")
		return
	}
	now := h.clock()
	quote := factory.AfiBriefQuote{
		AfiBriefSettings: settings, ID: rand.Text(), Model: model, RunUSD: runUSD,
		ExpiresAt: now.Add(7 * 24 * time.Hour), Rev: rev, Ledger: "afi:org",
	}
	quote.NextRun, _ = afiNext(settings, now)
	err = h.config.Store.EditAfi(v.Handle, func(state *store.AfiViewer) error {
		if state.Brief.Quote.Rev != rev {
			return errAfiRevision
		}
		for id, old := range state.Quotes {
			if old.Quote.Rev != rev || !now.Before(old.Quote.ExpiresAt) {
				delete(state.Quotes, id)
			}
		}
		if len(state.Quotes) >= 16 {
			return errAfiQuotesFull
		}
		if state.Quotes == nil {
			state.Quotes = map[string]store.AfiApproval{}
		}
		state.Quotes[quote.ID] = store.AfiApproval{Quote: quote, Price: price}
		return nil
	})
	h.afiReply(w, quote, err)
}

func afiRunPrice(price factory.AfiPrice) float64 {
	return (max(price.Prompt, price.Input)*(factory.AfiBriefInputBytes+1024) + price.Completion*factory.AfiBriefMaxTokens) / 1e6
}

func (h *Handler) afiBriefConfigure(w http.ResponseWriter, r *http.Request) {
	var body factory.AfiBriefConfigure
	if !h.decode(w, r, &body, false) {
		return
	}
	v, rev, ok := h.afiWrite(w, r, body.AfiBriefSettings)
	if !ok {
		return
	}
	var out factory.AfiBriefQuote
	now := h.clock()
	err := h.config.Store.EditAfi(v.Handle, func(state *store.AfiViewer) error {
		if state.Brief.Quote.Rev != rev {
			return errAfiRevision
		}
		approval := store.AfiApproval{Quote: factory.AfiBriefQuote{AfiBriefSettings: body.AfiBriefSettings, Ledger: "afi:org"}}
		if body.Morning != "" || body.Wrap != "" || body.WriteThrough {
			var found bool
			approval, found = state.Quotes[body.QuoteID]
			q := approval.Quote
			if !found || q.Rev != rev || q.AfiBriefSettings != body.AfiBriefSettings || !now.Before(q.ExpiresAt) ||
				h.config.AfiBriefModel == nil || q.Model != h.config.AfiBriefModel() {
				return errAfiQuote
			}
		}
		q := &approval.Quote
		q.Rev = rev + 1
		q.NextRun, state.NextKind = afiNext(q.AfiBriefSettings, now)
		state.Brief, state.Quotes = approval, nil
		out = *q
		return nil
	})
	if err == nil && !out.NextRun.IsZero() {
		h.startAfi()
	}
	h.afiReply(w, out, err)
}

func (h *Handler) afiReply(w http.ResponseWriter, body any, err error) {
	switch {
	case errors.Is(err, errAfiRevision):
		h.fail(w, http.StatusPreconditionFailed, err.Error())
	case errors.Is(err, errAfiQuote):
		h.fail(w, http.StatusConflict, err.Error())
	case errors.Is(err, errAfiQuotesFull):
		h.fail(w, http.StatusTooManyRequests, err.Error())
	case !h.failed(w, err):
		h.write(w, http.StatusOK, body)
	}
}

func afiNext(settings factory.AfiBriefSettings, now time.Time) (time.Time, string) {
	loc, err := time.LoadLocation(settings.Timezone)
	if err != nil {
		return time.Time{}, ""
	}
	local := now.In(loc)
	var next time.Time
	var kind string
	for _, schedule := range []struct{ kind, at string }{{"morning", settings.Morning}, {"wrap", settings.Wrap}} {
		if schedule.at == "" {
			continue
		}
		clock, _ := time.Parse("15:04", schedule.at)
		for day := 0; day <= 2; day++ {
			date := local.AddDate(0, 0, day)
			at := time.Date(date.Year(), date.Month(), date.Day(), clock.Hour(), clock.Minute(), 0, 0, loc)
			if at.After(now) && at.Format("15:04") == schedule.at && (next.IsZero() || at.Before(next)) {
				next, kind = at, schedule.kind
			}
		}
	}
	if settings.WriteThrough {
		at := now.Truncate(time.Hour).Add(time.Hour)
		if next.IsZero() || at.Before(next) {
			return at, "write_through_day"
		}
	}
	return next, kind
}
