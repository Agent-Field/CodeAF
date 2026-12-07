package serve

import (
	"context"
	"net/http"
	"strings"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
)

// ── FILES SENT WITH A MESSAGE TO A HOSTED CHAT (W08e) ─────────────────────
//
// A message to the workstream's agent (POST .../agent/messages) may carry
// `files`: ids of the workstream's files the sender can read, as the files
// list shows them to that person. The person's line keeps them (AgentEntry
// .files, by id and name) and the agent's turn is told their names and ids
// so it opens them with ws_file_read; nothing the sender could not read is
// ever handed to the agent, and the words the person wrote stay their own.

// messageFiles resolves the ids a message carries, or writes the refusal.
func (h *Handler) messageFiles(ctx context.Context, w http.ResponseWriter, ws factory.OrgWorkstream, v Viewer, ids []string) ([]api.AgentFileRef, bool) {
	if len(ids) == 0 {
		return nil, true
	}
	if len(ids) > api.AgentMessageFilesMost {
		h.fail(w, http.StatusUnprocessableEntity, "a message carries at most 10 files")
		return nil, false
	}
	all, err := h.config.Store.WorkstreamFiles(ws.ID)
	if h.failed(w, err) {
		return nil, false
	}
	live, _, err := h.filesAsRead(ctx, ws, v, all, "", &fileListing{})
	if ctx.Err() != nil || h.failed(w, err) {
		return nil, false
	}
	readable := make(map[string]factory.WorkstreamFile, len(live))
	for _, f := range live {
		readable[f.ID] = f
	}
	out := make([]api.AgentFileRef, 0, len(ids))
	seen := map[string]bool{}
	for _, id := range ids {
		id = strings.TrimSpace(id)
		f, ok := readable[id]
		if !ok || f.DeletedAt != nil || f.Kind == factory.FileFolder {
			h.fail(w, http.StatusUnprocessableEntity, "a message carries files of this workstream you can read, not folders")
			return nil, false
		}
		if !seen[id] {
			seen[id] = true
			out = append(out, api.AgentFileRef{ID: f.ID, Name: f.Name})
		}
	}
	return out, true
}

// withAttachedFiles is what the agent is told: the person's words, then the
// files that came with them.
func withAttachedFiles(text string, files []api.AgentFileRef) string {
	if len(files) == 0 {
		return text
	}
	var b strings.Builder
	b.WriteString(text)
	b.WriteString("\n\nFiles sent with this message (open each with ws_file_read):")
	for _, f := range files {
		b.WriteString("\n- ")
		b.WriteString(f.Name)
		b.WriteString(" (id ")
		b.WriteString(f.ID)
		b.WriteString(")")
	}
	return b.String()
}
