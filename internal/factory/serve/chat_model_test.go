package serve

import (
	"strings"
	"testing"

	"github.com/Agent-Field/codeaf/internal/factory/api"
)

// A CHAT MADE ON A MODEL ANSWERS ON IT: the model chosen at create is kept
// with the chat, shown back on create and in the list, and every turn in that
// chat names it. A chat made without one runs on the server's model.
func TestAChatMadeOnAModelAnswersOnIt(t *testing.T) {
	o := newWSOrg(t)
	var turns []AgentTurn
	o.driverMode(t, spaceRunner(0.1, &turns))
	var space api.MySpace
	o.do(t, "santosh", "GET", "/v1/myspace", -1, nil, 200, &space)
	sp := "/v1/workstreams/" + space.Workstream.ID

	var chat api.AgentChat
	o.do(t, "santosh", "POST", sp+"/chats", -1, api.AgentChatNew{Title: "Pricing", Model: "deepseek/deepseek-v4.1-flash"}, 201, &chat)
	if chat.Model != "deepseek/deepseek-v4.1-flash" {
		t.Fatalf("create answered %+v", chat)
	}
	var list api.AgentChatList
	o.do(t, "santosh", "GET", sp+"/chats", -1, nil, 200, &list)
	if len(list.Chats) != 1 || list.Chats[0].Model != "deepseek/deepseek-v4.1-flash" {
		t.Fatalf("list = %+v", list.Chats)
	}
	o.do(t, "santosh", "POST", sp+"/agent/messages", -1, api.AgentMessageNew{Text: "Is it convincing?", Chat: chat.ID}, 202, nil)
	o.settle()
	if len(turns) != 1 || turns[0].Model != "deepseek/deepseek-v4.1-flash" {
		t.Fatalf("turns = %+v", turns)
	}

	var plain api.AgentChat
	o.do(t, "santosh", "POST", sp+"/chats", -1, api.AgentChatNew{Title: "Plain"}, 201, &plain)
	o.do(t, "santosh", "POST", sp+"/agent/messages", -1, api.AgentMessageNew{Text: "Hello", Chat: plain.ID}, 202, nil)
	o.settle()
	if len(turns) != 2 || turns[1].Model != "" || plain.Model != "" {
		t.Fatalf("a chat without a model named one: %+v", turns[1])
	}

	o.do(t, "santosh", "POST", sp+"/chats", -1, api.AgentChatNew{Model: "has space"}, 422, nil)
	o.do(t, "santosh", "POST", sp+"/chats", -1, api.AgentChatNew{Model: strings.Repeat("m", 300)}, 422, nil)
}
