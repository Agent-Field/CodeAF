package serve

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
	"github.com/Agent-Field/codeaf/internal/phoneaside"
	"github.com/Agent-Field/codeaf/internal/phonefeed"
	"github.com/Agent-Field/codeaf/internal/phoneops"
)

func (h *Handler) phoneAsideRoutes() {
	h.read("/v1/phone/evidence", h.orgPhoneEvidence)
	h.route("/v1/phone/aside/quote", map[string]http.HandlerFunc{http.MethodPost: h.orgPhoneAsideQuote})
	h.route("/v1/phone/aside", map[string]http.HandlerFunc{http.MethodPost: h.orgPhoneAsideCommit})
}

func (h *Handler) orgPhoneEvidence(w http.ResponseWriter, r *http.Request) {
	if !h.requireVerb(w, h.config.Store != nil) {
		return
	}
	p := r.URL.Query()
	a := phoneaside.Anchor{ID: p.Get("id"), Revision: p.Get("revision")}
	ev, err := h.orgDecisionEvidence(r, a)
	if !h.failAside(w, r, err) {
		h.write(w, http.StatusOK, ev)
	}
}

func (h *Handler) orgPhoneAsideQuote(w http.ResponseWriter, r *http.Request) {
	_, scope, ok := h.orgPhoneJournal(w, r)
	if !ok {
		return
	}
	var ask phoneaside.Ask
	if !h.decode(w, r, &ask, false) {
		return
	}
	evidence, err := h.orgDecisionEvidence(r, ask.Anchor)
	if h.failAside(w, r, err) {
		return
	}
	quote, err := h.asideQuotes.Issue(r.Context(), scope, ask, evidence, h.clock(), h.config.PhoneAside)
	if !h.failAside(w, r, err) {
		h.write(w, http.StatusOK, quote)
	}
}

func (h *Handler) orgPhoneAsideCommit(w http.ResponseWriter, r *http.Request) {
	journal, scope, ok := h.orgPhoneJournal(w, r)
	if !ok {
		return
	}
	var p phoneaside.Commit
	if !h.decode(w, r, &p, false) {
		return
	}
	if !phoneops.ValidKey(p.Key) || !phoneops.ValidKey(p.Token) {
		h.failAside(w, r, phoneaside.ErrInput)
		return
	}
	raw, _ := json.Marshal(p)
	result, err := journal.Apply(scope, p.Key, raw, func() (phoneops.Result, error) {
		a, ok := h.asideQuotes.Anchor(scope, p.Token, h.clock())
		if !ok {
			return phoneops.Result{State: "expired", Reason: "quote_expired"}, nil
		}
		if _, err := h.orgDecisionEvidence(r, a); err != nil {
			if errors.Is(err, phoneaside.ErrStale) {
				return phoneops.Result{State: "stale", Reason: "revision_changed"}, nil
			}
			return phoneops.Result{State: "refused", Reason: "evidence_unavailable"}, nil
		}
		if auth, ok := r.Context().Value(authErrorKey{}).(*authErrorState); ok && auth.err != nil {
			return phoneops.Result{State: "refused", Reason: "evidence_unavailable"}, nil
		}
		ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
		defer cancel()
		thread, err := h.asideQuotes.Run(ctx, scope, p, h.clock(), h.config.PhoneAside)
		if err != nil {
			return phoneops.Result{State: "ambiguous", Reason: "delivery_unknown"}, nil
		}
		return phoneops.Result{Kind: "aside", ID: thread.ID, State: "accepted", Aside: &thread}, nil
	})
	if h.failAside(w, r, err) {
		return
	}
	h.writePhoneReceipt(w, r, result)
}

func (h *Handler) failAside(w http.ResponseWriter, r *http.Request, err error) bool {
	if h.authFailed(w, r) {
		return true
	}
	switch err {
	case nil:
		return false
	case phoneaside.ErrMissing:
		h.fail(w, http.StatusNotFound, err.Error())
	case phoneaside.ErrInput:
		h.fail(w, http.StatusUnprocessableEntity, err.Error())
	case phoneaside.ErrStale, phoneaside.ErrQuote:
		h.fail(w, http.StatusConflict, err.Error())
	default:
		if err.Error() == "model_unavailable" || err.Error() == "price_unknown" {
			h.fail(w, http.StatusUnprocessableEntity, err.Error())
		} else {
			h.failed(w, err)
		}
	}
	return true
}

