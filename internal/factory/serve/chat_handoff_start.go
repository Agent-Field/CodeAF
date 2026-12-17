package serve

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
	"github.com/Agent-Field/codeaf/internal/factory/record"
	"github.com/Agent-Field/codeaf/internal/factory/store"
)

var errHandoffQuote = errors.New("get a new quote for this chat handoff")

const freshWorkstreamHandoffQuote = "get a new quote with a fresh client_id for this chat handoff"

const (
	handoffQuoteTTL  = 2 * time.Minute
	handoffQuotesMax = 128
)

type handoffStartQuote struct {
	digest [32]byte
	view   api.ChatHandoffQuote
}

func (h *Handler) queuedChatHandoff(w http.ResponseWriter, r *http.Request, body api.NewJob, home factory.OrgWorkstream, stages []factory.Stage, copied *factory.PipelineCopy, decided, preview bool) {
	if !h.requireVerb(w, h.config.Store != nil && h.seam.NewJobQueued != nil) {
		return
	}
	clientID := r.Header.Get(api.JobCreateClientIDHeader)
	if body.Assignee == nil || !api.ValidJobCreateClientID(clientID) || preview == (body.HandoffQuote != "") {
		h.fail(w, http.StatusUnprocessableEntity, "a Start now handoff needs a client_id and an approved quote")
		return
	}
	by, err := h.callerHandle(r)
	if h.failed(w, err) {
		return
	}
	by = factory.NormalizeHandle(by)
	if by == "" || isBotCall(r) {
		h.fail(w, http.StatusForbidden, "a signed-in person must hand off the chat")
		return
	}
	if body.Workstream != "" && home.ID == "" {
		h.fail(w, http.StatusConflict, "this Factory does not keep organization workstreams")
		return
	}
	if home.ID != "" && len(home.Jobs) >= workstreamListMost {
		h.partRefused(w, invalidf("a workstream keeps at most %d jobs", workstreamListMost))
		return
	}
	marker, _ := r.Context().Value(jobCreateMarkerKey{}).(string)
	if !preview && marker == "" {
		h.fail(w, http.StatusUnprocessableEntity, "a Start now handoff requires a recoverable create")
		return
	}
	token := body.HandoffQuote
	body.HandoffQuote = ""
	now := h.clock().UTC()
	draft, err := h.seam.NewJobQueued(r.Context(), body.Repo, body.Title, body.Text, func(it *factory.Item) error {
		it.Ask = &factory.JobAsk{Text: body.Text, By: by, At: now, Source: body.Source, FromRef: body.FromRef}
		it.Assignee, it.Marked, it.CreateMarker = *body.Assignee, true, marker
		it.SelectedPipeline = firstNonEmpty(body.Pipeline, "default")
		if stages != nil {
			it.Stages = factory.CopyStages(stages)
			if decided {
				it.DecidePipeline(copied, now)
			}
		}
		it.Cap, err = h.startBudget(r, *it)
		return err
	}, now)
	if h.failed(w, err) {
		return
	}
	if !quoteCapableJob(draft) {
		h.fail(w, http.StatusConflict, "this job uses a model path without an enforceable quote ceiling")
		return
	}
	payload, err := json.Marshal(struct {
		Body               api.NewJob
		Steps              []factory.Stage
		Pipeline           *factory.PipelineCopy
		Rules              *factory.StartRules
		House              *factory.HouseRules
		Model              string
		WorkstreamRevision int
	}{body, draft.Stages, draft.PipelineCopy, draft.StartRules, draft.House, draft.FactoryModel, home.Rev})
	if h.failed(w, err) {
		return
	}
	digest := sha256.Sum256(append([]byte(by+"\x00"+clientID+"\x00"), payload...))
	if preview {
		h.recordHandoffQuote(w, digest, draft.Cap, now)
		return
	}
	// A quote binds the client id. The durable create request holds that
	// caller's client-id lock through checking the quote and writing the job.
	h.handoffMu.Lock()
	q, ok := h.handoffQuotes[token]
	ok = ok && q.digest == digest && h.clock().Before(q.view.ExpiresAt) && q.view.CapUSD == draft.Cap
	h.handoffMu.Unlock()
	if !ok {
		words := errHandoffQuote.Error()
		if home.ID != "" {
			words = freshWorkstreamHandoffQuote
		}
		h.fail(w, http.StatusConflict, words)
		return
	}
	// On a hosted route (including when the organization's registered runner is
	// momentarily asleep, offline, or misconfigured), the model door enforces
	// draft.Cap, so omit the direct provider quote that server runners cannot run.
	route, refusal := h.jobRetryRoute(draft)
	hosted := (route.hosted && refusal == "") ||
		(refusal != "" && refusal != bothRunnersRefusalWords && h.hostedProof(draft))
	if !hosted || draft.Cap <= 0 {
		draft.ModelQuote = &factory.JobModelQuote{ID: token, USD: draft.Cap, BeforeUSD: factory.JobLifetimeSpent(draft)}
	}
	var made factory.Item
	if home.ID == "" {
		clearPhase(w)
		made, err = h.config.Store.Create(draft)
		if h.failed(w, err) {
			return
		}
	} else {
		var admitted bool
		made, admitted, err = h.config.Store.CreateQueuedWorkstreamJob(draft, home.ID, func(cur factory.OrgWorkstream) error {
			viewer, err := h.wsViewer(r)
			if err != nil {
				return err
			}
			if cur.ID == "" || !viewer.canSee(cur) {
				return errWorkstreamGone
			}
			if !viewer.canWrite(cur) {
				return errWorkstreamNoWrite
			}
			if cur.ArchivedAt != nil {
				return errWorkstreamArchived
			}
			if cur.Rev != home.Rev || !h.clock().Before(q.view.ExpiresAt) {
				return errHandoffQuote
			}
			if len(cur.Jobs) >= workstreamListMost {
				return invalidf("a workstream keeps at most %d jobs", workstreamListMost)
			}
			return h.config.Store.CheckProjectTeamExecution(cur, draft.Repo, draft.SelectedPipeline, "")
		})
		if admitted {
			clearPhase(w)
		}
		if errors.Is(err, errHandoffQuote) {
			h.fail(w, http.StatusConflict, freshWorkstreamHandoffQuote)
			return
		}
		if errors.Is(err, store.ErrOrgTeamResourceDenied) {
			h.teamResourceRefused(w, err)
			return
		}
		if h.partRefused(w, err) {
			return
		}
		h.finishQueuedWorkstreamHandoff(r.Context(), made.ID)
	}
	h.handoffMu.Lock()
	delete(h.handoffQuotes, token)
	h.handoffMu.Unlock()
	if home.ID == "" && h.config.Record != nil && !factory.ReadOnlyHeld(made) {
		_, err := h.config.Record.Append(r.Context(), record.Event{Kind: record.AutoStarted, Job: made.ID, Handle: by, Cost: jobCost(made)})
		if h.failed(w, err) {
			return
		}
	}
	h.write(w, http.StatusCreated, api.JobCreated{Factory: h.factory, ID: made.ID})
}

