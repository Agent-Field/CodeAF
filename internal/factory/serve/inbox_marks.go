package serve

import (
	"errors"
	"net/http"
	"strconv"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/store"
)

// ── FOR YOU'S MARKS (api.FeatureInboxMarks) ────────────────────────────────
//
//	GET  /v1/profile/inbox-marks?since=<ms>  -> {marks, at}
//	POST /v1/profile/inbox-marks {marks}     -> {marks: as written, at}
//
// A signed-in person reads and writes only their own marks; the server's
// clock stamps every write, and at is that clock when it answered, which the
// next read passes as since. A full read (no since) first forgets the marks
// nobody wrote for store.ActivityKeepFor, as the activity history's first page
// forgets its old notices. Done marks are kept until the person clears them.

func (h *Handler) inboxMarks(w http.ResponseWriter, r *http.Request) {
	v, ok := h.activityViewer(w, r)
	if !ok {
		return
	}
	since := int64(0)
	if raw := r.URL.Query().Get("since"); raw != "" {
		n, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || n < 0 {
			h.fail(w, http.StatusBadRequest, "since is milliseconds since 1970.")
			return
		}
		since = n
	}
	now := h.clock()
	if since == 0 {
		if _, err := h.config.Store.PruneInboxMarks(now.Add(-store.ActivityKeepFor)); h.failed(w, err) {
			return
		}
	}
	marks, err := h.config.Store.InboxMarks(v.Handle, since)
	if h.failed(w, err) {
		return
	}
	h.write(w, http.StatusOK, factory.InboxMarks{Marks: marks, At: now.UnixMilli()})
}

func (h *Handler) setInboxMarks(w http.ResponseWriter, r *http.Request) {
	v, ok := h.activityViewer(w, r)
	if !ok {
		return
	}
	var body factory.InboxMarksWrite
	if !h.decode(w, r, &body, false) {
		return
	}
	if err := factory.CheckInboxMarks(body.Marks); err != nil {
		h.fail(w, http.StatusBadRequest, err.Error())
		return
	}
	now := h.clock()
	marks, err := h.config.Store.WriteInboxMarks(v.Handle, body.Marks, now)
	if errors.Is(err, factory.ErrInboxMarks) {
		h.fail(w, http.StatusBadRequest, err.Error())
		return
	}
	if h.failed(w, err) {
		return
	}
	h.write(w, http.StatusOK, factory.InboxMarks{Marks: marks, At: now.UnixMilli()})
}
