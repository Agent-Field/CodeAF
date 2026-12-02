package serve

import (
	"strings"
	"testing"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
)

// A HOSTED CHAT'S MESSAGE CARRIES FILES THE SENDER CAN READ: the person's line
// keeps which files came with it, the agent's turn is told their names and
// ids so it reads them with ws_file_read, and the words the person wrote stay
// their own. A file that is not this workstream's, a deleted one or a folder
// is refused, and so is a message carrying too many.
func TestAHostedChatMessageCarriesTheFilesItAttaches(t *testing.T) {
	o := newWSOrg(t)
	var turns []AgentTurn
	o.driverMode(t, spaceRunner(0, &turns))
	var mine api.MySpace
	o.do(t, "santosh", "GET", "/v1/myspace", -1, nil, 200, &mine)
	path := "/v1/workstreams/" + mine.Workstream.ID
	var notes, folder, gone factory.WorkstreamFile
	o.do(t, "santosh", "POST", path+"/files", -1, api.FileNew{Kind: "document", Name: "Field notes", BodyMD: "Three calls."}, 201, &notes)
	o.do(t, "santosh", "POST", path+"/files", -1, api.FileNew{Kind: "folder", Name: "Drafts"}, 201, &folder)
	o.do(t, "santosh", "POST", path+"/files", -1, api.FileNew{Kind: "document", Name: "Old", BodyMD: "x"}, 201, &gone)
	o.do(t, "santosh", "DELETE", path+"/files/"+gone.ID, -1, nil, 200, nil)
	var chat api.AgentChat
	o.do(t, "santosh", "POST", path+"/chats", -1, nil, 201, &chat)

	for _, bad := range [][]string{{"fl_nothere"}, {folder.ID}, {gone.ID}, make([]string, api.AgentMessageFilesMost+1)} {
		o.do(t, "santosh", "POST", path+"/agent/messages", -1, api.AgentMessageNew{Text: "Read this", Chat: chat.ID, Files: bad}, 422, nil)
	}

	o.do(t, "santosh", "POST", path+"/agent/messages", -1, api.AgentMessageNew{Text: "Sum up these notes", Chat: chat.ID, Files: []string{notes.ID}}, 202, nil)
	o.settle()
	if len(turns) != 1 || !strings.HasPrefix(turns[0].Text, "Sum up these notes") || !strings.Contains(turns[0].Text, notes.ID) || !strings.Contains(turns[0].Text, "Field notes") {
		t.Fatalf("the turn = %+v", turns)
	}
	var got api.WorkstreamAgent
	o.do(t, "santosh", "GET", path+"/agent?chat="+chat.ID, -1, nil, 200, &got)
	first := got.Entries[0]
	if first.Kind != api.AgentEntryPerson || first.Text != "Sum up these notes" || len(first.Files) != 1 || first.Files[0].ID != notes.ID || first.Files[0].Name != "Field notes" {
		t.Fatalf("the person's line = %+v", first)
	}
}
