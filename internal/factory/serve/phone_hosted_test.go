package serve

import (
	"encoding/json"
	"net/http"
	"net/url"
	"slices"
	"testing"

	"github.com/Agent-Field/codeaf/internal/phonefeed"
)

func TestOrgPhoneFeedHostedAskAndTitle(t *testing.T) {
	rg := newHostedRig(t)
	chat := rg.create(t, "abir")
	hostedGrant(t, rg, "abir", chat, "santosh", "view")
	read := func(who, path string) phonefeed.Page {
		t.Helper()
		w := rg.send(who, http.MethodGet, path, nil, nil)
		var p phonefeed.Page
		if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &p) != nil {
			t.Fatalf("%s %s: %d %s", who, path, w.Code, w.Body)
		}
		return p
	}
	needs := "/v1/phone/needs"
	changes := "/v1/phone/changes?cursor="
	ownerBase := read("abir", needs).Cursor
	guestBase := read("santosh", needs).Cursor
	rg.host.setTitle(chat, "Choose the wood")
	rg.host.mu.Lock()
	rg.host.phoneQuestions = map[string]any{chat: map[string]any{
		"id": 7, "title": "Cedar or birch?", "at": "2026-11-24T00:01:00Z",
	}}
	rg.host.mu.Unlock()

	askID := chat + "/team-ask-7"
	isAsk := func(row phonefeed.Row) bool {
		return row.ID == askID && row.Kind == "decision" && row.State == "waiting" &&
			row.Title == "Cedar or birch?" && row.Object == (phonefeed.Ref{Kind: "chat", ID: chat})
	}
	hasTitle := func(p phonefeed.Page) bool {
		return slices.ContainsFunc(p.Events, func(e phonefeed.Event) bool {
			return e.Kind == "changed" && e.Row != nil && e.Row.Kind == "hosted_title" &&
				e.Row.Object.ID == chat && e.Row.Title == "Choose the wood"
		})
	}
	owner := read("abir", changes+url.QueryEscape(ownerBase))
	if !slices.ContainsFunc(read("abir", needs).Rows, isAsk) ||
		!slices.ContainsFunc(owner.Events, func(e phonefeed.Event) bool {
			return e.Kind == "new_ask" && e.Row != nil && isAsk(*e.Row)
		}) {
		t.Error("the owner's hosted ask is missing from Needs or Changes")
	}
	if !hasTitle(owner) || !hasTitle(read("santosh", changes+url.QueryEscape(guestBase))) {
		t.Error("the new title is missing from Changes for the owner or the authorized guest")
	}
	if slices.ContainsFunc(read("santosh", needs).Rows, isAsk) {
		t.Error("a read-only guest was asked to answer someone else's question")
	}
	rg.host.mu.Lock()
	delete(rg.host.phoneQuestions, chat)
	rg.host.mu.Unlock()
	if !slices.ContainsFunc(read("abir", changes+url.QueryEscape(owner.Cursor)).Events, func(e phonefeed.Event) bool {
		return e.Kind == "removed" && e.ID == askID
	}) {
		t.Error("the resolved hosted ask was not removed from Changes")
	}
	if rg.host.wireRequests(chat) != 0 {
		t.Error("reading the feed opened the chat")
	}
}
