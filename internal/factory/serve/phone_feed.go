package serve

import (
	"fmt"
	"net/http"
	"strconv"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
	"github.com/Agent-Field/codeaf/internal/phonefeed"
)

func (h *Handler) phoneSpace(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, h.seam.Load != nil) {
		return
	}
	p := phonefeed.Params{Cursor: r.URL.Query().Get("cursor")}
	if raw := r.URL.Query().Get("limit"); raw != "" {
		limit, err := strconv.Atoi(raw)
		if err != nil || limit < 1 || limit > phonefeed.MaxPage {
			h.fail(w, http.StatusBadRequest, phonefeed.ErrParams.Error())
			return
		}
		p.Limit = limit
	}
	now := h.clock()
	rows, caller, err := h.phoneOrgRows(r, now)
	if h.authFailed(w, r) || h.failed(w, err) {
		return
	}
	scope := fmt.Sprintf("%x/%s", flowCaller(r), caller)
	method := "needs"
	if r.URL.Path == "/v1/phone/changes" {
		method = "changes"
	}
	page, err := h.phoneFeed.Read(scope, method, p, rows, now)
	switch err {
	case nil:
		h.write(w, http.StatusOK, page)
	case phonefeed.ErrCursor:
		h.fail(w, http.StatusConflict, err.Error())
	case phonefeed.ErrParams, phonefeed.ErrTooLarge:
		h.fail(w, http.StatusUnprocessableEntity, err.Error())
	default:
		h.failed(w, err)
	}
}

func (h *Handler) phoneOrgRows(r *http.Request, now time.Time) ([]phonefeed.Row, string, error) {
	s, err := h.seam.Load()
	if err != nil {
		return nil, "", err
	}
	caller, err := h.callerHandle(r)
	if err != nil {
		return nil, "", err
	}
	s, _, whole := h.forViewer(r, s)
	sw, err := h.repoSwitch()
	if err != nil {
		return nil, "", err
	}
	s = onlyOn(s, sw)
	rows := make([]phonefeed.Row, 0, len(s.Items))
	operator := h.mode() != api.FactorySolo && h.isOperator(r)
	for _, it := range s.Items {
		if factory.IsDismissed(it, caller) {
			continue
		}
		id := "job:" + strconv.Itoa(it.ID)
		object := phonefeed.Ref{Kind: "factory_job", ID: strconv.Itoa(it.ID)}
		state := factory.JobState(it)
		if factory.Merged(it) {
			state = "merged"
		}
		row := phonefeed.Row{ID: id, Kind: "job", Object: object, Source: object, State: state, Title: phonefeed.DisplayText(it.Title, 240), At: it.Changed}
		row.Revision = phonefeed.Revision(row)
		rows = append(rows, row)
		if state == "needs_you" {
			job := api.FromItem(it)
			if job.NeedsYou == nil {
				continue
			}
			if h.mode() == api.FactorySolo {
				h.soloJob(&job, it, caller)
			} else {
				job.Can = api.CanFor(it, caller, now)
				if operator {
					api.AsOperator(&job.Can, it, caller)
				}
			}
			decision := factoryDecisionRow(it, job)
			if h.mode() == api.FactorySolo && caller == "" && !job.Can.Approve && !factory.RecoveryPaused(it) {
				if approval := factory.JobApproval(it); approval != nil && approval.State == "waiting" {
					decision.ActionBlocks = map[string]string{"approve": phonefeed.BlockRequiresGitHub}
				}
			}
			rows = append(rows, decision)
		}
	}
	// Factory-wide spend is restricted to the same full view as /v1/queue.
	if whole && h.config.SpentToday != nil {
		usd := h.config.SpentToday()
		ref := phonefeed.Ref{Kind: "factory", ID: "local"}
		rows = append(rows, phonefeed.Row{ID: "spend", Kind: "spend", Revision: phonefeed.Revision(usd), Object: ref, Source: ref, USD: &usd})
	}
	tasks, err := h.phoneOrgTasks(r, now)
	if err != nil {
		return nil, "", err
	}
	rows = append(rows, tasks...)
	rows = append(rows, h.phoneOrgHostedRows(r, caller)...)
	return rows, caller, nil
}

func factoryDecisionRow(it factory.Item, job api.Job) phonefeed.Row {
	need, can := job.NeedsYou, job.Can
	number := strconv.Itoa(it.ID)
	obj := phonefeed.Ref{Kind: "factory_job", ID: number}
	row := phonefeed.Row{ID: "job:" + number + ":decision", Object: obj, Source: phonefeed.Ref{Kind: need.Kind, ID: number},
		Revision: factoryDecisionRevision(it, need), Kind: "decision", State: "waiting", At: need.Since, Priority: 2, BlockingCount: 1,
		Title: phonefeed.DisplayText(job.Title, 240), Evidence: []phonefeed.Ref{obj}}
	if need.Question != nil {
		row.Title = phonefeed.DisplayText(need.Question.Text, 240)
		for _, option := range need.Question.Options[:min(len(need.Question.Options), 12)] {
			row.Choices = append(row.Choices, phonefeed.Choice{ID: option, Label: phonefeed.DisplayText(option, 96)})
		}
	}
	// A merge needs the person's review on the job page, so the phone never offers one (mergeJob refuses it with MergeReviewRequired).
	for _, act := range []struct {
		allowed bool
		name    string
	}{
		{can.Answer, "answer"}, {can.RequestChanges, "request_changes"}, {can.Approve, "approve"}, {can.Reject, "reject"}, {can.RejectPlan, "reject_plan"}, {can.SpendAnswer, "spend_answer"},
	} {
		if act.allowed {
			row.Actions = append(row.Actions, act.name)
		}
	}
	return row
}

func factoryDecisionRevision(it factory.Item, need *api.NeedsYou) string {
	// Include the source's decision and change clock so a replacement that
	// happens to ask the same question still requires a new decision.
	return phonefeed.Revision(struct {
		Need    *api.NeedsYou
		Changed time.Time
	}{need, it.Changed})
}
