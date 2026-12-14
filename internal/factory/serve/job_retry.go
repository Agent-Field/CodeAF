package serve

import (
	"errors"
	"log/slog"
	"math"
	"net/http"
	"slices"
	"strings"
	"sync"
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
		if !proof && (it.Failure == nil || it.Failure.Step == "" || factory.UnderWay(it) || factory.RecoveryPaused(it)) {
			h.fail(w, http.StatusConflict, "retry needs a settled failed step")
			return
		}
		model, hosted := body.Model, false
		if proof {
			if h.refuseHostedProof(w, it) {
				return
			}
			model = h.textModel(model)
		} else {
			models, server, refusal := h.retryModels(it)
			if refusal != "" {
				h.fail(w, http.StatusConflict, refusal)
				return
			}
			if models != nil && !slices.Contains(models, model) {
				h.fail(w, http.StatusConflict, "Choose a runner model for this job ("+strings.Join(models, ", ")+") and get a new estimate.")
				return
			}
			hosted = server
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
		q := taskRetryQuote{hosted: hosted, task: factory.JobTaskID(it.ID), person: factory.NormalizeHandle(who), rev: *body.Rev,
			input: api.TaskRetry{Model: model, CapUSD: body.CapUSD}}
		if proof {
			q.input.Scope = "proof"
			q.sourceScopeKey = words
		}
		if h.teamResourceRefused(w, h.config.Store.CheckJobTeamExecution(it, "")) {
			return
		}
		budget := lease.RetryBudget{USD: body.CapUSD, QuoteID: body.QuoteID}
		spent := factory.JobLifetimeSpent(it)
		var meter *factoryMeterState
		if fc := h.config.FactoryMeter; !proof && fc != nil {
			meter = fc.state
			// A waiting runner can pull as soon as the job is saved.
			meter.mu.Lock()
			ledger, jobOnly, readErr := h.config.Store.FactoryRunSpend(it.ID, it.MeterRun)
			_, outstanding := meter.held[jobPool(it.ID, it.MeterRun)]
			if estimate {
				meter.mu.Unlock()
			} else {
				defer meter.mu.Unlock()
			}
			if h.failed(w, readErr) {
				return
			}
			if !hosted && (ledger > 0 || outstanding) {
				h.fail(w, http.StatusConflict, previousRoute)
				return
			}
			if hosted && outstanding && !estimate {
				h.fail(w, http.StatusConflict, "Wait for the job's model call to finish before approving.")
				return
			}
			if hosted {
				spent = factory.HostedSpent(it, ledger, jobOnly)
				budget.Hosted = &factory.HostedRetry{ID: body.QuoteID, Spent: spent, Billed: ledger}
			}
		}
		if (estimate || !proof) && it.Cap > 0 && spent+body.CapUSD > it.Cap {
			h.fail(w, http.StatusUnprocessableEntity, "the retry cap exceeds the remaining job budget")
			return
		}
		if estimate {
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
			err = doors.RetryFailedStep(it.ID, *body.Rev, q.input.Model, budget, check)
		}
		committed := err == nil
		if !committed && found && q.matches(approved) {
			// A secondary lease-file write may fail after the job saved.
			// The durable quote identity, rather than the secondary error,
			// decides whether the caller's paid round was accepted.
			saved, _, readErr := h.config.Store.GetReadOnly(it.ID)
			committed = readErr == nil && (saved.ModelQuote != nil && saved.ModelQuote.ID == body.QuoteID ||
				!proof && saved.HostedRetry != nil && saved.HostedRetry.ID == body.QuoteID)
			if committed {
				slog.Error("factory retry committed but lease bookkeeping failed", "job", it.ID, "error", err)
				err = nil
			}
		}
		if committed {
			delete(quotes.items, body.QuoteID)
			if meter != nil {
				meter.dropLocked(it.ID)
			}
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

func (h *Handler) refuseHostedProof(w http.ResponseWriter, it factory.Item) bool {
	if !h.hostedProof(it) {
		return false
	}
	h.fail(w, http.StatusConflict, "Sending a proof back isn't available on the organization's runners yet. Try again works.")
	return true
}

// A direct proof can be quoted before its worker connects. Refuse a hosted
// job even when the original runner has since gone offline.
func (h *Handler) hostedProof(it factory.Item) bool {
	var direct bool
	for _, receipt := range it.ReportReceipts {
		if receipt.Cleared || receipt.Handle == "" {
			continue
		}
		if receipt.Handle == factory.ServerRunnerHandle {
			return true
		}
		direct = true
	}
	if hosted, approved := it.RetryRoute(); approved {
		return hosted
	}
	if h.config.FactoryMeter == nil || h.workers == nil {
		return false
	}
	billed, _, err := h.config.Store.FactoryRunSpend(it.ID, it.MeterRun)
	if err != nil || billed > 0 {
		return true
	}
	if direct {
		return false
	}
	h.workers.mu.RLock()
	defer h.workers.mu.RUnlock()
	for _, row := range h.workers.credentials {
		if lease.ServerRunner(row.Worker) && (it.WorktreeMachine == "" || row.Worker.Machine == it.WorktreeMachine) {
			return true
		}
	}
	return false
}

func (h *Handler) offersProofSendBack(r *http.Request, it factory.Item, caller string) bool {
	if h.config.Store == nil || h.config.TaskCommentEstimate == nil || h.workers == nil ||
		caller == "" || isBotCall(r) || h.mode() != api.FactorySolo && it.Person() != factory.NormalizeHandle(caller) ||
		!quoteCapableJob(it) {
		return false
	}
	if _, err := run.ProofSendBackBudget(it); err != nil || h.hostedProof(it) {
		return false
	}
	h.workers.mu.RLock()
	defer h.workers.mu.RUnlock()
	return h.workers.desk != nil && h.workers.err == nil
}

func (row *registeredWorker) retryMachine(solo bool) [2]string {
	if solo {
		return [2]string{"", row.Worker.Machine}
	}
	return [2]string{row.Worker.Handle, row.Worker.Machine}
}

func (h *Handler) liveRetrySlot(row registeredWorker, cutoff time.Time) bool {
	return !row.Asleep && row.Needs == "" && row.Last.After(cutoff) && h.workerSessionLive(row)
}

// Older direct workers reload Task models when opening a conversation.
func (row *registeredWorker) retryModel(local factory.RunnerModels) string {
	if !row.ModelRefreshed && !lease.ServerRunner(row.Worker) && local.Launch != "" {
		if local.OneModel {
			return local.Launch
		}
		return ""
	}
	return row.Model
}

// A conflicting registration can arrive after approval, even during a long poll.
func (h *Handler) retryPinsAgreeLocked(current registeredWorker, local factory.RunnerModels, solo bool, cutoff time.Time) bool {
	model := current.retryModel(local)
	for _, row := range h.workers.credentials {
		if row.retryModel(local) != model && row.retryMachine(solo) == current.retryMachine(solo) && h.liveRetrySlot(row, cutoff) {
			return false
		}
	}
	return true
}

const previousRoute = "This job needs its previous model route. Reconnect the original runner and get a new estimate."

// retryModels chooses the route across all eligible runners, before looking
// at the requested model. A model choice must never decide how a job pays.
func (h *Handler) retryModels(it factory.Item) ([]string, bool, string) {
	const unavailable = "No eligible runner can run this job with the allowed models. Check the runners and get a new estimate."
	if h.workers == nil {
		return []string{}, false, unavailable
	}
	owner, solo := it.Person(), h.mode() == api.FactorySolo
	// Any live slot can win a pull, including one attached before a restart.
	cutoff := h.clock().Add(-h.runnerOfflineAfter())
	type machine struct {
		model                   string
		server, ready, conflict bool
	}
	var local factory.RunnerModels
	if h.config.RunnerModels != nil {
		local = h.config.RunnerModels()
	}
	machines := map[[2]string]machine{}
	h.workers.mu.RLock()
	for _, row := range h.workers.credentials {
		w := row.Worker
		if it.WorktreeMachine != "" && it.WorktreeMachine != w.Machine ||
			!solo && (owner == "" || w.Handle != owner && !lease.ServerRunner(w)) || !h.liveRetrySlot(row, cutoff) {
			continue
		}
		key := row.retryMachine(solo)
		m, seen := machines[key]
		model := row.retryModel(local)
		m.conflict = m.conflict || seen && m.model != model
		m.ready = m.ready || row.RetryReady
		m.server, m.model = lease.ServerRunner(w), model
		machines[key] = m
	}
	h.workers.mu.RUnlock()

	pin := h.textModel("")
	if local.OneModel && local.Launch != "" {
		if pin != "" && pin != local.Launch {
			return []string{}, false, unavailable
		}
		pin = local.Launch
	}
	if !factory.ModelID(pin) {
		return []string{}, false, unavailable
	}
	models := []string{}
	var hosted bool
	canHost := sync.OnceValue(func() bool {
		access, _ := h.workers.githubAccess()
		return access[owner]
	})
	for _, m := range machines {
		if !m.ready || m.server && (h.config.FactoryMeter == nil || !canHost()) {
			continue
		}
		if m.conflict {
			return []string{}, false, "Runners on the same machine use different models. Give them the same model setting and get a new estimate."
		}
		model := m.model
		if !factory.ModelID(model) || pin != "" && model != "" && model != pin {
			continue
		}
		if len(models) > 0 && hosted != m.server {
			return []string{}, false, "This job's runners reach models in different ways. Leave only one kind of runner online and get a new estimate."
		}
		hosted = m.server
		models = append(models, firstNonEmpty(pin, model))
	}
	if len(models) == 0 {
		return models, false, unavailable
	}
	var serverReceipt bool
	for _, receipt := range it.ReportReceipts {
		if receipt.Cleared || receipt.Handle == "" {
			continue
		}
		serverReceipt = receipt.Handle == factory.ServerRunnerHandle
		if hosted != serverReceipt {
			return []string{}, false, previousRoute
		}
	}
	// Older retries and chat handoffs gave server runners a direct quote.
	// Its pre-call receipt identifies that route. Only a new approval
	// can discard the unused quote, never a pull of the old job.
	if q := it.ModelQuote; hosted && q != nil {
		if !serverReceipt || q.Hold != "" || q.ChargedUSD != 0 {
			return []string{}, false, previousRoute
		}
	} else if prior, approved := it.RetryRoute(); approved && hosted != prior {
		return []string{}, false, previousRoute
	}
	if slices.Contains(models, "") {
		return nil, hosted, ""
	}
	slices.Sort(models)
	return slices.Compact(models), hosted, ""
}
