package serve

import (
	"errors"
	"fmt"
	"math"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
)

type commentTurn struct {
	// message is a project agent message's quote ([Handler.estimateAgentMessage]),
	// never a task comment's, so neither approval stands for the other.
	message                                                bool
	ws, task, asker, chat, agent, crew, model, text, title string
}

type commentQuote struct {
	turn    commentTurn
	expires time.Time
	usd     float64
}

type commentQuotes struct {
	mu    sync.Mutex
	items map[string]commentQuote
}

var errCommentApproval = errors.New("approve a current estimate for this exact comment")

var errCommentQuotesFull = errors.New("too many pending comment estimates")

// put keeps turn's quote of usd until expiry after now and answers its
// approval, dropping lapsed quotes first.
func (q *commentQuotes) put(turn commentTurn, usd float64, now time.Time, expiry time.Duration) (string, time.Time, error) {
	token, err := newQuoteToken()
	if err != nil {
		return "", time.Time{}, err
	}
	expires := now.Add(expiry)
	q.mu.Lock()
	defer q.mu.Unlock()
	for id, old := range q.items {
		if !now.Before(old.expires) {
			delete(q.items, id)
		}
	}
	if len(q.items) >= 128 {
		return "", time.Time{}, errCommentQuotesFull
	}
	if q.items == nil {
		q.items = make(map[string]commentQuote)
	}
	q.items[token] = commentQuote{turn, expires, usd}
	return token, expires, nil
}

func (q *commentQuotes) take(token string, turn commentTurn, now time.Time, usd float64) (float64, error) {
	q.mu.Lock()
	defer q.mu.Unlock()
	got, ok := q.items[token]
	if !ok || got.turn != turn || !now.Before(got.expires) || usd > got.usd {
		return 0, errCommentApproval
	}
	delete(q.items, token)
	return got.usd, nil
}

func (h *Handler) checkCommentTurn(w http.ResponseWriter, r *http.Request, ws factory.OrgWorkstream, v wsViewer, body api.TaskComment) (commentTurn, bool) {
	person := h.orgActor(r)
	_, agent := agentCallOf(r)
	if person == "" || agent || v.Agent != nil {
		h.fail(w, http.StatusForbidden, "a named agent comment needs a signed-in person")
		return commentTurn{}, false
	}
	text := strings.TrimSpace(body.Text)
	if !chatIDPattern.MatchString(body.AgentChat) || body.Model == "" || !factory.ModelID(body.Model) ||
		(body.Kind != "" && body.Kind != factory.TaskEventComment) || body.Offer != nil ||
		text == "" || len(text) > api.AgentMessageMost {
		h.fail(w, http.StatusUnprocessableEntity, "name your agent chat, model and comment")
		return commentTurn{}, false
	}
	chat, ok := h.chatOf(w, ws, person, body.AgentChat)
	if !ok {
		return commentTurn{}, false
	}
	p, err := h.chatPersona(ws, agentSeat{ws.ID, person, chat})
	if err != nil || p == nil {
		h.fail(w, http.StatusConflict, "choose a chat with a named agent that is available here")
		return commentTurn{}, false
	}
	if can, line := h.agentCannot(ws, v, chat); !can {
		h.fail(w, http.StatusConflict, line)
		return commentTurn{}, false
	}
	return commentTurn{ws: ws.ID, task: r.PathValue("tid"), asker: person, chat: chat, agent: p.ID, crew: crewForPersona(p), model: h.textModel(body.Model), text: text}, true
}

func (h *Handler) commentTurnPrice(w http.ResponseWriter, r *http.Request, turn commentTurn, text string) (float64, bool) {
	if h.config.TaskCommentEstimate == nil {
		h.fail(w, http.StatusConflict, "the server cannot estimate the selected model")
		return 0, false
	}
	usd, err := h.config.TaskCommentEstimate(r.Context(), h.orgModelKey(), turn.model, text)
	if err != nil || usd < 0 || math.IsNaN(usd) || math.IsInf(usd, 0) {
		h.fail(w, http.StatusUnprocessableEntity, "the selected model is unavailable, disallowed or unpriced")
		return 0, false
	}
	return usd, true
}

func (h *Handler) estimateTaskComment(w http.ResponseWriter, r *http.Request) {
	ws, v, ok := h.writablePart(w, r)
	if !ok {
		return
	}
	var body api.TaskComment
	if !h.decode(w, r, &body, false) {
		return
	}
	turn, ok := h.checkCommentTurn(w, r, ws, v, body)
	if !ok {
		return
	}
	tasks, err := h.readTasks(r, ws)
	if h.failed(w, err) {
		return
	}
	task, found := findTask(tasks, turn.task)
	if !found {
		h.fail(w, http.StatusNotFound, "that task is no longer here")
		return
	}
	turn.title = task.Title
	usd, ok := h.commentTurnPrice(w, r, turn, turn.prompt())
	if !ok || h.projectSpendRefused(w, h.checkProjectMonthlyCap(ws.ID, usd)) ||
		h.crewSpendRefused(w, h.checkCrewMonthlyCap(turn.crew, usd)) {
		return
	}
	token, expires, err := h.commentQuotes.put(turn, usd, h.clock(), 2*time.Minute)
	if errors.Is(err, errCommentQuotesFull) {
		h.fail(w, http.StatusTooManyRequests, err.Error())
		return
	}
	if h.failed(w, err) {
		return
	}
	h.write(w, http.StatusOK, api.TaskCommentEstimate{USD: usd, Approval: token, ExpiresAt: expires})
}

func (c commentTurn) prompt() string {
	return fmt.Sprintf("On task %q (%s), I commented:\n%s", c.title, c.task, c.text)
}
