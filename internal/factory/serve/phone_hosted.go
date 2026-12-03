package serve

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory/acl"
	"github.com/Agent-Field/codeaf/internal/phonefeed"
)

// Hosted metadata is optional on the Factory feed. A slow or disconnected
// session host must leave time for the phone to read its independent work rows.
func (h *Handler) phoneOrgHostedRows(r *http.Request, caller string) []phonefeed.Row {
	if h.config.Hosted == nil || h.config.Hosted.state == nil || h.config.Store == nil || caller == "" {
		return nil
	}
	viewer, err := h.itemViewer(r)
	if err != nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(r.Context(), 750*time.Millisecond)
	defer cancel()
	r = r.WithContext(ctx)
	w := httptest.NewRecorder()
	sources := h.hostedCanvasSources()
	own, others, ok := h.hostedOwnList(w, r, viewer, "/v1/sessions?phone=1", sources)
	if !ok {
		return nil
	}
	var owned []struct {
		hostedStatusFields
		Verbs    []string `json:"verbs"`
		Question *struct {
			ID    uint64    `json:"id"`
			Title string    `json:"title"`
			At    time.Time `json:"at"`
		} `json:"phone_question"`
	}
	if json.Unmarshal(own.Sessions, &owned) != nil {
		return nil
	}
	var rows []phonefeed.Row
	for _, chat := range owned {
		rows = appendHostedTitle(rows, chat.hostedStatusFields)
		// Route into the chat, where ResolveQuestion still checks the current
		// card and the live caller's right to answer it.
		if ask := chat.Question; ask != nil && ask.ID > 0 && slices.Contains(chat.Verbs, string(acl.VerbRun)) {
			ref := phonefeed.Ref{Kind: "chat", ID: chat.ID}
			row := phonefeed.Row{
				ID: chat.ID + "/team-ask-" + strconv.FormatUint(ask.ID, 10), Kind: "decision", State: "waiting",
				Title: phonefeed.DisplayText(ask.Title, 240), At: ask.At, Object: ref, Source: ref,
				Priority: 2, BlockingCount: 1,
			}
			if row.Title != "" {
				row.Revision = phonefeed.Revision(row)
				rows = append(rows, row)
			}
		}
	}
	shared, _ := h.hostedSharedList(w, r, viewer, others, sources)
	for _, chat := range shared {
		rows = appendHostedTitle(rows, chat.hostedStatusFields)
	}
	return rows
}

func appendHostedTitle(rows []phonefeed.Row, chat hostedStatusFields) []phonefeed.Row {
	if !hostedIDForm.MatchString(chat.ID) || chat.Title == "" {
		return rows
	}
	ref := phonefeed.Ref{Kind: "chat", ID: chat.ID}
	row := phonefeed.Row{
		ID: "hosted_title:" + chat.ID, Kind: "hosted_title", State: "listed",
		Object: ref, Source: ref, Title: phonefeed.DisplayText(chat.Title, 240),
	}
	row.Revision = phonefeed.Revision(row)
	return append(rows, row)
}
