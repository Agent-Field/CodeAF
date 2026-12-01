package serve

import (
	"errors"
	"math"
	"net/http"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
	"github.com/Agent-Field/codeaf/internal/factory/lease"
	"github.com/Agent-Field/codeaf/internal/factory/run"
	"github.com/Agent-Field/codeaf/internal/factory/store"
)

func (h *Handler) jobRetry(estimate bool) jobAction {
	return func(w http.ResponseWriter, r *http.Request, it factory.Item) {
		var body api.JobRetry
		if !h.decode(w, r, &body, false) {
			return
		}
		if body.Rev == nil || *body.Rev < 1 || body.Model == "" || !factory.ModelID(body.Model) ||
			body.CapUSD <= 0 || math.IsNaN(body.CapUSD) || math.IsInf(body.CapUSD, 0) {
			h.fail(w, http.StatusUnprocessableEntity, "name the job revision, model and positive retry cap")
			return
		}
		who, err := h.callerHandle(r)
		if h.failed(w, err) {
			return
		}
		if who == "" || isBotCall(r) {
			h.fail(w, http.StatusForbidden, "retry needs a signed-in person")
			return
		}
		it, rev, err := h.config.Store.GetWithRevision(it.ID)
		if h.failed(w, err) {
			return
		}
		visible := h.repoVisible(r, itemRepo(it)) && h.jobVisible(r, it)
		if h.authFailed(w, r) {
			return
		}
		if !visible {
			h.fail(w, http.StatusNotFound, "job not found")
			return
		}
		if !h.mayChangeJob(w, r, it, "retry") || !h.owns(w, r, it) || h.refuseOff(w, factory.RepoOf(it), factory.JobState(it)) {
			return
		}
		if rev != *body.Rev {
			h.fail(w, http.StatusPreconditionFailed, "the job changed; read it again")
			return
		}
		if !quoteCapableJob(it) {
			h.fail(w, http.StatusConflict, "this job uses a model path without an enforceable quote ceiling")
			return
		}
		if it.Failure == nil || it.Failure.Step == "" || factory.UnderWay(it) || factory.RecoveryPaused(it) {
			h.fail(w, http.StatusConflict, "retry needs a settled failed step")
			return
		}
		if err := h.checkOrgMonthlyCap(body.CapUSD); err != nil {
			status, words := orgMonthlyCapRefused(err)
			h.fail(w, status, words)
			return
		}
		q := taskRetryQuote{task: factory.JobTaskID(it.ID), person: factory.NormalizeHandle(who), rev: *body.Rev,
			input: api.TaskRetry{Model: body.Model, CapUSD: body.CapUSD}}
		if h.teamResourceRefused(w, h.config.Store.CheckJobTeamExecution(it, "")) {
			return
		}
		if estimate {
			if it.Cap > 0 && factory.JobLifetimeSpent(it)+body.CapUSD > it.Cap {
				h.fail(w, http.StatusUnprocessableEntity, "the retry cap exceeds the remaining job budget")
				return
			}
			text := it.Title + "\n" + it.Body
			if at := factory.StageIndex(it.Stages, it.Failure.Step); at >= 0 {
				text += "\n" + it.Stages[at].Ask
			}
			if err := run.RetryFailedStep(&it, body.Model, body.CapUSD, h.clock()); h.failed(w, err) {
				return
			}
			price, ok := h.commentTurnPrice(w, r, commentTurn{model: body.Model}, text)
			if !ok {
				return
			}
			if price > body.CapUSD {
				h.fail(w, http.StatusUnprocessableEntity, "the retry estimate exceeds the approved cap")
				return
			}
			h.issueTaskRetryQuote(w, q, price)
			return
		}
		if !h.workerReady(w) {
			return
		}
		quotes := &h.taskRetryQuotes
		quotes.Lock()
		approved, found := quotes.items[body.QuoteID]
		err = lease.NewDoors(h.workers.desk).RetryFailedStep(it.ID, *body.Rev, body.Model, body.CapUSD, body.QuoteID, func(now time.Time) error {
			if !found || !now.Before(approved.expires) || !q.matches(approved) {
				return errRetryQuote
			}
			return nil
		})
		if err == nil {
			delete(quotes.items, body.QuoteID)
		}
		quotes.Unlock()
		var stale *store.StaleError
		switch {
		case errors.As(err, &stale):
			h.fail(w, http.StatusPreconditionFailed, "the job changed; read it again")
		case errors.Is(err, errRetryQuote):
			h.fail(w, http.StatusConflict, err.Error())
		default:
			h.finish(w, err)
		}
	}
}

// A provider dispatcher cannot meter work sent to an external reasoner.
func quoteCapableJob(it factory.Item) bool {
	if it.RunOn != "" {
		return false
	}
	for _, stage := range it.Stages {
		if stage.Kind == factory.StageAgentField {
			return false
		}
	}
	return true
}
