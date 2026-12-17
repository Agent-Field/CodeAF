package serve

import (
	"errors"
	"log/slog"
	"math"
	"net/http"
	"slices"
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

const (
	hostedNoBudgetWords        = "This job has no budget left for a retry. Raise the job's budget and try again."
	hostedTooLittleBudgetWords = "This job does not have enough budget left for another step. Raise the job's budget and try again."
	hostedProofRefusalWords    = "Sending a proof back isn't available on the organization's runners yet. Try again works."
	bothRunnersRefusalWords    = "Both an organization runner and a personal runner can take this job. Pause or disconnect one runner and try again."
)

var errHostedTooLittleBudget = errors.New(hostedTooLittleBudgetWords)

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
			body.CapUSD < 0 || math.IsNaN(body.CapUSD) || math.IsInf(body.CapUSD, 0) || (proof && body.CapUSD <= 0) {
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
		visible := h.jobReadable(r, it)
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
		if proof {
			if h.refuseHostedProof(w, it) {
				return
			}
		}
		var route retryRoute
		var step string
		var budget, remaining float64
		if !proof {
			var refusal string
			route, refusal = h.jobRetryRoute(it)
			if refusal != "" {
				h.fail(w, http.StatusConflict, refusal)
				return
			}
			if !route.hosted && body.CapUSD <= 0 {
				h.fail(w, http.StatusUnprocessableEntity, "name the job revision, model and positive retry cap")
				return
			}
			if it.Failure != nil && it.Failure.Step != "" && !factory.UnderWay(it) && !factory.RecoveryPaused(it) {
				step = it.Failure.Step
			} else if route.hosted {
				step = run.LegacyQueuedHostedRetryStep(it)
			}
			if step == "" {
				h.fail(w, http.StatusConflict, "retry needs a settled failed step")
				return
			}
			if route.hosted {
				var spent float64
				if budget, spent, err = h.hostedRetryBudget(it); err != nil {
					h.fail(w, http.StatusServiceUnavailable, factoryLimitCheck)
					return
				}
				if remaining = budget - spent; budget > 0 && remaining <= factoryDust {
					h.fail(w, http.StatusUnprocessableEntity, hostedNoBudgetWords)
					return
				}
			}
		}
		capCheck := body.CapUSD
		if route.hosted {
			capCheck = 0
		}
		if err := h.checkOrgMonthlyCap(capCheck); err != nil {
			status, words := orgMonthlyCapRefused(err)
			h.fail(w, status, words)
			return
		}
		if proof && h.factoryPeriodRefused(w, factory.RepoOf(it)) {
			return
		}
		// One binding: the estimate prices, names and queues the model the
		// server runs ([Handler.textModel], or the hosted runner's one model).
		model := h.textModel(body.Model)
		if route.hosted && len(route.models) == 1 {
			model = route.models[0]
		}
		capUSD := body.CapUSD
		if route.hosted && budget > 0 {
			capUSD = remaining
		}
		q := taskRetryQuote{hosted: route.hosted, task: factory.JobTaskID(it.ID), person: factory.NormalizeHandle(who), rev: *body.Rev,
			input: api.TaskRetry{Model: model, CapUSD: capUSD}}
		if proof {
			q.input.Scope = "proof"
			q.sourceScopeKey = words
		}
		if h.teamResourceRefused(w, h.config.Store.CheckJobTeamExecution(it, "")) {
			return
		}
		if estimate {
			if !route.hosted && it.Cap > 0 && factory.JobLifetimeSpent(it)+body.CapUSD > it.Cap {
				h.fail(w, http.StatusUnprocessableEntity, "the retry cap exceeds the remaining job budget")
				return
			}
			text := it.Title + "\n" + it.Body
			switch {
			case proof:
				text += "\n" + words
				err = run.QuotedProofSendBack(&it, q.input.Model, words, body.CapUSD, h.clock())
			case route.hosted:
				if at := factory.StageIndex(it.Stages, step); at >= 0 {
					text += "\n" + it.Stages[at].Ask
				}
				err = run.RetryHostedFailedStep(&it, q.input.Model, h.clock())
			default:
				if at := factory.StageIndex(it.Stages, step); at >= 0 {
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
			if route.hosted {
				if budget > 0 && price > remaining+factoryDust {
					h.fail(w, http.StatusUnprocessableEntity, hostedTooLittleBudgetWords)
					return
				}
				if err := h.checkOrgMonthlyCap(price); err != nil {
					status, words := orgMonthlyCapRefused(err)
					h.fail(w, status, words)
					return
				}
				q.price = price
			} else if price > body.CapUSD {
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
			if route.hosted && found && approved.hosted && budget > 0 && approved.price > remaining+factoryDust {
				return errHostedTooLittleBudget
			}
			if !found || !now.Before(approved.expires) || !q.matches(approved) {
				return errRetryQuote
			}
			return nil
		}
		doors := lease.NewDoors(h.workers.desk)
		switch {
		case proof:
			err = doors.SendBackProof(it.ID, *body.Rev, q.input.Model, words, body.CapUSD, body.QuoteID, check)
		case route.hosted:
			err = doors.RetryHostedFailedStep(it.ID, *body.Rev, q.input.Model, check)
		default:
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
		if committed && route.hosted && h.config.FactoryMeter != nil {
			h.config.FactoryMeter.state.syncBudget(h.config.Store, it.ID, true)
		}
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
		case errors.Is(err, errHostedTooLittleBudget):
			h.fail(w, http.StatusUnprocessableEntity, err.Error())
		case errors.Is(err, errRetryQuote):
			h.fail(w, http.StatusConflict, err.Error())
		default:
			h.finish(w, err)
		}
	}
}

// hostedRetryBudget returns the job's effective budget and conservative spend
// figure, taking the larger of the job's own books and the model door's ledger
// plus any in-flight quotes on this job.
func (h *Handler) hostedRetryBudget(it factory.Item) (budget, spent float64, err error) {
	budget = it.Cap
	if budget <= 0 {
		policy, perr := h.config.Store.OrgPolicy()
		if perr != nil {
			return 0, 0, perr
		}
		budget = policy.Factory.JobBudgetUSD
	}
	spent = factory.JobLifetimeSpent(it)
	if fc := h.config.FactoryMeter; fc != nil {
		billed, serr := h.config.Store.FactoryJobSpend(it.ID)
		if serr != nil {
			return 0, 0, serr
		}
		spent = max(spent, billed.USD+fc.state.jobHeld(it.ID))
	}
	return budget, spent, nil
}

type retryRoute struct {
	hosted bool
	models []string // nil allows any model; non-empty pins the hosted runner's model
}

// jobRunHistory inspects non-cleared worker receipts and the Factory meter
// ledger to see whether it has already run on hosted or direct runners.
func (h *Handler) jobRunHistory(it factory.Item) (ranHosted, ranDirect bool, err error) {
	for _, receipt := range it.ReportReceipts {
		if receipt.Cleared || receipt.Handle == "" {
			continue
		}
		if receipt.Handle == factory.ServerRunnerHandle {
			ranHosted = true
		} else {
			ranDirect = true
		}
	}
	if h.config.Store != nil && it.ID > 0 {
		billed, serr := h.config.Store.FactoryJobSpend(it.ID)
		if serr != nil {
			return false, false, serr
		}
		if billed.USD > 0 {
			ranHosted = true
		}
	}
	return ranHosted, ranDirect, nil
}

// jobRetryRoute decides whether a job's retry will run on an organization
// hosted runner (through the model door) or on a direct OpenRouter runner.
// When the door is absent every job is direct; when both kinds of runner are
// eligible or none can be identified, the route is refused rather than guessed.
func (h *Handler) jobRetryRoute(it factory.Item) (retryRoute, string) {
	if h.config.FactoryMeter == nil {
		return retryRoute{}, ""
	}
	owner, solo := it.Person(), h.mode() == api.FactorySolo
	var liveHosted, liveDirect bool
	var hostedModels []string
	if h.workers != nil {
		cutoff := h.workers.now().Add(-h.runnerOfflineAfter())
		h.workers.mu.RLock()
		for _, row := range h.workers.credentials {
			w := row.Worker
			if row.Asleep || row.Needs != "" || !row.Last.After(cutoff) || !h.workerSessionLive(row) ||
				(it.WorktreeMachine != "" && it.WorktreeMachine != w.Machine) {
				continue
			}
			switch {
			case lease.ServerRunner(w) && owner != "":
				liveHosted = true
				if m := strings.TrimSpace(row.Model); m != "" && !slices.Contains(hostedModels, m) {
					hostedModels = append(hostedModels, m)
				}
			case !lease.ServerRunner(w) && (solo || (owner != "" && w.Handle == owner)):
				liveDirect = true
			}
		}
		h.workers.mu.RUnlock()
	}
	ranHosted, ranDirect, err := h.jobRunHistory(it)
	if err != nil {
		return retryRoute{}, factoryLimitCheck
	}
	switch {
	case ranDirect && !ranHosted && (liveDirect || !liveHosted):
		return retryRoute{}, ""
	case liveHosted && liveDirect:
		return retryRoute{}, bothRunnersRefusalWords
	case liveHosted:
		if ranDirect && !ranHosted {
			return retryRoute{}, "This job ran on a personal runner. Reconnect that runner and try again."
		}
		if len(hostedModels) > 1 {
			return retryRoute{}, "The organization's runners disagree on their model. Give them the same model and try again."
		}
		pin := h.textModel("")
		model := firstNonEmpty(strings.Join(hostedModels, ""), pin)
		if model != "" && (!factory.ModelID(model) || (pin != "" && pin != model)) {
			return retryRoute{}, "The organization runner's model setting does not match the server."
		}
		if model != "" {
			return retryRoute{hosted: true, models: []string{model}}, ""
		}
		return retryRoute{hosted: true}, ""
	case liveDirect:
		if ranHosted {
			return retryRoute{}, "This job ran on the organization's runner. Wait for an organization runner to come online and try again."
		}
		return retryRoute{}, ""
	case ranHosted:
		return retryRoute{}, "No organization runner is online for this job. Wait for a runner and try again."
	default:
		return retryRoute{}, "No eligible runner is online for this job. Connect a runner and try again."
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

func (h *Handler) refuseHostedProof(w http.ResponseWriter, it factory.Item) bool {
	if !h.hostedProof(it) {
		return false
	}
	h.fail(w, http.StatusConflict, hostedProofRefusalWords)
	return true
}

// hostedRoute reports whether a job belongs to the organization's hosted
// runners using the same route decision as Try again and Start now handoffs.
func (h *Handler) hostedRoute(it factory.Item) bool {
	route, refusal := h.jobRetryRoute(it)
	return (route.hosted && refusal == "") ||
		(refusal != "" && refusal != bothRunnersRefusalWords && refusal != factoryLimitCheck && h.hostedProof(it))
}

// hostedProof says whether a landed proof belongs to the organization's hosted
// runners, refusing Send back even if the runner is momentarily offline.
func (h *Handler) hostedProof(it factory.Item) bool {
	if h.config.FactoryMeter == nil {
		return false
	}
	ranHosted, ranDirect, err := h.jobRunHistory(it)
	if err != nil || ranHosted {
		return true
	}
	if ranDirect {
		return false
	}
	if h.workers != nil {
		h.workers.mu.RLock()
		defer h.workers.mu.RUnlock()
		for _, row := range h.workers.credentials {
			if lease.ServerRunner(row.Worker) && (it.WorktreeMachine == "" || row.Worker.Machine == it.WorktreeMachine) {
				return true
			}
		}
	}
	return false
}

func (h *Handler) offersProofSendBack(r *http.Request, it factory.Item, caller string) bool {
	if h.config.Store == nil || h.config.TaskCommentEstimate == nil || h.workers == nil ||
		caller == "" || isBotCall(r) || h.mode() != api.FactorySolo && it.Person() != factory.NormalizeHandle(caller) ||
		!quoteCapableJob(it) || h.hostedProof(it) {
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
