package serve

import (
	"errors"
	"net/http"
	"strconv"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
	"github.com/Agent-Field/codeaf/internal/factory/store"
)

// ── FOR YOU'S MARKS (api.FeatureInboxMarks) ────────────────────────────────
//
//	GET  /v1/profile/inbox-marks?since=<ms>  -> {marks, at}
//	POST /v1/profile/inbox-marks {marks}     -> {marks: as written, at}
//
// A signed-in person reads and writes only their own marks. The server
// stamps every write inside the transaction that keeps it (its clock, or just
// past the person's newest mark), and a read's at is just past the newest mark
// it saw, which the next read passes as since: a write kept a moment after a
// read answered is never skipped (store.readInboxMarks). A write's at is its
// stamp. A full read (no since) first forgets the marks nobody wrote for
// store.ActivityKeepFor, as the activity history's first page forgets its old
// notices. A Done is kept until the person takes it off their Done list. A
// read answers at most factory.InboxMarksAnswerMost bytes of marks and says
// more when some are left; a person keeps at most
// factory.InboxMarksPersonMost marks.

func (h *Handler) inboxMarksViewer(w http.ResponseWriter, r *http.Request) (Viewer, bool) {
	if h.mode() == api.FactoryTeam {
		session, ok := h.credential(r)
		if !ok || session.profile == nil || session.profile.Handle == "" {
			h.fail(w, http.StatusForbidden, "Sign in to open your inbox marks.")
			return Viewer{}, false
		}
	}
	return h.activityViewer(w, r)
}

func (h *Handler) inboxMarks(w http.ResponseWriter, r *http.Request) {
	v, ok := h.inboxMarksViewer(w, r)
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
	if since == 0 {
		if _, err := h.config.Store.PruneInboxMarks(h.clock().Add(-store.ActivityKeepFor)); h.failed(w, err) {
			return
		}
	}
	marks, err := h.config.Store.InboxMarks(v.Handle, since)
	if h.failed(w, err) {
		return
	}
	h.write(w, http.StatusOK, marks)
}

func (h *Handler) setInboxMarks(w http.ResponseWriter, r *http.Request) {
	v, ok := h.inboxMarksViewer(w, r)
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
	marks, err := h.config.Store.WriteInboxMarks(v.Handle, body.Marks, h.clock())
	if errors.Is(err, factory.ErrInboxMarks) {
		h.fail(w, http.StatusBadRequest, err.Error())
		return
	}
	if h.failed(w, err) {
		return
	}
	h.write(w, http.StatusOK, marks)
}
