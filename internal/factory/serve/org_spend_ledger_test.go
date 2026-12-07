package serve

import (
	"strings"
	"testing"

	"github.com/Agent-Field/codeaf/internal/factory/api"
)

// THE OPERATOR SEES EVERY PERSON'S ROWS, A MEMBER ONLY THEIR OWN: the
// organization's month by person, with a space's rows saying neither its
// project nor its chat.
func TestOrgSpendLedgerByPersonOperatorSeesAllMemberSeesOwn(t *testing.T) {
	o := newWSOrg(t)
	var turns []AgentTurn
	o.serverMode(t, spaceRunner(1, &turns))
	ws := o.create(t, "abir", api.WorkstreamNew{Name: "Ledger"})
	path := "/v1/workstreams/" + ws.ID
	o.do(t, "abir", "POST", path+"/agent/messages", -1, api.AgentMessageNew{Text: "hello"}, 202, nil)
	o.settle()
	o.do(t, "abir", "POST", path+"/spend", -1, api.WorkstreamSpendNew{USD: 0.25, Chat: "c1"}, 200, nil)
	var mine api.MySpace
	o.do(t, "santosh", "GET", "/v1/myspace", -1, nil, 200, &mine)
	var chat api.AgentChat
	o.do(t, "santosh", "POST", "/v1/workstreams/"+mine.Workstream.ID+"/chats", -1, api.AgentChatNew{Title: "Layoff plan"}, 201, &chat)
	o.do(t, "santosh", "POST", "/v1/workstreams/"+mine.Workstream.ID+"/agent/messages", -1, api.AgentMessageNew{Text: "who goes first", Chat: chat.ID}, 202, nil)
	o.settle()

	var all api.OrgSpendLedger
	o.do(t, "owner", "GET", "/v1/org/spend/ledger", -1, nil, 200, &all)
	if !all.Everyone || len(all.Rows) != 3 || all.SpentUSD != 2.25 {
		t.Fatalf("operator ledger = %+v", all)
	}
	people := map[string]float64{}
	for _, p := range all.People {
		people[p.Person] = p.USD
	}
	if people["abir"] != 1.25 || people["santosh"] != 1 || len(people) != 2 {
		t.Fatalf("by person = %+v", all.People)
	}
	kinds := map[string]int{}
	for _, row := range all.Rows {
		kinds[row.Kind]++
		if row.Person == "santosh" && (row.Project != "" || row.Chat != "") {
			t.Fatalf("a space's row names its project or chat: %+v", row)
		}
		if strings.Contains(row.Chat, chat.ID) {
			t.Fatalf("a space's chat leaked: %+v", row)
		}
	}
	if kinds["agent"] != 2 || kinds["chat"] != 1 {
		t.Fatalf("kinds = %v", kinds)
	}

	var own api.OrgSpendLedger
	o.do(t, "abir", "GET", "/v1/org/spend/ledger", -1, nil, 200, &own)
	if own.Everyone || len(own.Rows) != 2 || own.SpentUSD != 1.25 || len(own.People) != 1 || own.People[0].Person != "abir" {
		t.Fatalf("member ledger = %+v", own)
	}
	for _, row := range own.Rows {
		if row.Person != "abir" || row.Project != ws.ID {
			t.Fatalf("member sees another's row: %+v", row)
		}
	}
	o.do(t, "abir", "GET", "/v1/org/spend/ledger?month=2026-13", -1, nil, 422, nil)
}
