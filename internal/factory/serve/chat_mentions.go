package serve

import (
	"net/http"
	"regexp"
	"slices"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/acl"
	"github.com/Agent-Field/codeaf/internal/factory/api"
)

// chatMentionID is the caller's own id for the message, so a resend of the
// same message tells nobody twice.
var chatMentionID = regexp.MustCompile(`^[A-Za-z0-9_.-]{1,64}$`)

// mentionInChat tells the people a message in a chat names, once each. Only
// a person who can already view the chat is told: a mention never reveals a
// chat to someone it is not shared with; they are answered as skipped.
func (h *Handler) mentionInChat(w http.ResponseWriter, r *http.Request) {
	res, v, ok := h.findAccessResource(w, r)
	if !ok {
		return
	}
	if r.PathValue("kind") != "chat" {
		h.fail(w, http.StatusNotFound, api.EndpointNotFound)
		return
	}
	var body api.ChatMention
	if !h.decode(w, r, &body, false) {
		return
	}
	if !chatMentionID.MatchString(body.Message) || len(body.Mentions) == 0 || len(body.Mentions) > 20 {
		h.fail(w, http.StatusUnprocessableEntity, "send message (your id for it, 1–64 characters) and 1–20 mentions")
		return
	}
	sender := factory.NormalizeHandle(v.Handle)
	out := api.ChatMentionResult{Told: []string{}, Already: []string{}, Skipped: []string{}}
	var reach []string
	for _, raw := range body.Mentions {
		who := factory.NormalizeHandle(raw)
		if who == "" || who == sender || slices.Contains(reach, who) || slices.Contains(out.Skipped, who) {
			continue
		}
		viewer := h.viewerOf(who)
		if !h.isMember(who) || !can(viewer, res.item, acl.VerbView) {
			out.Skipped = append(out.Skipped, who)
			continue
		}
		reach = append(reach, who)
	}
	told, err := h.config.Store.AddOrgMentions(sender, factory.ChatMentionPrefix+r.PathValue("id")+":"+body.Message, reach)
	if h.failed(w, err) {
		return
	}
	out.Told = append(out.Told, told...)
	for _, who := range reach {
		if !slices.Contains(told, who) {
			out.Already = append(out.Already, who)
		}
	}
	h.write(w, http.StatusOK, out)
}
