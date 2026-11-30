package serve

import (
	"net/http"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/phonefeed"
)

func (h *Handler) phoneOrgTasks(r *http.Request, now time.Time) ([]phonefeed.Row, error) {
	if h.config.Store == nil || !h.workstreamsMatter() {
		return nil, nil
	}
	viewer, err := h.wsViewer(r)
	if err != nil {
		return nil, err
	}
	spaces, err := h.config.Store.Workstreams()
	if err != nil {
		return nil, err
	}
	var rows []phonefeed.Row
	for _, ws := range spaces {
		if !viewer.canSee(ws) || ws.ArchivedAt != nil {
			continue
		}
		tasks, err := h.config.Store.WorkstreamTasks(ws.ID)
		if err != nil {
			return nil, err
		}
		for _, task := range tasks {
			if _, job := factory.IsJobTask(task.ID); job {
				continue
			}
			rows = append(rows, orgTaskRows(task, ws, viewer, now)...)
		}
	}
	return rows, nil
}

func orgTaskRows(t factory.WorkstreamTask, ws factory.OrgWorkstream, v Viewer, now time.Time) []phonefeed.Row {
	ref := phonefeed.Ref{Kind: "workstream_task", ID: t.ID}
	source := phonefeed.Ref{Kind: "workstream", ID: ws.ID}
	prefix := "task:" + ws.ID + ":" + t.ID
	at, _ := time.Parse(time.RFC3339Nano, t.UpdatedAt)
	task := phonefeed.Row{ID: prefix, Object: ref, Source: source, Kind: "task", State: t.State, Title: phonefeed.DisplayText(t.Title, 240), At: at, USD: t.CostUSD}
	task.Revision = phonefeed.Revision(task)
	rows := []phonefeed.Row{task}
	if t.State != factory.TaskNeeds {
		return rows
	}
	asks := t.Asks
	if t.Ask != nil {
		asks = append([]factory.TaskAsk{*t.Ask}, asks...)
	}
	for _, ask := range asks {
		if !factory.MayAnswerAsk(t, ask.ID, taskActor(v, ws), taskFallback(ws), now) {
			continue
		}
		at, _ := time.Parse(time.RFC3339Nano, ask.AskedAt)
		row := phonefeed.Row{ID: prefix + ":" + ask.ID, Object: ref, Source: source, Kind: "decision", State: "waiting", Priority: 2, BlockingCount: 1, At: at,
			Title: phonefeed.DisplayText(ask.Title, 240), Actions: []string{"answer"}, Evidence: []phonefeed.Ref{ref}, Revision: orgTaskRevision(t, ask)}
		if until, err := time.Parse(time.RFC3339Nano, ask.LaterUntil); err == nil && now.Before(until) {
			row.Until = &until
			row.Priority = 0
			row.State = "later"
		}
		for _, choice := range ask.Options[:min(len(ask.Options), 12)] {
			row.Choices = append(row.Choices, phonefeed.Choice{ID: choice.ID, Label: phonefeed.DisplayText(choice.Label, 96)})
		}
		rows = append(rows, row)
	}
	return rows
}

func orgTaskRevision(t factory.WorkstreamTask, ask factory.TaskAsk) string {
	return phonefeed.Revision(struct {
		Revision int
		Ask      factory.TaskAsk
	}{t.Rev, ask})
}
