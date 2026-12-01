package serve

import (
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/store"
	"github.com/google/uuid"
)

func (h *Handler) orgMessageMember(r *http.Request, handle string) bool {
	return handle != "" && h.teamAllows(handle) && (handle == h.operatorLogin(r) || h.isMember(handle))
}

func (h *Handler) orgMessageCaller(w http.ResponseWriter, r *http.Request) (string, bool) {
	if !h.requireVerb(w, h.spacesServed()) {
		return "", false
	}
	session, ok := h.credential(r)
	if ok && session.profile != nil {
		handle := factory.NormalizeHandle(session.profile.Handle)
		if h.orgMessageMember(r, handle) {
			return handle, true
		}
	}
	h.fail(w, http.StatusForbidden, "sign in as an organization member")
	return "", false
}

func (h *Handler) orgDirectPair(w http.ResponseWriter, r *http.Request) (string, string, bool) {
	viewer, ok := h.orgMessageCaller(w, r)
	if !ok {
		return "", "", false
	}
	peer := factory.NormalizeHandle(r.PathValue("peer"))
	if peer == viewer || !h.orgMessageMember(r, peer) {
		h.fail(w, http.StatusNotFound, "message recipient not found")
		return "", "", false
	}
	return viewer, peer, true
}

func (h *Handler) orgMessageCursor(w http.ResponseWriter, r *http.Request) (int, bool) {
	raw := r.URL.Query().Get("cursor")
	if raw == "" {
		return 0, true
	}
	cursor, err := strconv.Atoi(raw)
	if err != nil || cursor < 0 {
		h.fail(w, http.StatusUnprocessableEntity, "invalid message cursor")
		return 0, false
	}
	return cursor, true
}

func (h *Handler) orgDirectThread(w http.ResponseWriter, r *http.Request) {
	viewer, peer, ok := h.orgDirectPair(w, r)
	if !ok {
		return
	}
	cursor, ok := h.orgMessageCursor(w, r)
	if !ok {
		return
	}
	thread, err := h.config.Store.OrgDirectThread(viewer, peer, cursor)
	if !h.failed(w, err) {
		h.write(w, http.StatusOK, thread)
	}
}

func (h *Handler) orgMessageWriteFailed(w http.ResponseWriter, err error) bool {
	if errors.Is(err, store.ErrPartStale) {
		h.fail(w, http.StatusConflict, err.Error())
		return true
	}
	return h.failed(w, err)
}

func (h *Handler) orgDirectSend(w http.ResponseWriter, r *http.Request) {
	viewer, peer, ok := h.orgDirectPair(w, r)
	if !ok {
		return
	}
	revision, ok := h.ifMatch(w, r)
	if !ok {
		return
	}
	var body factory.OrgMessageSend
	if !h.decode(w, r, &body, false) {
		return
	}
	body.Text = strings.TrimSpace(body.Text)
	if body.Text == "" || len(body.Text) > 32<<10 {
		h.fail(w, http.StatusUnprocessableEntity, "message text must be 1 to 32768 bytes")
		return
	}
	if len(body.Mentions) > 50 {
		h.fail(w, http.StatusUnprocessableEntity, "a message can carry up to 50 mention references")
		return
	}
	var mentions []string
	for _, person := range body.Mentions {
		if factory.NormalizeHandle(person) != peer {
			h.fail(w, http.StatusForbidden, "only the recipient can see a mention in this conversation")
			return
		}
		mentions = []string{peer}
	}
	msg := factory.OrgDirectMessage{
		ID: "msg_" + uuid.NewString(), Sender: viewer, Recipient: peer,
		Text: body.Text, Mentions: mentions, SentAt: h.clock().UTC(), Revision: 1,
	}
	if h.orgMessageWriteFailed(w, h.config.Store.SendOrgDirectMessage(revision, msg)) {
		return
	}
	h.write(w, http.StatusCreated, factory.OrgMessageSent{Revision: revision + 1, Message: msg})
}

func (h *Handler) orgMentionInbox(w http.ResponseWriter, r *http.Request) {
	viewer, ok := h.orgMessageCaller(w, r)
	if !ok {
		return
	}
	cursor, ok := h.orgMessageCursor(w, r)
	if !ok {
		return
	}
	out, err := h.config.Store.OrgMentionInbox(viewer, cursor)
	if h.failed(w, err) {
		return
	}
	visible := out.Notifications[:0]
	for _, n := range out.Notifications {
		if h.orgMessageMember(r, n.Sender) {
			visible = append(visible, n)
		}
	}
	out.Notifications = visible
	h.write(w, http.StatusOK, out)
}
