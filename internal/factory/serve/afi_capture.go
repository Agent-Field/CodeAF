package serve

import (
	"cmp"
	"crypto/rand"
	"errors"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/store"
)

var errAfiRestrictedDay = errors.New("there is no recorded Afi day here")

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
	if err := h.bindTodayJobs(viewer, &day, loc, func(repo string) bool { return h.repoVisible(r, repo) }); h.failed(w, err) {
		return
	}
	visible, err := h.afiVisibleWorkstreams(viewer)
	if h.failed(w, err) {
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
		if !afiDayVisible(day, visible) {
			return errAfiRestrictedDay
		}
		day.Rev = rev + 1
		state.Today[key] = day
		delete(state.CaptureQuotes, body.QuoteID)
		return nil
	})
	if errors.Is(err, errAfiRestrictedDay) {
		h.fail(w, http.StatusNotFound, err.Error())
		return
	}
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

func (h *Handler) bindTodayJobs(viewer Viewer, day *factory.AfiToday, loc *time.Location, repoAllowed func(string) bool) error {
	workstreams, err := h.config.Store.Workstreams()
	if err != nil {
		return err
	}
	visible := map[string]factory.OrgWorkstream{}
	for _, ws := range workstreams {
		if ws.ArchivedAt == nil && inWorkstream(viewer, ws) {
			visible[ws.ID] = ws
		}
	}
	items, err := h.config.Store.List()
	if err != nil {
		return err
	}
	membership, err := h.config.Store.JobWorkstreams()
	if err != nil {
		return err
	}
	hidden := map[string]map[string]bool{}
	for _, item := range items {
		wsID := h.jobWorkstreamOf(item, membership)
		ws, allowed := visible[wsID]
		if !allowed || !repoAllowed(itemRepo(item)) {
			continue
		}
		if _, checked := hidden[wsID]; !checked {
			ids, err := h.config.Store.HiddenTaskIDs(wsID)
			if err != nil {
				return err
			}
			hidden[wsID] = ids
		}
		task := factory.JobTask(item, wsID, nil, taskDefaultOwner(ws))
		if hidden[wsID][task.ID] {
			continue
		}
		completed := afiOnDate(task.DoneAt, day.Date, loc)
		day.Jobs = append(day.Jobs, factory.AfiJobRef{
			Job: item.ID, Workstream: wsID, State: task.State, Completed: completed,
		})
		if completed {
			day.Completed = append(day.Completed, factory.AfiReference{Workstream: wsID, ID: task.ID})
		}
		day.Counts[task.State]++
	}
	slices.SortFunc(day.Jobs, func(a, b factory.AfiJobRef) int {
		if comp := strings.Compare(a.Workstream, b.Workstream); comp != 0 {
			return comp
		}
		return cmp.Compare(a.Job, b.Job)
	})
	return nil
}

// Reopening a snapshot rechecks the binding against the current Factory store
// and the requester’s repository permissions.
func (h *Handler) afiTodayJobVisibility(r *http.Request, visible map[string]bool) func(factory.AfiToday) bool {
	type binding struct {
		workstream string
		repo       string
	}
	var bindings map[int]binding
	var loadErr error
	allowed := map[string]bool{}
	return func(day factory.AfiToday) bool {
		if len(day.Jobs) == 0 {
			return true
		}
		if bindings == nil && loadErr == nil {
			var items []factory.Item
			items, loadErr = h.config.Store.List()
			if loadErr != nil {
				return false
			}
			var membership map[int]string
			membership, loadErr = h.config.Store.JobWorkstreams()
			if loadErr != nil {
				return false
			}
			bindings = make(map[int]binding, len(items))
			for _, item := range items {
				bindings[item.ID] = binding{workstream: h.jobWorkstreamOf(item, membership), repo: itemRepo(item)}
			}
		}
		if loadErr != nil {
			return false
		}
		for _, ref := range day.Jobs {
			job, ok := bindings[ref.Job]
			if !ok || !visible[ref.Workstream] || job.workstream != ref.Workstream {
				return false
			}
			if _, checked := allowed[job.repo]; !checked {
				allowed[job.repo] = h.repoVisible(r, job.repo)
			}
			if !allowed[job.repo] {
				return false
			}
		}
		return true
	}
}
