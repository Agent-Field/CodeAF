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
