package serve

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
	"github.com/Agent-Field/codeaf/internal/factory/store"
)

type afiAskQuote struct {
	ws, viewer, task string
	rev, policyRev   int
	answer           api.TaskAnswer
	expires          time.Time
}

type afiAskQuotes struct {
	mu    sync.Mutex
	items map[string]afiAskQuote
}

type afiAskApprovalKey struct{}

var errAfiAskApproval = errors.New("approve a current quote for this exact Ask answer")

func (h *Handler) quoteAfiAskAnswer(w http.ResponseWriter, r *http.Request) {
	ws, v, task, _, ok := h.oneTask(w, r)
	if !ok || !h.followViewer(w, r, v) {
		return
	}
	rev, ok := h.ifMatch(w, r)
	if !ok {
		return
	}
	if rev != task.Rev {
		h.taskRefused(w, store.ErrTaskStale)
		return
	}
	var req api.AfiAskAnswerQuoteRequest
	if !h.decode(w, r, &req, false) {
		return
	}
	if !req.Approved || req.Ask == "" || !afiCanAnswerTask(task, req.Ask) {
		h.fail(w, http.StatusConflict, "Approve an exact Ask answer that can be kept without starting a run")
		return
	}
	now := h.clock()
	if _, err := factory.AnswerTask(task, req.Ask, req.Option, req.Text, taskActor(v, ws), afiBy, taskFallback(ws), h.newTaskID("te_"), now); h.taskRefused(w, err) {
		return
	}
	policy, err := h.readAfiPermission(ws.ID, v.Handle, afiAskAnswers)
	if h.failed(w, err) {
		return
	}
	if policy.Mode == "never" {
		h.fail(w, http.StatusForbidden, "Afi's Ask answer permission is Never")
		return
	}
	var nonce [16]byte
	if _, err := rand.Read(nonce[:]); h.failed(w, err) {
		return
	}
	id := hex.EncodeToString(nonce[:])
	expires := now.Add(2 * time.Minute)
	q := &h.afiAskQuotes
	q.mu.Lock()
	defer q.mu.Unlock()
	for id, old := range q.items {
		if !now.Before(old.expires) {
			delete(q.items, id)
		}
	}
	if len(q.items) >= 128 {
		h.fail(w, http.StatusTooManyRequests, "too many pending Ask quotes")
		return
	}
	if q.items == nil {
		q.items = make(map[string]afiAskQuote)
	}
	q.items[id] = afiAskQuote{ws.ID, v.Handle, task.ID, rev, policy.Rev, req.TaskAnswer, expires}
	h.write(w, http.StatusOK, api.AfiAskAnswerQuote{QuoteID: id, ExpiresAt: expires})
}

func afiCanAnswerTask(t factory.WorkstreamTask, askID string) bool {
	_, job := factory.IsJobTask(t.ID)
	ask, _, open := factory.FindAsk(t, askID)
	return !job && open && !isLimitAsk(ask) && t.CameFrom.OrderID == "" &&
		(t.DoneBy.Kind == factory.TaskByPerson || t.DoneBy.Kind == factory.TaskByAfi)
}

func (d *agentDoor) answerQuotedAsk(ctx context.Context, raw json.RawMessage) (string, error) {
	if !d.PrivateAfiCreation() {
		return "", errAfiAskApproval
	}
	var args struct {
		QuoteID string `json:"quote_id"`
	}
	if err := agentArgs(raw, &args); err != nil {
		return "", err
	}
	q := &d.h.afiAskQuotes
	q.mu.Lock()
	got, ok := q.items[strings.TrimSpace(args.QuoteID)]
	if ok && got.ws == d.id && got.viewer == factory.NormalizeHandle(d.asker) && d.h.clock().Before(got.expires) {
		delete(q.items, strings.TrimSpace(args.QuoteID))
	} else {
		ok = false
	}
	q.mu.Unlock()
	if !ok {
		return "", errAfiAskApproval
	}
	ctx = context.WithValue(ctx, afiAskApprovalKey{}, got)
	out, err := d.call(ctx, d.h.answerWorkstreamTask, http.MethodPost, "/", map[string]string{"tid": got.task}, got.answer, got.rev)
	if err != nil {
		return "", err
	}
	return string(out), nil
}
