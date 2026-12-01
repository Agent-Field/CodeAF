package serve

import (
	"errors"
	"log/slog"
	"math"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
	"github.com/Agent-Field/codeaf/internal/factory/lease"
	"github.com/Agent-Field/codeaf/internal/factory/record"
	"github.com/Agent-Field/codeaf/internal/factory/run"
	"github.com/Agent-Field/codeaf/internal/factory/store"
)

func (h *Handler) jobRetry(estimate, proof bool) jobAction {
	return func(w http.ResponseWriter, r *http.Request, it factory.Item) {
		var body api.JobRetry
		var words string
		if proof {
			var input api.ProofSendBack
			if !h.decode(w, r, &input, false) {
				return
			}
			body, words = input.JobRetry, strings.TrimSpace(input.Words)
			if words == "" || utf8.RuneCountInString(words) > 4000 {
				h.fail(w, http.StatusUnprocessableEntity, "say what the proof should show, in at most 4000 characters")
				return
			}
		} else if !h.decode(w, r, &body, false) {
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
		if !proof && (it.Failure == nil || it.Failure.Step == "" || factory.UnderWay(it) || factory.RecoveryPaused(it)) {
			h.fail(w, http.StatusConflict, "retry needs a settled failed step")
			return
		}
		if err := h.checkOrgMonthlyCap(body.CapUSD); err != nil {
			status, words := orgMonthlyCapRefused(err)
			h.fail(w, status, words)
			return
		}
		if proof && h.factoryPeriodRefused(w, factory.RepoOf(it)) {
			return
		}
		// One binding: the estimate prices, names and queues the model the
		// server runs ([Handler.textModel]); a moved pin needs a new quote.
		q := taskRetryQuote{task: factory.JobTaskID(it.ID), person: factory.NormalizeHandle(who), rev: *body.Rev,
			input: api.TaskRetry{Model: h.textModel(body.Model), CapUSD: body.CapUSD}}
		if proof {
			q.input.Scope = "proof"
			q.sourceScopeKey = words
		}
		if h.teamResourceRefused(w, h.config.Store.CheckJobTeamExecution(it, "")) {
			return
		}
		if estimate {
			if it.Cap > 0 && factory.JobLifetimeSpent(it)+body.CapUSD > it.Cap {
				h.fail(w, http.StatusUnprocessableEntity, "the retry cap exceeds the remaining job budget")
				return
			}
			text := it.Title + "\n" + it.Body
			if proof {
				text += "\n" + words
				err = run.QuotedProofSendBack(&it, q.input.Model, words, body.CapUSD, h.clock())
			} else {
				if at := factory.StageIndex(it.Stages, it.Failure.Step); at >= 0 {
					text += "\n" + it.Stages[at].Ask
				}
				err = run.RetryFailedStep(&it, q.input.Model, body.CapUSD, h.clock())
			}
			if h.failed(w, err) {
				return
			}
			price, ok := h.commentTurnPrice(w, r, commentTurn{model: q.input.Model}, text)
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
		check := func(now time.Time) error {
			if !found || !now.Before(approved.expires) || !q.matches(approved) {
				return errRetryQuote
			}
			return nil
		}
		doors := lease.NewDoors(h.workers.desk)
		if proof {
			err = doors.SendBackProof(it.ID, *body.Rev, q.input.Model, words, body.CapUSD, body.QuoteID, check)
		} else {
			err = doors.RetryFailedStep(it.ID, *body.Rev, q.input.Model, body.CapUSD, body.QuoteID, check)
		}
		committed := err == nil
		if proof && !committed && found && q.matches(approved) {
			// A secondary lease-file write may fail after the job saved.
			// The durable quote identity, rather than the secondary error,
			// decides whether the caller's paid round was accepted.
			saved, _, readErr := h.config.Store.GetReadOnly(it.ID)
			committed = readErr == nil && saved.ModelQuote != nil && saved.ModelQuote.ID == body.QuoteID
			if committed {
				slog.Error("factory proof committed but lease bookkeeping failed", "job", it.ID, "error", err)
				err = nil
			}
		}
		if committed {
			delete(quotes.items, body.QuoteID)
		}
		quotes.Unlock()
		if proof && err == nil && h.config.Record != nil {
			// The note and quote are already durable on the job. Failure of
			// the secondary audit append cannot undo the paid queue write.
			if _, auditErr := h.config.Record.Append(r.Context(), record.Event{
				Kind: record.RequestChanges, Job: it.ID, Handle: who, Cost: jobCost(it), Detail: words,
			}); auditErr != nil {
				slog.Error("factory proof committed but activity append failed", "job", it.ID, "error", auditErr)
			}
		}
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

func (h *Handler) offersProofSendBack(r *http.Request, it factory.Item, caller string) bool {
	if h.config.Store == nil || h.config.TaskCommentEstimate == nil || h.workers == nil ||
		caller == "" || isBotCall(r) || h.mode() != api.FactorySolo && it.Person() != factory.NormalizeHandle(caller) ||
		!quoteCapableJob(it) {
		return false
	}
	h.workers.mu.RLock()
	defer h.workers.mu.RUnlock()
	if h.workers.desk == nil || h.workers.err != nil {
		return false
	}
	_, err := run.ProofSendBackBudget(it)
	return err == nil
}
