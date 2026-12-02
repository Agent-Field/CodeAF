package serve

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/Agent-Field/codeaf/internal/cell"
	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
	"github.com/Agent-Field/codeaf/internal/factory/store"
)

const maxAfiPlanningQuoteUSD = .25

func afiPlanningDigest(text string) string {
	digest := sha256.Sum256([]byte(text))
	return hex.EncodeToString(digest[:])
}

func (h *Handler) quoteAfiPlanning(w http.ResponseWriter, r *http.Request) {
	ws, v, ok := h.findWorkstream(w, r)
	if !ok {
		return
	}
	asker := h.orgActor(r)
	_, agent := agentCallOf(r)
	if asker == "" || agent || v.Agent != nil || !v.canWrite(ws) {
		h.fail(w, http.StatusForbidden, "A planning quote needs a signed-in editor")
		return
	}
	if h.config.AfiPlanningEstimate == nil {
		h.fail(w, http.StatusNotFound, "This server does not quote planning turns")
		return
	}
	rev, ok := h.ifMatch(w, r)
	if !ok {
		return
	}
	var body api.AfiPlanningQuoteRequest
	if !h.decode(w, r, &body, false) {
		return
	}
	text := strings.TrimSpace(body.Text)
	if text == "" || len(text) > api.AgentMessageMost || body.Seq == nil || *body.Seq < 0 {
		h.fail(w, http.StatusUnprocessableEntity, "Supply the planning message and conversation sequence")
		return
	}
	chat, ok := h.chatOf(w, ws, asker, body.Chat)
	if !ok {
		return
	}
	if can, words := h.agentCannot(ws, v, chat); !can {
		h.fail(w, http.StatusConflict, words)
		return
	}
	if err := h.checkAfiSpend(ws.ID, asker, true); h.afiSpendPolicyRefused(w, err) || h.failed(w, err) {
		return
	}
	seat := agentSeat{ws.ID, asker, chat}
	persona, err := h.chatPersona(ws, seat)
	if h.failed(w, err) {
		return
	}
	if persona != nil {
		h.fail(w, http.StatusConflict, "Planning quotes apply to private Afi conversations")
		return
	}
	prefs, err := h.readAfiPreferences(ws.ID, asker)
	if h.failed(w, err) {
		return
	}
	if rev != prefs.Rev {
		h.taskRefused(w, store.ErrTaskStale)
		return
	}
	planningModel := h.afiPlanningModel(seat, prefs.PlanningModel)
	if planningModel == "" {
		h.fail(w, http.StatusConflict, "Choose a planning model first")
		return
	}
	price, err := h.config.AfiPlanningEstimate(r.Context(), h.orgModelKey(), planningModel, text)
	if err != nil || !validSummaryCost(price) || price > maxAfiPlanningQuoteUSD {
		h.fail(w, http.StatusUnprocessableEntity, "This planning model is unavailable or too expensive")
		return
	}
	now := h.clock()
	id, err := cell.NewID(now)
	if h.failed(w, err) {
		return
	}
	quote := store.AfiPlanningQuote{
		ID: "afi_plan_" + id, WS: ws.ID, Person: asker, Chat: chat, Seq: *body.Seq, PrefsRev: rev,
		Model: planningModel, Digest: afiPlanningDigest(text), USD: price, Expires: now.Add(2 * time.Minute),
	}
	seq, err := h.afiPlanningSequence(seat)
	if err != nil || seq != *body.Seq {
		h.taskRefused(w, store.ErrTaskStale)
		return
	}
	if h.taskRefused(w, h.config.Store.QuoteAfiPlanning(quote, now)) {
		return
	}
	h.write(w, http.StatusOK, api.AfiPlanningQuote{QuoteID: quote.ID, Model: quote.Model, USD: quote.USD,
		Seq: quote.Seq, Rev: quote.PrefsRev, ExpiresAt: quote.Expires})
}

func (h *Handler) afiPlanningSequence(seat agentSeat) (int, error) {
	d := &h.agentDesk
	d.mu.Lock()
	defer d.mu.Unlock()
	if !h.chatExists(seat) {
		return 0, errChatNotHere
	}
	a := h.agentOfLocked(seat)
	if a.state.State != api.AgentIdle || seat.chat != "" && !a.runEnded() {
		return 0, errAgentBusy
	}
	return a.seq, nil
}

func (h *Handler) startQuotedAfiPlanning(ws factory.OrgWorkstream, v wsViewer, asker, chat, text, tz, quoteID string) error {
	seat := agentSeat{ws.ID, asker, chat}
	seq, err := h.afiPlanningSequence(seat)
	if err != nil {
		return err
	}
	prefs, err := h.readAfiPreferences(ws.ID, asker)
	if err != nil {
		return err
	}
	q, err := h.reserveAfiPlanning(v, store.AfiPlanningQuote{
		ID: quoteID, WS: ws.ID, Person: asker, Chat: chat, Seq: seq,
		PrefsRev: prefs.Rev, Model: h.afiPlanningModel(seat, prefs.PlanningModel), Digest: afiPlanningDigest(text),
	}, h.clock())
	if err != nil {
		return err
	}
	if err := h.startAgentTurnApproved(ws, v, asker, chat, text, tz, false, nil, nil, &q, nil); err != nil {
		// The seat may have changed while the reservation was written. No
		// provider attempt was dispatched, so settle the reservation at zero.
		_ = h.config.Store.SettleAfiPlanning(q, 0)
		return err
	}
	return nil
}

func (h *Handler) reserveAfiPlanning(v wsViewer, q store.AfiPlanningQuote, now time.Time) (store.AfiPlanningQuote, error) {
	return h.config.Store.ReserveAfiPlanning(q, now, func(price float64) error {
		ws, found, err := h.config.Store.Workstream(q.WS)
		if err != nil {
			return err
		}
		if !found || ws.ArchivedAt != nil || !v.canWrite(ws) {
			return store.ErrTaskGone
		}
		if err := h.checkAfiSpend(q.WS, q.Person, true); err != nil {
			return err
		}
		if ws.Space {
			if limit, spent := h.spaceMonth(ws.ID); spent+price >= limit {
				return errors.New(spaceAtLimit)
			}
		}
		if ws.BudgetUSD != nil {
			spent, err := h.config.Store.WorkstreamSpend()
			if err != nil {
				return err
			}
			if spent[ws.ID]+price >= *ws.BudgetUSD {
				return errSummaryWorkstreamCap
			}
		}
		if err := h.checkProjectMonthlyCap(ws.ID, price); err != nil {
			return err
		}
		return h.checkOrgMonthlyCap(price)
	})
}

// afiPlanningModel is the model a planning turn in seat is quoted and run on:
// the chat's stored model when it was made on one ([Handler.chatModel]),
// otherwise the person's planning model. "" when neither is set.
func (h *Handler) afiPlanningModel(seat agentSeat, planningModel string) string {
	if m := h.chatModel(seat); m != "" {
		return m
	}
	if planningModel == "" {
		return ""
	}
	return h.textModel(planningModel)
}

// textModel is the model a text call that names model runs on
// ([Config.TextModel]).
func (h *Handler) textModel(model string) string {
	if h.config.TextModel != nil {
		if pinned := h.config.TextModel(model); pinned != "" {
			return pinned
		}
	}
	return model
}
