package serve

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
	"github.com/Agent-Field/codeaf/internal/phonefeed"
	"github.com/Agent-Field/codeaf/internal/phoneops"
)

type phoneDecisionContext struct{}

type phoneDecisionRequest struct {
	Item phoneops.Decision
}

func (h *Handler) phoneOrgDecision(w http.ResponseWriter, r *http.Request) {
	if !h.requireVerb(w, h.config.Store != nil) {
		return
	}
	var batch phoneops.Batch
	if !h.decode(w, r, &batch, false) {
		return
	}
	if !phoneops.ValidKey(batch.Key) || len(batch.Items) == 0 || len(batch.Items) > phoneops.MaxBatch ||
		batch.NotAfter <= 0 || time.UnixMilli(batch.NotAfter).After(h.clock().Add(time.Hour)) {
		h.fail(w, http.StatusUnprocessableEntity, "bad_call")
		return
	}
	journal, scope, ok := h.orgPhoneJournal(w, r)
	if !ok {
		return
	}
	raw, err := json.Marshal(batch)
	if h.failed(w, err) {
		return
	}
	receipt, err := journal.ApplyTracked(scope, batch.Key, "phone.decide", raw, func() (phoneops.Result, error) {
		result := phoneops.Result{State: "accepted", Items: make([]phoneops.Result, 0, len(batch.Items))}
		for _, item := range batch.Items {
			if h.clock().UnixMilli() > batch.NotAfter {
				result.Items = append(result.Items, phoneops.Result{ID: item.ID, State: "expired", Reason: "expired"})
			} else {
				asideID := item.AsideID
				linked, ok := journal.LinkAside(scope, item, h.clock())
				if !ok {
					result.Items = append(result.Items, phoneops.Result{ID: item.ID, State: "refused", Reason: "aside_unavailable"})
					continue
				}
				applied := h.applyOrgPhoneDecision(r, linked)
				if applied.State == "accepted" {
					applied.AsideID = asideID
				}
				result.Items = append(result.Items, applied)
			}
		}
		return result, nil
	})
	if h.failed(w, err) {
		return
	}
	h.write(w, http.StatusOK, receipt)
}

func (h *Handler) phoneOrgReceipt(w http.ResponseWriter, r *http.Request) {
	journal, scope, ok := h.orgPhoneJournal(w, r)
	if !ok {
		return
	}
	result, err := journal.Read(scope, r.URL.Query().Get("key"))
	if h.failed(w, err) {
		return
	}
	h.writePhoneReceipt(w, r, result)
}

func (h *Handler) phoneOrgReceipts(w http.ResponseWriter, r *http.Request) {
	journal, scope, ok := h.orgPhoneJournal(w, r)
	if !ok {
		return
	}
	q := r.URL.Query()
	p := phoneops.HistoryParams{Cursor: q.Get("cursor")}
	if raw := q.Get("limit"); raw != "" {
		limit, err := strconv.Atoi(raw)
		if err != nil || limit < 1 || limit > phoneops.MaxHistoryPage {
			h.fail(w, http.StatusUnprocessableEntity, "bad_call")
			return
		}
		p.Limit = limit
	}
	page, err := journal.History(scope, p, nil)
	if errors.Is(err, phoneops.ErrHistoryCursor) {
		h.fail(w, http.StatusConflict, err.Error())
	} else if !h.failed(w, err) {
		h.write(w, http.StatusOK, page)
	}
}

func (h *Handler) orgPhoneJournal(w http.ResponseWriter, r *http.Request) (phoneops.Journal, string, bool) {
	if !h.requireVerb(w, h.config.Store != nil) {
		return phoneops.Journal{}, "", false
	}
	handle, err := h.callerHandle(r)
	if h.failed(w, err) || h.authFailed(w, r) {
		return phoneops.Journal{}, "", false
	}
	return phoneops.Journal{Root: filepath.Join(h.config.Store.Root(), "phone-operations")}, fmt.Sprintf("%x/%s", flowCaller(r), handle), true
}

func (h *Handler) applyOrgPhoneDecision(r *http.Request, item phoneops.Decision) phoneops.Result {
	result := phoneops.Result{ID: item.ID, State: "refused", Reason: "bad_call"}
	if len(item.Revision) != 32 || len(item.ID) > 256 || len(item.Text) > 4096 || item.Scope != "" || item.Until != nil {
		return result
	}
	var path string
	var body any
	parts := strings.Split(item.ID, ":")
	switch {
	case len(parts) == 3 && parts[0] == "job" && parts[2] == "decision":
		id, err := strconv.Atoi(parts[1])
		if err != nil || id < 1 {
			return result
		}
		path, body = h.phoneJobAction(id, item)
	case len(parts) == 4 && parts[0] == "task" && item.Action == "answer":
		ws, task, ask := parts[1], parts[2], parts[3]
		if !phoneops.ValidKey(ws) || !phoneops.ValidKey(task) || !phoneops.ValidKey(ask) {
			return result
		}
		if _, isJob := factory.IsJobTask(task); isJob {
			return result
		}
		path = "/v1/workstreams/" + url.PathEscape(ws) + "/tasks/" + url.PathEscape(task) + "/answer"
		body = api.TaskAnswer{Ask: ask, Option: item.Option, Text: item.Text}
	}
	if path == "" {
		return result
	}
	raw, err := json.Marshal(body)
	if err != nil {
		return result
	}
	req := r.Clone(context.WithValue(r.Context(), phoneDecisionContext{}, phoneDecisionRequest{Item: item}))
	req.URL = &url.URL{Path: path}
	req.RequestURI = path
	req.Body = io.NopCloser(bytes.NewReader(raw))
	req.ContentLength = int64(len(raw))
	req.Header.Del("Idempotency-Key")
	response := httptest.NewRecorder()
	h.mux.ServeHTTP(response, req)
	if response.Code >= 200 && response.Code < 300 {
		return phoneops.Result{ID: item.ID, State: "accepted"}
	}
	var out phoneops.Result
	if json.Unmarshal(response.Body.Bytes(), &out) == nil && out.State == "stale" {
		return out
	}
	var refusal refusalBody
	_ = json.Unmarshal(response.Body.Bytes(), &refusal)
	if response.Code == http.StatusPreconditionFailed || refusal.Reason == "stale" {
		result.State, result.Reason = "stale", "revision_changed"
	} else if response.Code >= 500 {
		result.State, result.Reason = "ambiguous", "delivery_unknown"
	} else {
		result.Reason = refusal.Reason
		if result.Reason == "" {
			result.Reason = "action_refused"
		}
	}
	return result
}

