package serve

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
	"github.com/Agent-Field/codeaf/internal/provider"
)

// ── A PROJECT AGENT MESSAGE PRICED BEFORE SEND ──────────────────────────────
//
// POST .../agent/messages/estimate quotes one message on the model the person
// picks, without running a model, and keeps the quote two minutes beside the
// task comment quotes. A send carrying its approval, for the same text, chat
// and model, runs held to the quote ([provider.QuoteBudget] StrictLimit): the
// turn stops rather than spend past it. Every check an ordinary send meets
// still applies; under Afi's spend permission "ask" the approved quote is the
// asking, exactly as a planning quote is.

// agentMessageQuoteExpiry is how long an approval stands.
const agentMessageQuoteExpiry = 2 * time.Minute

// agentMessageTurn checks a priced message and names what its quote binds.
// It writes the refusal and answers false when the message cannot be priced.
func (h *Handler) agentMessageTurn(w http.ResponseWriter, r *http.Request, ws factory.OrgWorkstream, v wsViewer, body api.AgentMessageNew) (commentTurn, bool) {
	asker := h.orgActor(r)
	if _, agent := agentCallOf(r); asker == "" || agent || v.Agent != nil {
		h.fail(w, http.StatusForbidden, "a priced message needs a signed-in person")
		return commentTurn{}, false
	}
	text := strings.TrimSpace(body.Text)
	if text == "" || len(text) > api.AgentMessageMost || !factory.ModelID(body.Model) ||
		body.PlanningApproved || body.PlanningQuoteID != "" {
		h.fail(w, http.StatusUnprocessableEntity, "a priced message is 1 to 16384 bytes of words and a model")
		return commentTurn{}, false
	}
	chat, ok := h.chatOf(w, ws, asker, body.Chat)
	if !ok {
		return commentTurn{}, false
	}
	if can, cannot := h.agentCannot(ws, v, chat); !can {
		h.fail(w, http.StatusConflict, cannot)
		return commentTurn{}, false
	}
	persona, err := h.chatPersona(ws, agentSeat{ws.ID, asker, chat})
	if h.failed(w, err) {
		return commentTurn{}, false
	}
	turn := commentTurn{message: true, ws: ws.ID, asker: asker, chat: chat, crew: crewForPersona(persona), model: h.textModel(body.Model), text: text}
	if persona != nil {
		turn.agent = persona.ID
	} else if err := h.checkAfiSpend(ws.ID, asker, true); h.afiSpendPolicyRefused(w, err) || h.failed(w, err) {
		return commentTurn{}, false
	}
	return turn, true
}

// agentMessagePrice prices turn and checks the monthly caps it would meet.
func (h *Handler) agentMessagePrice(w http.ResponseWriter, r *http.Request, turn commentTurn) (float64, bool) {
	usd, ok := h.commentTurnPrice(w, r, turn, turn.text)
	if !ok || h.projectSpendRefused(w, h.checkProjectMonthlyCap(turn.ws, usd)) ||
		h.crewSpendRefused(w, h.checkCrewMonthlyCap(turn.crew, usd)) {
		return 0, false
	}
	return usd, true
}

// estimateAgentMessage is POST /v1/workstreams/{id}/agent/messages/estimate.
func (h *Handler) estimateAgentMessage(w http.ResponseWriter, r *http.Request) {
	ws, v, ok := h.findWorkstream(w, r)
	if !ok {
		return
	}
	if !v.canWrite(ws) {
		h.fail(w, http.StatusForbidden, "only its owner and those it is shared with for edit can talk to this workstream's agent")
		return
	}
	if h.config.WorkstreamAgent == nil {
		h.fail(w, http.StatusNotFound, "this organization's server does not run agents")
		return
	}
	var body api.AgentMessageNew
	if !h.decode(w, r, &body, false) {
		return
	}
	if body.Approval != "" {
		h.fail(w, http.StatusUnprocessableEntity, "an estimate takes no approval")
		return
	}
	turn, ok := h.agentMessageTurn(w, r, ws, v, body)
	if !ok {
		return
	}
	usd, ok := h.agentMessagePrice(w, r, turn)
	if !ok {
		return
	}
	now := h.clock()
	token, expires, err := h.commentQuotes.put(turn, usd, now, agentMessageQuoteExpiry)
	if errors.Is(err, errCommentQuotesFull) {
		h.fail(w, http.StatusTooManyRequests, err.Error())
		return
	}
	if h.failed(w, err) {
		return
	}
	h.write(w, http.StatusOK, api.AgentMessageEstimate{USD: usd, Model: turn.model, Estimate: true,
		Basis: api.AgentMessageEstimateBasis, Approval: token, ExpiresAt: expires})
}

// startPricedAgentMessage runs one approved message held to its quote. The
// approval is taken inside the seat's claim, so two sends never share one.
// It answers false, with the refusal written, when the message cannot be priced.
func (h *Handler) startPricedAgentMessage(w http.ResponseWriter, r *http.Request, ws factory.OrgWorkstream, v wsViewer, body api.AgentMessageNew) (bool, error) {
	turn, ok := h.agentMessageTurn(w, r, ws, v, body)
	if !ok {
		return false, nil
	}
	usd, ok := h.agentMessagePrice(w, r, turn)
	if !ok {
		return false, nil
	}
	quote := &provider.QuoteBudget{ID: body.Approval, Model: turn.model, StrictLimit: true}
	return true, h.startAgentTurnWith(ws, v, turn.asker, turn.chat, turn.text, strings.TrimSpace(body.TZ), body.Cards, quote, func(p *AgentPersona) error {
		// The chat must still answer as the agent it was quoted for.
		agent := ""
		if p != nil {
			agent = p.ID
		}
		if agent != turn.agent {
			return errCommentApproval
		}
		approved, err := h.commentQuotes.take(body.Approval, turn, h.clock(), usd)
		if err != nil {
			return err
		}
		quote.USD = approved
		return nil
	})
}

// newQuoteToken is a fresh random approval.
func newQuoteToken() (string, error) {
	var nonce [16]byte
	if _, err := rand.Read(nonce[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(nonce[:]), nil
}
