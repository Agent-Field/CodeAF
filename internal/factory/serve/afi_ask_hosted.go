package serve

import (
	"context"
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/store"
	"github.com/Agent-Field/codeaf/internal/phonefeed"
	"github.com/Agent-Field/codeaf/internal/remote"
	"github.com/Agent-Field/codeaf/internal/session"
)

func (h *Handler) readAfiHostedAsk(r *http.Request, v Viewer, id string) (afiAskInput, error) {
	chatID, askID, _ := strings.Cut(strings.TrimPrefix(id, "chat:"), ":")
	if h.config.Hosted == nil || !hostedIDForm.MatchString(chatID) || askID == "" {
		return afiAskInput{}, errAskContextMissing
	}
	row, found, err := h.config.Store.Resource(store.SessionKind, chatID)
	if err != nil {
		return afiAskInput{}, err
	}
	if !found || !hostedRegistration(row) {
		return afiAskInput{}, errAskContextMissing
	}
	// A paged transcript is an owner-only wire read. Use the same boundary
	// even when the chat's question was shared with viewers or answerers.
	if hostedWireClassFor(v, h.resourceItem(row, factory.OrgWorkstream{}), row.Owner.ID) != hostedWireOwner {
		return afiAskInput{}, errAskContextHidden
	}
	// A session that read a canvas opens only to someone who may still view
	// that canvas, here as on its wire and its list row.
	if !h.mayReadHostedCanvasInputs(v, chatID, row.Owner.ID) {
		return afiAskInput{}, errAskContextHidden
	}
	ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
	defer cancel()
	hs := h.config.Hosted.state
	status, _, body, err := hs.call(ctx, http.MethodGet, "/v1/sessions/"+chatID, v.Handle, nil)
	if err != nil || status >= http.StatusInternalServerError {
		return afiAskInput{}, errAskContextProvider
	}
	var chat hostedStatusFields
	if status != http.StatusOK || json.Unmarshal(body, &chat) != nil || chat.State != hostedStateRunning {
		return afiAskInput{}, errAskContextMissing
	}
	// This read names no window and no author: it sends nothing a person
	// would be credited with, and its own hello says what it is.
	ws, _ := hs.dialGuestHost(ctx, chatID, v.Handle, http.Header{})
	if ws == nil {
		return afiAskInput{}, errAskContextProvider
	}
	tunnel, closeWire := hostedGuestConn(ctx, ws)
	defer closeWire()
	client, err := remote.Dial(tunnel, "", remote.Hello{Back: true, HoldInterruptedWork: true, Surface: "Afi Ask context"})
	if err != nil {
		return afiAskInput{}, errAskContextProvider
	}
	defer client.Close()
	held, err := client.HeldQuestions()
	if err != nil {
		return afiAskInput{}, errAskContextProvider
	}
	for _, entry := range held {
		ev := entry.Event.Event
		var question, reason string
		var options []factory.TaskAskOption
		switch {
		case ev.Question != nil:
			q := ev.Question
			token := q.Ref
			if q.ID != 0 {
				token = strconv.FormatUint(q.ID, 10)
			}
			if token != askID || q.SecretAnswer() {
				continue
			}
			question, reason = q.Head, q.Reason
			for _, option := range q.Options {
				options = append(options, factory.TaskAskOption{Label: option.Label, Decides: firstNonEmpty(option.Consequence, option.Body)})
			}
		case ev.Kind == session.EventConsentRequest && ev.ID != 0 && askID == strconv.FormatUint(ev.ID, 10):
			question = "Allow " + ev.Tool + "?"
			reason = ev.Rule
			options = []factory.TaskAskOption{
				{Label: "Allow once", Decides: "Allows the requested tool call once."},
				{Label: "Deny", Decides: "Declines the requested tool call."},
			}
			if ev.Memo {
				options = append(options, factory.TaskAskOption{Label: "Allow for this chat", Decides: "Remembers permission for this tool in the current chat."})
			}
		default:
			continue
		}
		in := afiAskInput{Key: id, Version: entry.Since.UTC().Format(time.RFC3339Nano), Kind: entry.Kind,
			Sources: []factory.AfiAskSource{{Kind: "chat", ID: chatID, Label: phonefeed.DisplayText(row.Label, 160)}}}
		in.setAsk(row.Label, factory.TaskAsk{Title: question, Detail: reason, Options: options})
		page, err := client.Agent().TranscriptPage(ctx, 0, 8)
		if err != nil {
			return afiAskInput{}, errAskContextProvider
		}
		for i, line := range page.Entries {
			if !line.ForModel && (line.Role == "user" || line.Role == "assistant") {
				in.addMessage(chatID+":"+strconv.Itoa(page.Base+i), line.Role, line.Text, "")
			}
		}
		return in, nil
	}
	return afiAskInput{}, errAskContextMissing
}
