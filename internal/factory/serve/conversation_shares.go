package serve

import (
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/Agent-Field/codeaf/internal/cell"
	"github.com/Agent-Field/codeaf/internal/factory/acl"
	"github.com/Agent-Field/codeaf/internal/factory/api"
	"github.com/Agent-Field/codeaf/internal/factory/store"
	"github.com/Agent-Field/codeaf/internal/filelock"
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
	if !v.Member || v.Agent != nil || !validConversationShareID(id) {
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
		h.revokeConversationShare(w, path, v.Handle)
		return
	}
	if copy.Share.RevokedAt != nil {
		h.transcriptNotFound(w)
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

func validConversationShareID(id string) bool {
	return strings.HasPrefix(id, conversationSharePrefix) && cell.ValidID(strings.TrimPrefix(id, conversationSharePrefix))
}

func (h *Handler) listConversationShares(w http.ResponseWriter, r *http.Request) {
	v, ok := h.accessViewer(w, r)
	if !ok {
		return
	}
	if !v.Member || v.Agent != nil || isBotCall(r) {
		h.transcriptNotFound(w)
		return
	}
	query := r.URL.Query()
	cursor := query.Get("cursor")
	if cursor != "" && !validConversationShareID(cursor) {
		h.fail(w, http.StatusUnprocessableEntity, "invalid conversation share cursor")
		return
	}
	limit := 25
	if raw := query.Get("limit"); raw != "" {
		var err error
		limit, err = strconv.Atoi(raw)
		if err != nil || limit < 1 || limit > api.ConversationShareListMax {
			h.fail(w, http.StatusUnprocessableEntity, "conversation share list limit must be from 1 to 100")
			return
		}
	}
	dir := filepath.Dir(h.conversationSharePath(""))
	files, err := os.ReadDir(dir)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		h.failed(w, err)
		return
	}
	all := []api.ConversationShare{}
	for _, file := range files {
		id, suffix := strings.CutSuffix(file.Name(), ".json")
		if !suffix || !validConversationShareID(id) {
			continue
		}
		data, err := os.ReadFile(h.conversationSharePath(id))
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if h.failed(w, err) {
			return
		}
		var row struct {
			Share api.ConversationShare `json:"share"`
		}
		if h.failed(w, json.Unmarshal(data, &row)) {
			return
		}
		if row.Share.ID == id && row.Share.Owner == v.Handle {
			all = append(all, row.Share)
		}
	}
	slices.SortFunc(all, func(a, b api.ConversationShare) int {
		if c := b.CreatedAt.Compare(a.CreatedAt); c != 0 {
			return c
		}
		return strings.Compare(b.ID, a.ID)
	})
	if cursor != "" {
		pos := slices.IndexFunc(all, func(row api.ConversationShare) bool { return row.ID == cursor })
		if pos == -1 {
			h.fail(w, http.StatusUnprocessableEntity, "invalid conversation share cursor")
			return
		}
		all = all[pos+1:]
	}
	out := api.ConversationShareList{Shares: all}
	if len(all) > limit {
		out.Shares = all[:limit]
		out.NextCursor = all[limit-1].ID
	}
	h.write(w, http.StatusOK, out)
}

func (h *Handler) revokeConversationShare(w http.ResponseWriter, path, owner string) {
	lock, err := os.OpenFile(path+".lock", os.O_CREATE|os.O_RDWR, 0o600)
	if h.failed(w, err) {
		return
	}
	defer lock.Close()
	if h.failed(w, filelock.Lock(lock, true, false)) {
		return
	}
	defer func() { _ = filelock.Unlock(lock) }()
	data, err := os.ReadFile(path)
	if h.failed(w, err) {
		return
	}
	var current conversationShareFile
	if h.failed(w, json.Unmarshal(data, &current)) {
		return
	}
	if current.Share.Owner != owner {
		h.transcriptNotFound(w)
		return
	}
	if current.Share.RevokedAt != nil {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	now := h.clock().UTC()
	current.Share.RevokedAt = &now
	// Replacing the immutable copy with its metadata removes the snapshot
	// bodies at the same instant that the owner gains a revocation receipt.
	tombstone := struct {
		Share api.ConversationShare `json:"share"`
	}{current.Share}
	raw, err := json.Marshal(tombstone)
	if h.failed(w, err) || h.failed(w, writeFileAtomic(path, raw)) {
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