func (h *Handler) phoneJobAction(id int, item phoneops.Decision) (string, any) {
	var body = map[string]any{}
	it, ver, err := h.config.Store.GetWithRevision(id)
	if err != nil {
		return "", nil
	}
	expect := &api.Expect{Version: &ver}
	if item.Action == "reject_plan" {
		expect.State = api.StateNeedsYou
	}
	body["expect"] = expect
	switch item.Action {
	case "approve", "reject", "reject_plan", "request_changes":
		body["words"] = item.Text
		if item.Action == "approve" {
			body["commit"] = phoneJobCommit(it)
		}
	case "merge":
		body["commit"] = phoneJobCommit(it)
	case "answer":
		if factory.FollowDecision(it) {
			body["question_id"] = api.QuestionID(it)
			expect.State = api.StateNeedsYou
		}
		body["words"] = item.Text
		switch item.Option {
		case "yes":
			body["yes"] = true
		case "no":
			body["yes"] = false
		case "continue", "try_once_more", "send_back", "accept", "cancel_job", "stop":
			body["choice"] = item.Option
		case "":
		default:
			if item.Text == "" {
				body["words"] = item.Option
			} else {
				body["words"] = item.Option + "\n" + item.Text
			}
		}
	case "spend_answer":
		if item.Option != "continue" && item.Option != "stop" {
			return "", nil
		}
		body["carry_on"] = item.Option == "continue"
	default:
		return "", nil
	}
	return "/v1/jobs/" + strconv.Itoa(id) + "/" + item.Action, body
}

func phoneJobCommit(it factory.Item) string {
	if it.PullRequest != nil && it.PullRequest.HeadSHA != "" {
		return it.PullRequest.HeadSHA
	}
	return it.HeadCommit
}

// Called inside the existing job door after that door takes its consent lock
// and checks visibility and authority. The original verb still checks its
// own expected version, commit, step-up and policy.
func (h *Handler) phoneJobFresh(w http.ResponseWriter, r *http.Request, it factory.Item) bool {
	request, ok := r.Context().Value(phoneDecisionContext{}).(phoneDecisionRequest)
	if !ok {
		return true
	}
	job := api.FromItem(it)
	if job.NeedsYou == nil || factoryDecisionRevision(it, job.NeedsYou) != request.Item.Revision {
		h.write(w, http.StatusConflict, phoneops.Result{ID: request.Item.ID, State: "stale", Reason: "revision_changed", Winner: h.factoryWinner(it)})
		return false
	}
	return true
}

func (h *Handler) factoryWinner(it factory.Item) *phoneops.Winner {
	nameOf := h.personNames()
	var winner *phoneops.Winner
	offer := func(action, text, actor string, at time.Time) {
		if !at.IsZero() && (winner == nil || at.After(winner.At)) {
			winner = &phoneops.Winner{Option: action, Text: phonefeed.DisplayText(text, 512), Actor: nameOf(actor), ActorID: actor, At: at, Source: "factory"}
		}
	}
	if a := it.Approval; a != nil {
		offer("approve", a.Words, a.DecidedBy, a.At)
	}
	if a := it.Rejection; a != nil {
		offer("reject", a.Words, a.By, a.At)
	}
	if a := it.Merging; a != nil {
		offer("merge", "", a.By, a.At)
	}
	for _, q := range it.AnsweredQuestions {
		if a := q.Answer; a != nil {
			offer("answer", a.Text, a.By, a.At)
		}
	}
	return winner
}

func (h *Handler) phoneTaskFresh(w http.ResponseWriter, r *http.Request, t factory.WorkstreamTask, askID string) bool {
	request, ok := r.Context().Value(phoneDecisionContext{}).(phoneDecisionRequest)
	if !ok {
		return true
	}
	ask, _, open := factory.FindAsk(t, askID)
	if open && orgTaskRevision(t, ask) == request.Item.Revision {
		return true
	}
	events, _ := h.config.Store.WorkstreamTaskEvents(t.WS, t.ID)
	var winner *phoneops.Winner
	for i := len(events) - 1; i >= 0; i-- {
		e := events[i]
		if e.Kind == factory.TaskEventAnswered && e.AskID == askID {
			at, _ := time.Parse(time.RFC3339Nano, e.At)
			winner = &phoneops.Winner{Option: e.Option, Text: phonefeed.DisplayText(e.Typed, 512), Actor: h.taskWinnerName(e.By), ActorID: e.By.ID, At: at, Source: "workstream"}
			break
		}
	}
	h.write(w, http.StatusConflict, phoneops.Result{ID: request.Item.ID, State: "stale", Reason: "revision_changed", Winner: winner})
	return false
}

func (h *Handler) taskWinnerName(by factory.TaskEventBy) string {
	if name := strings.TrimSpace(by.Name); name != "" {
		return name
	}
	return h.personNames()(by.ID)
}
