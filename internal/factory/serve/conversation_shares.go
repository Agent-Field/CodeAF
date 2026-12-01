package serve

import (
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/Agent-Field/codeaf/internal/cell"
	"github.com/Agent-Field/codeaf/internal/factory/acl"
	"github.com/Agent-Field/codeaf/internal/factory/api"
	"github.com/Agent-Field/codeaf/internal/factory/store"
)

const conversationSharePrefix = "cs_"
const conversationShareBytes = 4 << 20

type conversationShareFile struct {
	api.ConversationShareView
	Source acl.Resource `json:"source"`
	Parent acl.Resource `json:"parent"`
	Local  bool         `json:"local,omitempty"`
}

func (h *Handler) conversationSharePath(id string) string {
	return filepath.Join(h.config.Store.Root(), "conversation-shares", id+".json")
}

func (h *Handler) addConversationShare(w http.ResponseWriter, r *http.Request) {
	res, v, ok := h.findAccessResource(w, r)
	if !ok {
		return
	}
	if !v.Member || v.Agent != nil || res.item.Owner.Kind != api.OwnerPerson || res.item.Owner.ID != v.Handle ||
		res.ref.Kind != chatKind && (res.ref.Kind != store.SessionKind || !strings.HasPrefix(res.ref.ID, store.AfiSessionPrefix)) {
		h.transcriptNotFound(w)
		return
	}
	var ask api.ConversationShareNew
	if !h.decode(w, r, &ask, false) {
		return
	}
	recipient, err := h.grantSubject(acl.Subject{Kind: "person", ID: ask.Recipient})
	if h.accessFailed(w, err) {
		return
	}
	now := h.clock().UTC()
	before := v.acc.item(res.item)
	if h.accessFailed(w, acl.MayGrant(v.acc.rules(), v.caller(), before, recipient, "view", now)) {
		return
	}
	transcript, found, err := h.readAccessTranscriptSource(v, res.ref.Kind, res.ref.ID, 0, true)
	if h.failed(w, err) {
		return
	}
	if !found {
		h.transcriptNotFound(w)
		return
	}
	copy := conversationShareFile{Source: res.ref, Parent: res.item.Parent}
	copy.Share.Title = res.label
	copy.Entries = []api.SharedConversationLine{}
	for _, e := range transcript.Entries {
		if e.Kind == api.AgentEntryPerson || e.Kind == api.AgentEntryAgent {
			copy.Entries = append(copy.Entries, api.SharedConversationLine{At: e.At, Kind: e.Kind, Text: e.Text})
		}
	}
	h.saveConversationCopy(w, copy, v.Handle, recipient.ID, now)
}

func localConversationItem(owner string) acl.Item {
	return acl.Item{OwnerKind: api.OwnerPerson, OwnerID: owner, Private: true}
}

func (h *Handler) addLocalConversationShare(w http.ResponseWriter, r *http.Request) {
	v, ok := h.accessViewer(w, r)
	if !ok {
		return
	}
	if !v.Member || v.Agent != nil {
		h.transcriptNotFound(w)
		return
	}
	var ask api.LocalConversationShareNew
	if !h.decode(w, r, &ask, false) {
		return
	}
	if len(ask.Title) > 512 || len(ask.Entries) == 0 || len(ask.Entries) > 200 {
		h.fail(w, 422, "local conversation copy needs one to 200 messages and a bounded title")
		return
	}
	for _, line := range ask.Entries {
		_, err := time.Parse(time.RFC3339Nano, line.At)
		if (line.Kind != api.AgentEntryPerson && line.Kind != api.AgentEntryAgent) ||
			strings.TrimSpace(line.Text) == "" || (line.At != "" && err != nil) {
			h.fail(w, 422, "invalid local conversation message")
			return
		}
	}
	recipient, err := h.grantSubject(acl.Subject{Kind: "person", ID: ask.Recipient})
	if h.accessFailed(w, err) {
		return
	}
	now := h.clock().UTC()
	if h.accessFailed(w, acl.MayGrant(v.acc.rules(), v.caller(), localConversationItem(v.Handle), recipient, "view", now)) {
		return
	}
	copy := conversationShareFile{Local: true}
	copy.Share.Title, copy.Entries = ask.Title, ask.Entries
	h.saveConversationCopy(w, copy, v.Handle, recipient.ID, now)
}

