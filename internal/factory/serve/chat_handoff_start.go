package serve

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"net/http"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
	"github.com/Agent-Field/codeaf/internal/factory/record"
)

const (
	handoffQuoteTTL  = 2 * time.Minute
	handoffQuotesMax = 128
)

type handoffStartQuote struct {
	digest [32]byte
	view   api.ChatHandoffQuote
}

func (h *Handler) queuedChatHandoff(w http.ResponseWriter, r *http.Request, body api.NewJob, stages []factory.Stage, copied *factory.PipelineCopy, decided, preview bool) {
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
	if body.Workstream != "" {
		h.fail(w, http.StatusConflict, "this Factory cannot queue a new handoff with workstream membership in one write")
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
		Body     api.NewJob
		Steps    []factory.Stage
		Pipeline *factory.PipelineCopy
		Rules    *factory.StartRules
		House    *factory.HouseRules
		Model    string
	}{body, draft.Stages, draft.PipelineCopy, draft.StartRules, draft.House, draft.FactoryModel})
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
		h.fail(w, http.StatusConflict, "get a new quote for this chat handoff")
		return
	}
	draft.ModelQuote = &factory.JobModelQuote{ID: token, USD: draft.Cap, BeforeUSD: factory.JobLifetimeSpent(draft)}
	clearPhase(w)
	made, err := h.config.Store.Create(draft)
	if h.failed(w, err) {
		return
	}
	h.handoffMu.Lock()
	delete(h.handoffQuotes, token)
	h.handoffMu.Unlock()
	if h.config.Record != nil {
		_, err := h.config.Record.Append(r.Context(), record.Event{Kind: record.AutoStarted, Job: made.ID, Handle: by, Cost: jobCost(made)})
		if h.failed(w, err) {
			return
		}
	}
	h.write(w, http.StatusCreated, api.JobCreated{Factory: h.factory, ID: made.ID})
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
