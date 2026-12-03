package serve

import (
	"net/http"
	"sync"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory/api"
)

// ── A RUNNER CHAT'S WORKING STATE ──────────────────────────────────────────
//
// This server never runs a chat made with run_on (chat_run_on.go), so its own
// agent state for one is always idle. The computer that runs it says instead:
// POST /v1/workstreams/{id}/chats/{chat}/state {state: working|idle}. It is
// kept in memory like a driver's hand, and a working that is not said again
// within chatRunOnStateTTL lapses to idle, so a laptop that sleeps mid-turn
// does not read as working forever. Only the chat's own person may say it
// (anyone else does not find the chat), and only of a chat run on a computer.

// chatRunOnStateTTL is how long a computer's working lasts unless said again.
const chatRunOnStateTTL = 90 * time.Second

// runOnStates is when each runner chat's working lapses.
type runOnStates struct {
	mu    sync.Mutex
	until map[agentSeat]time.Time
}

// runOnWorking is whether seat's computer said it is working, not yet lapsed.
func (h *Handler) runOnWorking(seat agentSeat) bool {
	h.runOnStates.mu.Lock()
	defer h.runOnStates.mu.Unlock()
	until, ok := h.runOnStates.until[seat]
	if ok && !h.clock().Before(until) {
		delete(h.runOnStates.until, seat)
		return false
	}
	return ok
}

// setChatRunOnState is POST /v1/workstreams/{id}/chats/{chat}/state.
func (h *Handler) setChatRunOnState(w http.ResponseWriter, r *http.Request) {
	ws, v, ok := h.findWorkstream(w, r)
	if !ok {
		return
	}
	if !v.canWrite(ws) {
		h.fail(w, http.StatusForbidden, errWorkstreamNoWrite.Error())
		return
	}
	person := h.orgActor(r)
	chat, ok := h.chatOf(w, ws, person, r.PathValue("chat"))
	if !ok {
		return
	}
	if chat == "" {
		h.fail(w, http.StatusNotFound, errChatNotHere.Error())
		return
	}
	var body api.ChatRunOnState
	if !h.decode(w, r, &body, false) {
		return
	}
	if body.State != api.AgentWorking && body.State != api.AgentIdle {
		h.fail(w, http.StatusUnprocessableEntity, `state is "working" or "idle"`)
		return
	}
	seat := agentSeat{ws.ID, person, chat}
	if h.chatRunsOn(seat) == "" {
		h.fail(w, http.StatusConflict, "This chat runs on the server, which says its state itself.")
		return
	}
	h.runOnStates.mu.Lock()
	if h.runOnStates.until == nil {
		h.runOnStates.until = map[agentSeat]time.Time{}
	}
	if body.State == api.AgentWorking {
		h.runOnStates.until[seat] = h.clock().Add(chatRunOnStateTTL)
	} else {
		delete(h.runOnStates.until, seat)
	}
	h.runOnStates.mu.Unlock()
	out := api.ChatRunOnState{State: body.State}
	if body.State == api.AgentWorking {
		out.TTL = int(chatRunOnStateTTL / time.Second)
	}
	h.write(w, http.StatusOK, out)
}