func (h *Handler) saveConversationCopy(w http.ResponseWriter, copy conversationShareFile, owner, recipient string, now time.Time) {
	id, err := cell.NewID(now)
	if h.failed(w, err) {
		return
	}
	copy.Share.ID, copy.Share.Owner, copy.Share.Recipient, copy.Share.CreatedAt = conversationSharePrefix+id, owner, recipient, now
	data, err := json.Marshal(copy)
	if h.failed(w, err) {
		return
	}
	if len(data) > conversationShareBytes {
		h.fail(w, http.StatusRequestEntityTooLarge, "this conversation is too large to share as a copy")
		return
	}
	path := h.conversationSharePath(copy.Share.ID)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); h.failed(w, err) {
		return
	}
	if h.failed(w, writeFileAtomic(path, data)) {
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	h.write(w, http.StatusCreated, copy.Share)
}

func (h *Handler) readConversationShare(w http.ResponseWriter, r *http.Request) {
	v, ok := h.accessViewer(w, r)
	if !ok {
		return
	}
	id := r.PathValue("share")
	if !v.Member || v.Agent != nil || !strings.HasPrefix(id, conversationSharePrefix) || !cell.ValidID(strings.TrimPrefix(id, conversationSharePrefix)) {
		h.transcriptNotFound(w)
		return
	}
	path := h.conversationSharePath(id)
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		h.transcriptNotFound(w)
		return
	}
	if h.failed(w, err) {
		return
	}
	var copy conversationShareFile
	if err := json.Unmarshal(data, &copy); h.failed(w, err) {
		return
	}
	if copy.Share.ID != id || (copy.Share.Owner != v.Handle && copy.Share.Recipient != v.Handle) {
		h.transcriptNotFound(w)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	if r.Method == http.MethodDelete {
		if copy.Share.Owner != v.Handle {
			h.transcriptNotFound(w)
			return
		}
		err := os.Remove(path)
		if err == nil || errors.Is(err, os.ErrNotExist) {
			w.WriteHeader(http.StatusNoContent)
		} else {
			h.failed(w, err)
		}
		return
	}

	owner, err := h.grantSubject(acl.Subject{Kind: "person", ID: copy.Share.Owner})
	if err != nil {
		h.transcriptNotFound(w)
		return
	}
	if copy.Local {
		ownerView := h.viewerOf(owner.ID)
		recipient := acl.Subject{Kind: "person", ID: copy.Share.Recipient}
		if _, err := h.grantSubject(recipient); err != nil ||
			acl.MayGrant(ownerView.acc.rules(), ownerView.caller(), localConversationItem(owner.ID), recipient, "view", h.clock()) != nil {
			h.transcriptNotFound(w)
			return
		}
		h.write(w, http.StatusOK, copy.ConversationShareView)
		return
	}
	res, found, err := h.lookupAccessResource(copy.Source.Kind, copy.Source.ID)
	if h.failed(w, err) {
		return
	}
	if !found || res.item.Parent != copy.Parent || res.item.Owner.Kind != api.OwnerPerson || res.item.Owner.ID != owner.ID {
		h.transcriptNotFound(w)
		return
	}
	ownerView := h.viewerOf(owner.ID)
	recipient := acl.Subject{Kind: "person", ID: copy.Share.Recipient}
	if _, err := h.grantSubject(recipient); err != nil ||
		acl.MayGrant(ownerView.acc.rules(), ownerView.caller(), ownerView.acc.item(res.item), recipient, "view", h.clock()) != nil {
		h.transcriptNotFound(w)
		return
	}
	h.write(w, http.StatusOK, copy.ConversationShareView)
}
