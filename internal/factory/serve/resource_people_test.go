package serve

import (
	"testing"

	"github.com/Agent-Field/codeaf/internal/factory/api"
)

// A chat's people are its owner and those it is shared with; someone who
// cannot see the chat is told nothing.
func TestResourcePeopleNamesOwnerAndGrantees(t *testing.T) {
	o := newWSOrg(t)
	ws, _ := chatsSharedWorkstream(t, o)
	chat := contractChat(t, o, ws, "")
	path := "/v1/resources/chat/" + chat.ID + "/people"
	o.do(t, "abir", "GET", path, -1, nil, 404, nil)
	o.do(t, "santosh", "POST", "/v1/resources/chat/"+chat.ID+"/grants", -1, personGrant("abir", "view"), 201, nil)
	var out api.ResourcePeople
	o.do(t, "abir", "GET", path, -1, nil, 200, &out)
	if len(out.People) != 2 || out.People[0].Handle != "abir" || out.People[1].Handle != "santosh" || !out.People[1].Owner {
		t.Fatalf("people = %+v", out.People)
	}
	o.do(t, "mia", "GET", path, -1, nil, 404, nil)
}

// A mention in a chat tells each person who can view it once, and never
// tells someone the chat is not shared with.
func TestChatMentionTellsViewersOnce(t *testing.T) {
	o := newWSOrg(t)
	ws, _ := chatsSharedWorkstream(t, o)
	chat := contractChat(t, o, ws, "")
	o.do(t, "santosh", "POST", "/v1/resources/chat/"+chat.ID+"/grants", -1, personGrant("abir", "view"), 201, nil)
	path := "/v1/resources/chat/" + chat.ID + "/mentions"
	var first api.ChatMentionResult
	o.do(t, "santosh", "POST", path, -1, api.ChatMention{Message: "m1", Mentions: []string{"abir", "mia"}}, 200, &first)
	if len(first.Told) != 1 || first.Told[0] != "abir" || len(first.Skipped) != 1 || first.Skipped[0] != "mia" {
		t.Fatalf("first = %+v", first)
	}
	var again api.ChatMentionResult
	o.do(t, "santosh", "POST", path, -1, api.ChatMention{Message: "m1", Mentions: []string{"abir"}}, 200, &again)
	if len(again.Told) != 0 || len(again.Already) != 1 {
		t.Fatalf("again = %+v", again)
	}
}
