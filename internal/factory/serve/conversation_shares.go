package serve

import (
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"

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
	id, err := cell.NewID(now)
	if h.failed(w, err) {
		return
	}
	share := api.ConversationShare{ID: conversationSharePrefix + id, Owner: v.Handle, Recipient: recipient.ID, Title: res.label, CreatedAt: now}
	copy := conversationShareFile{
		ConversationShareView: api.ConversationShareView{
			Share: share, Entries: []api.SharedConversationLine{},
		},
		Source: res.ref,
		Parent: res.item.Parent,
	}
	for _, e := range transcript.Entries {
		if e.Kind == api.AgentEntryPerson || e.Kind == api.AgentEntryAgent {
			copy.Entries = append(copy.Entries, api.SharedConversationLine{At: e.At, Kind: e.Kind, Text: e.Text})
		}
	}
	data, err := json.Marshal(copy)
	if h.failed(w, err) {
		return
	}
	if len(data) > conversationShareBytes {
		h.fail(w, http.StatusRequestEntityTooLarge, "this conversation is too large to share as a copy")
		return
	}
	path := h.conversationSharePath(share.ID)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); h.failed(w, err) {
		return
	}
	if h.failed(w, writeFileAtomic(path, data)) {
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	h.write(w, http.StatusCreated, share)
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
