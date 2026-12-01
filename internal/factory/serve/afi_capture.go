package serve

import (
	"crypto/rand"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/store"
)

func (h *Handler) afiTodayCapture(w http.ResponseWriter, r *http.Request) {
	viewer, ok := h.afiViewer(w, r)
	if !ok {
		return
	}
	rev, ok := h.ifMatch(w, r)
	if !ok {
		return
	}
	var body factory.AfiCapture
	if !h.decode(w, r, &body, false) {
		return
	}
	loc, err := time.LoadLocation(body.Timezone)
	now := h.clock()
	if err != nil || body.Timezone == "" || body.Timezone == "Local" ||
		body.Space != "org" || now.In(loc).Format(time.DateOnly) != body.Date {
		h.fail(w, http.StatusUnprocessableEntity, "capture the current local date in org space")
		return
	}
	key := afiDayKey(body.Timezone, body.Date)
	if r.URL.Path == "/v1/afi/today/quote" {
		quote := factory.AfiCaptureQuote{
			AfiCaptureSettings: body.AfiCaptureSettings, ID: rand.Text(), Rev: rev, ExpiresAt: now.Add(5 * time.Minute),
		}
		err := h.config.Store.EditAfi(viewer.Handle, func(state *store.AfiViewer) error {
			if state.Today[key].Rev != rev {
				return errAfiRevision
			}
			if state.CaptureQuotes == nil {
				state.CaptureQuotes = map[string]factory.AfiCaptureQuote{}
			}
			for id, old := range state.CaptureQuotes {
				if !now.Before(old.ExpiresAt) {
					delete(state.CaptureQuotes, id)
				}
			}
			if len(state.CaptureQuotes) >= 16 {
				return errAfiQuotesFull
			}
			state.CaptureQuotes[quote.ID] = quote
			return nil
		})
		h.afiReply(w, quote, err)
		return
	}
	states, err := h.config.Store.AfiViewers()
	if h.failed(w, err) {
		return
	}
	if err := checkAfiCapture(states[viewer.Handle], body, key, rev, now); err != nil {
		h.afiReply(w, nil, err)
		return
	}
	day := factory.AfiToday{
		Space: body.Space, Date: body.Date, Timezone: body.Timezone, RecordedAt: now,
		References: []factory.AfiReference{}, Completed: []factory.AfiReference{},
		OrderRuns: []factory.AfiOrderRun{}, Counts: map[string]int{},
	}
	if _, _, err := h.afiInput(viewer.Handle, &day); h.failed(w, err) {
		return
	}
	if err := h.bindTodayJobs(r, viewer, &day, loc); h.failed(w, err) {
		return
	}
	err = h.config.Store.EditAfi(viewer.Handle, func(state *store.AfiViewer) error {
		now := h.clock()
		if now.In(loc).Format(time.DateOnly) != day.Date {
			return errAfiQuote
		}
		if err := checkAfiCapture(*state, body, key, rev, now); err != nil {
			return err
		}
		if state.Today == nil {
			state.Today = map[string]factory.AfiToday{}
		}
		day.Entries = nonNil(state.Today[key].Entries)
		day.Rev = rev + 1
		state.Today[key] = day
		delete(state.CaptureQuotes, body.QuoteID)
		return nil
	})
	h.afiReply(w, day, err)
}

func checkAfiCapture(state store.AfiViewer, body factory.AfiCapture, key string, rev int, now time.Time) error {
	if state.Today[key].Rev != rev {
		return errAfiRevision
	}
	q, found := state.CaptureQuotes[body.QuoteID]
	if !found || q.Rev != rev || q.AfiCaptureSettings != body.AfiCaptureSettings || !now.Before(q.ExpiresAt) {
		return errAfiQuote
	}
	return nil
}

func (h *Handler) bindTodayJobs(r *http.Request, viewer Viewer, day *factory.AfiToday, loc *time.Location) error {
	workstreams, err := h.config.Store.Workstreams()
	if err != nil {
		return err
	}
	for _, ws := range workstreams {
		if ws.ArchivedAt != nil || !inWorkstream(viewer, ws) {
			continue
		}
		tasks, err := h.readTasks(r, ws)
		if err != nil {
			return err
		}
		for _, task := range tasks {
			id, job := factory.IsJobTask(task.ID)
			if !job {
				continue
			}
			day.Jobs = append(day.Jobs, factory.AfiJobRef{
				Job: id, Workstream: ws.ID, State: task.State, Completed: afiOnDate(task.DoneAt, day.Date, loc),
			})
			day.Counts[task.State]++
		}
	}
	slices.SortFunc(day.Jobs, func(a, b factory.AfiJobRef) int { return strings.Compare(a.Workstream, b.Workstream) })
	return nil
}

// Reopening a snapshot rechecks the binding against the current Factory store
// and the requester’s repository permissions.
func (h *Handler) afiTodayJobsVisible(r *http.Request, day factory.AfiToday, visible map[string]bool) bool {
	if len(day.Jobs) == 0 {
		return true
	}
	items, err := h.config.Store.List()
	if err != nil {
		return false
	}
	membership, err := h.config.Store.JobWorkstreams()
	if err != nil {
		return false
	}
	jobs := make(map[int]factory.Item, len(items))
	for _, item := range items {
		jobs[item.ID] = item
	}
	for _, ref := range day.Jobs {
		job, ok := jobs[ref.Job]
		if !ok || !visible[ref.Workstream] || h.jobWorkstreamOf(job, membership) != ref.Workstream || !h.repoVisible(r, itemRepo(job)) {
			return false
		}
	}
	return true
}
