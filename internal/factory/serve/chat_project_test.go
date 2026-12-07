package serve

import (
	"net/http"
	"testing"

	"github.com/Agent-Field/codeaf/internal/factory/api"
)

func TestMakeServerChatAProject(t *testing.T) {
	o := newWSOrg(t)
	from := o.create(t, "santosh", api.WorkstreamNew{Name: "Original"}).ID
	contractWorkstreamShares(t, o, from, "abir", "edit")
	chat := contractChat(t, o, from, "")
	path := "/v1/workstreams/" + from + "/chats/" + chat.ID + "/project"
	body := map[string]string{"name": "Release planning"}
	o.do(t, "abir", "POST", path, -1, body, http.StatusNotFound, nil)
	var made api.Workstream
	o.do(t, "santosh", "POST", path, -1, body, http.StatusCreated, &made)
	if made.Name != "Release planning" || made.Owner.ID != "santosh" {
		t.Fatalf("new project = %+v", made)
	}
	var old, next api.AgentChatList
	o.do(t, "santosh", "GET", "/v1/workstreams/"+from+"/chats", -1, nil, 200, &old)
	o.do(t, "santosh", "GET", "/v1/workstreams/"+made.ID+"/chats", -1, nil, 200, &next)
	if len(old.Chats) != 0 || len(next.Chats) != 1 || next.Chats[0].ID != chat.ID {
		t.Fatalf("chats after making a project: old=%+v new=%+v", old, next)
	}
	o.do(t, "santosh", "POST", path, -1, body, http.StatusNotFound, nil)
}