// The effects are recoverable through either create receipt door. The
// activity record deduplicates retries, and the part event carries the
// admission revision so subscribers can apply it idempotently.
func (h *Handler) finishQueuedWorkstreamHandoff(ctx context.Context, job int) {
	_ = h.config.Store.FinishQueuedWorkstreamJob(job, func(id string, rev int, by string, admitted store.WorkstreamJobAdmission) error {
		key := strconv.Itoa(job)
		if h.config.Record != nil {
			if _, err := h.config.Record.AppendOnce(ctx, record.Event{
				Kind: record.WorkstreamChanged, Verb: "added job", Object: orgObjectWorkstream + id,
				Handle: by, Detail: "job " + key, Actor: record.Actor{Kind: "person", Name: "@" + by},
			}); err != nil {
				return err
			}
			// ONLY AN ADMISSION KEPT AS STARTED IS AUDITED AS AUTO-STARTED.
			// The job's state now is not its admission: one admitted held
			// may have been started since, and one admitted queued held. An
			// admission whose status is unknown claims nothing.
			if admitted == store.AdmittedStarted {
				if _, err := h.config.Record.AppendOnce(ctx, record.Event{Kind: record.AutoStarted, Job: job, Handle: by}); err != nil {
					return err
				}
			}
		}
		if err := h.syncWorkstreamStartPolicy(id); err != nil {
			return err
		}
		ws, found, err := h.config.Store.Workstream(id)
		if err != nil || !found {
			return err
		}
		return h.publishWorkstreamPart(ws, api.PartJobs, key, by, rev, false)
	})
}

func (h *Handler) recordHandoffQuote(w http.ResponseWriter, digest [32]byte, cap float64, now time.Time) {
	if cap <= 0 {
		h.fail(w, http.StatusConflict, "the handoff requires a positive job budget")
		return
	}
	quote := api.ChatHandoffQuote{ID: rand.Text(), CapUSD: cap, ExpiresAt: now.Add(handoffQuoteTTL)}
	h.handoffMu.Lock()
	defer h.handoffMu.Unlock()
	for key, old := range h.handoffQuotes {
		if !now.Before(old.view.ExpiresAt) {
			delete(h.handoffQuotes, key)
		}
	}
	if len(h.handoffQuotes) >= handoffQuotesMax {
		h.fail(w, http.StatusTooManyRequests, "too many chat handoff quotes are open")
		return
	}
	if h.handoffQuotes == nil {
		h.handoffQuotes = make(map[string]handoffStartQuote)
	}
	h.handoffQuotes[quote.ID] = handoffStartQuote{digest: digest, view: quote}
	h.write(w, http.StatusOK, struct {
		Factory api.Factory `json:"factory"`
		api.ChatHandoffQuote
	}{h.factory, quote})
}