func (h *Handler) orgDecisionEvidence(r *http.Request, a phoneaside.Anchor) (phoneaside.Evidence, error) {
	if !a.Valid() {
		return phoneaside.Evidence{}, phoneaside.ErrInput
	}
	if h.seam.Load == nil {
		return phoneaside.Evidence{}, phoneaside.ErrMissing
	}
	rows, _, err := h.phoneOrgRows(r, h.clock())
	if err != nil {
		return phoneaside.Evidence{}, err
	}
	for _, row := range rows {
		if row.Kind != "decision" || row.ID != a.ID {
			continue
		}
		if a.Revision != row.Revision {
			return phoneaside.Evidence{}, phoneaside.ErrStale
		}
		if row.Object.Kind == "factory_job" {
			return h.orgJobEvidence(a, row)
		}
		return h.orgTaskEvidence(a, row)
	}
	return phoneaside.Evidence{}, phoneaside.ErrMissing
}

func (h *Handler) orgJobEvidence(a phoneaside.Anchor, row phonefeed.Row) (phoneaside.Evidence, error) {
	id, _ := strconv.Atoi(row.Object.ID)
	item, err := h.config.Store.GetSaved(id)
	if err != nil {
		return phoneaside.Evidence{}, phoneaside.ErrMissing
	}
	job := api.FromItem(item)
	if job.NeedsYou == nil || factoryDecisionRevision(item, job.NeedsYou) != a.Revision {
		return phoneaside.Evidence{}, phoneaside.ErrStale
	}
	facts := []phoneaside.Fact{{Ref: row.Object, Text: item.Body}}
	if need := job.NeedsYou; need.Question != nil {
		facts = append(facts, phoneaside.Fact{Ref: row.Object, Text: need.Question.Text})
	}
	if commit := phoneJobCommit(item); commit != "" {
		facts = append(facts, phoneaside.Fact{Ref: phonefeed.Ref{Kind: "commit", ID: commit}, Text: commit})
	}
	for _, step := range slices.Backward(job.Steps) {
		facts = append(facts, phoneaside.Fact{Ref: phonefeed.Ref{Kind: "step", ID: step.Name}, Text: step.State + " " + step.Result})
		if len(facts) >= 10 {
			break
		}
	}
	return phoneaside.Capture(a, row.Object, row.Title, facts), nil
}

func (h *Handler) orgTaskEvidence(a phoneaside.Anchor, row phonefeed.Row) (phoneaside.Evidence, error) {
	tasks, err := h.config.Store.WorkstreamTasks(row.Source.ID)
	if err != nil {
		return phoneaside.Evidence{}, err
	}
	_, askID, _ := strings.Cut(a.ID, "task:"+row.Source.ID+":"+row.Object.ID+":")
	for _, task := range tasks {
		if task.ID != row.Object.ID {
			continue
		}
		ask, _, exists := factory.FindAsk(task, askID)
		if !exists || orgTaskRevision(task, ask) != a.Revision {
			return phoneaside.Evidence{}, phoneaside.ErrStale
		}
		facts := []phoneaside.Fact{{Ref: row.Object, Text: task.Request}, {Ref: row.Object, Text: ask.Detail}}
		for _, option := range ask.Options {
			facts = append(facts, phoneaside.Fact{Ref: row.Object, Text: option.Label})
			if len(facts) >= 10 {
				break
			}
		}
		return phoneaside.Capture(a, row.Object, row.Title, facts), nil
	}
	return phoneaside.Evidence{}, phoneaside.ErrMissing
}

func (h *Handler) writePhoneReceipt(w http.ResponseWriter, r *http.Request, result phoneops.Result) {
	if thread := result.Aside; thread != nil {
		if !h.clock().Before(thread.Expires) {
			h.write(w, http.StatusOK, phoneops.Result{State: "expired", Reason: "expired"})
			return
		}
		if !h.orgPhoneAsideVisible(r, thread.Anchor.ID) {
			if !h.authFailed(w, r) {
				h.fail(w, http.StatusNotFound, "not_found")
			}
			return
		}
	}
	h.write(w, http.StatusOK, result)
}

func (h *Handler) orgPhoneAsideVisible(r *http.Request, id string) bool {
	parts := strings.Split(id, ":")
	if len(parts) == 3 && parts[0] == "job" {
		j, _ := strconv.Atoi(parts[1])
		item, err := h.config.Store.GetSaved(j)
		return err == nil && h.repoVisible(r, itemRepo(item)) && h.jobVisible(r, item)
	}
	if len(parts) == 4 && parts[0] == "task" {
		ws, ok, err := h.config.Store.Workstream(parts[1])
		if !ok || err != nil {
			return false
		}
		v, err := h.wsViewer(r)
		return err == nil && v.canSee(ws)
	}
	return false
}
