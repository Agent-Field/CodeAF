package serve

import (
	"cmp"
	"net/http"
	"slices"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
)

func (h *Handler) afiBriefGet(w http.ResponseWriter, r *http.Request) {
	v, ok := h.afiViewer(w, r)
	if !ok {
		return
	}
	if r.URL.Query().Get("space") != "org" {
		h.fail(w, http.StatusUnprocessableEntity, "select org space")
		return
	}
	all, err := h.config.Store.AfiViewers()
	if h.failed(w, err) {
		return
	}
	state := all[v.Handle]
	q := state.Brief.Quote
	var entries []factory.AfiBriefEntry
	if q.Timezone != "" {
		loc, err := time.LoadLocation(q.Timezone)
		if h.failed(w, err) {
			return
		}
		day := state.Today[afiDayKey(q.Timezone, h.clock().In(loc).Format(time.DateOnly))]
		visible, err := h.afiVisibleWorkstreams(v)
		if h.failed(w, err) {
			return
		}
		if afiDayVisible(day, visible) {
			entries = day.Entries
		}
	}
	if q.ID == "" || q.Overrun != nil || !h.clock().Before(q.ExpiresAt) || !q.NextRun.Before(q.ExpiresAt) {
		q.NextRun = time.Time{}
	}
	if q.Space == "" {
		q.Space = "org"
	}
	h.write(w, http.StatusOK, struct {
		factory.AfiBriefQuote
		Entries []factory.AfiBriefEntry `json:"entries"`
	}{q, nonNil(entries)})
}

func (h *Handler) afiToday(w http.ResponseWriter, r *http.Request) {
	v, ok := h.afiViewer(w, r)
	if !ok {
		return
	}
	query := r.URL.Query()
	zone := query.Get("timezone")
	_, zoneErr := time.LoadLocation(zone)
	date := r.PathValue("date")
	if query.Get("space") != "org" || zone == "" || zone == "Local" || zoneErr != nil ||
		date != "" && !afiDate(date) || query.Get("date") != "" && !afiDate(query.Get("date")) {
		h.fail(w, http.StatusUnprocessableEntity, "select org space, an IANA timezone and a date in YYYY-MM-DD format")
		return
	}
	all, err := h.config.Store.AfiViewers()
	if h.failed(w, err) {
		return
	}
	visible, err := h.afiVisibleWorkstreams(v)
	if h.failed(w, err) {
		return
	}
	jobsVisible := h.afiTodayJobVisibility(r, visible)
	days := all[v.Handle].Today
	if date != "" {
		day, found := days[afiDayKey(zone, date)]
		if !found || !afiDayVisible(day, visible) || !jobsVisible(day) {
			h.fail(w, http.StatusNotFound, "there is no recorded Afi day here")
			return
		}
		h.write(w, http.StatusOK, day)
		return
	}
	out := []factory.AfiToday{}
	for _, day := range days {
		if day.Timezone == zone && (query.Get("date") == "" || day.Date == query.Get("date")) && afiDayVisible(day, visible) && jobsVisible(day) {
			out = append(out, day)
		}
	}
	slices.SortFunc(out, func(a, b factory.AfiToday) int { return cmp.Compare(b.Date, a.Date) })
	h.write(w, http.StatusOK, struct {
		Days []factory.AfiToday `json:"days"`
	}{out})
}

func afiDate(date string) bool {
	_, err := time.Parse(time.DateOnly, date)
	return err == nil
}

func (h *Handler) afiVisibleWorkstreams(v Viewer) (map[string]bool, error) {
	workstreams, err := h.config.Store.Workstreams()
	if err != nil {
		return nil, err
	}
	out := map[string]bool{}
	for _, ws := range workstreams {
		out[ws.ID] = inWorkstream(v, ws)
	}
	return out, nil
}

func afiDayVisible(day factory.AfiToday, visible map[string]bool) bool {
	for _, ref := range day.References {
		if !visible[ref.Workstream] {
			return false
		}
	}
	for _, entry := range day.Entries {
		for _, ref := range entry.References {
			if !visible[ref.Workstream] {
				return false
			}
		}
	}
	return true
}
