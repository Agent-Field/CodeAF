package serve

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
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

// A NAMED ADMINISTRATOR AND THE OPERATOR READ EVERYONE'S MONEY, NOT EVERYONE'S
// WORK. Every administrator reads every person's rows and amounts, but a row
// about someone else's private project names neither the project nor the chat,
// and a chat they may not view in a project they can see is not named either.
// Their own rows say everything.
func TestANamedAdministratorsLedgerNamesOnlyWhatTheyCouldOpen(t *testing.T) {
	o := newWSOrg(t)
	if _, err := o.st.SetPersonRole("mia", roleAdmin, "owner", time.Now()); err != nil {
		t.Fatal(err)
	}
	secret := o.create(t, "santosh", api.WorkstreamNew{Name: "Layoff plan", Private: true})
	open := o.create(t, "santosh", api.WorkstreamNew{Name: "Launch"})
	shares := []factory.Share{{Kind: "person", ID: "mia", Role: "view"}}
	o.do(t, "santosh", "PUT", "/v1/workstreams/"+open.ID+"/shares", -1, api.WorkstreamSharesPut{Shares: &shares}, 200, nil)
	own := o.create(t, "mia", api.WorkstreamNew{Name: "Mia's own", Private: true})
	o.do(t, "santosh", "POST", "/v1/workstreams/"+secret.ID+"/spend", -1, api.WorkstreamSpendNew{USD: 0.5, Chat: "ch_secret"}, 200, nil)
	o.do(t, "santosh", "POST", "/v1/workstreams/"+open.ID+"/spend", -1, api.WorkstreamSpendNew{USD: 0.25, Chat: "ch_open"}, 200, nil)
	o.do(t, "mia", "POST", "/v1/workstreams/"+own.ID+"/spend", -1, api.WorkstreamSpendNew{USD: 0.125, Chat: "ch_mine"}, 200, nil)
	if w := o.raw(t, "mia", "GET", "/v1/workstreams/"+secret.ID, nil); w.Code != 404 {
		t.Fatalf("the administrator opens the private project: %d", w.Code)
	}

	read := func(who string) (api.OrgSpendLedger, string) {
		t.Helper()
		w := o.raw(t, who, "GET", "/v1/org/spend/ledger", nil)
		var out api.OrgSpendLedger
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &out) != nil {
			t.Fatalf("%s's ledger: %d %s", who, w.Code, w.Body)
		}
		return out, w.Body.String()
	}
	rowOf := func(l api.OrgSpendLedger, usd float64) api.OrgSpendRow {
		t.Helper()
		for _, row := range l.Rows {
			if row.USD == usd {
				return row
			}
		}
		t.Fatalf("no row of $%v in %+v", usd, l.Rows)
		return api.OrgSpendRow{}
	}

	admin, body := read("mia")
	if !admin.Everyone || len(admin.Rows) != 3 || admin.SpentUSD != 0.88 {
		t.Fatalf("the administrator's ledger = %+v", admin)
	}
	for _, p := range admin.People {
		if p.Person == "santosh" && p.USD != 0.75 {
			t.Fatalf("the administrator reads santosh's month as %v, want 0.75", p.USD)
		}
	}
	for _, leak := range []string{secret.ID, "ch_secret", "ch_open", "Layoff plan"} {
		if strings.Contains(body, leak) {
			t.Fatalf("the administrator's ledger names %q: %s", leak, body)
		}
	}
	if row := rowOf(admin, 0.5); row.Person != "santosh" || row.Project != "" || row.Chat != "" {
		t.Fatalf("the private project's row = %+v, want only who and how much", row)
	}
	if row := rowOf(admin, 0.25); row.Person != "santosh" || row.Project != open.ID || row.Chat != "" {
		t.Fatalf("the shared project's row = %+v, want the project and no chat", row)
	}
	if row := rowOf(admin, 0.125); row.Person != "mia" || row.Project != own.ID || row.Chat != "ch_mine" {
		t.Fatalf("the administrator's own row = %+v", row)
	}

	// The operator follows the same rule: non-private projects stay named,
	// while another person's private projects and unreadable chats are blanked.
	operator, opBody := read("owner")
	if row := rowOf(operator, 0.5); row.Project != "" || row.Chat != "" {
		t.Fatalf("the operator's row for the private project = %+v, want blank project and chat", row)
	}
	if row := rowOf(operator, 0.25); row.Project != open.ID || row.Chat != "" {
		t.Fatalf("the operator's row for the shared project = %+v, want project and no unreadable chat", row)
	}
	for _, leak := range []string{secret.ID, "ch_secret", "ch_open", "Layoff plan"} {
		if strings.Contains(opBody, leak) {
			t.Fatalf("the operator's ledger names %q: %s", leak, opBody)
		}
	}
}

// THE OPERATOR READS EVERYONE'S TOTALS, NEVER ANOTHER PERSON'S PRIVATE WORK.
// In the spend ledger, rows from another member's private project keep their
// person and amount so totals still add up, while project and chat are blanked.
// A private chat inside a shared project keeps the shared project id and blanks
// the chat id; non-private projects stay named.
func TestOperatorSpendLedgerBlanksPrivateProjectsAndPrivateChats(t *testing.T) {
	o := newWSOrg(t)
	var turns []AgentTurn
	o.serverMode(t, spaceRunner(0.5, &turns))

	secret := o.create(t, "santosh", api.WorkstreamNew{Name: "Layoff plan", Private: true})
	shared := o.create(t, "santosh", api.WorkstreamNew{Name: "Launch"})
	plain := o.create(t, "abir", api.WorkstreamNew{Name: "Docs"})

	var privChat api.AgentChat
	o.do(t, "santosh", "POST", "/v1/workstreams/"+shared.ID+"/chats", -1, api.AgentChatNew{Title: "Private sidebar"}, 201, &privChat)

	o.do(t, "santosh", "POST", "/v1/workstreams/"+secret.ID+"/spend", -1, api.WorkstreamSpendNew{USD: 0.5, Chat: "ch_secret"}, 200, nil)
	o.do(t, "santosh", "POST", "/v1/workstreams/"+shared.ID+"/spend", -1, api.WorkstreamSpendNew{USD: 0.25, Chat: privChat.ID}, 200, nil)
	o.do(t, "abir", "POST", "/v1/workstreams/"+plain.ID+"/spend", -1, api.WorkstreamSpendNew{USD: 0.15}, 200, nil)

	w := o.raw(t, "owner", "GET", "/v1/org/spend/ledger", nil)
	var ledger api.OrgSpendLedger
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &ledger) != nil {
		t.Fatalf("operator ledger: %d %s", w.Code, w.Body)
	}
	body := w.Body.String()

	if !ledger.Everyone || len(ledger.Rows) != 3 || ledger.SpentUSD != 0.90 {
		t.Fatalf("operator ledger totals = %+v, want 3 rows and $0.90", ledger)
	}
	people := map[string]float64{}
	for _, p := range ledger.People {
		people[p.Person] = p.USD
	}
	if people["santosh"] != 0.75 || people["abir"] != 0.15 {
		t.Fatalf("operator ledger people = %+v, want santosh=0.75 abir=0.15", ledger.People)
	}
	for _, leak := range []string{secret.ID, "ch_secret", "Layoff plan", privChat.ID, "Private sidebar"} {
		if strings.Contains(body, leak) {
			t.Fatalf("operator ledger leaked %q: %s", leak, body)
		}
	}

	rowOf := func(usd float64) api.OrgSpendRow {
		t.Helper()
		for _, row := range ledger.Rows {
			if row.USD == usd {
				return row
			}
		}
		t.Fatalf("no row of $%v in %+v", usd, ledger.Rows)
		return api.OrgSpendRow{}
	}
	if row := rowOf(0.5); row.Person != "santosh" || row.Project != "" || row.Chat != "" {
		t.Fatalf("private project row = %+v, want blank project and chat", row)
	}
	if row := rowOf(0.25); row.Person != "santosh" || row.Project != shared.ID || row.Chat != "" {
		t.Fatalf("private chat in shared project row = %+v, want project %q and blank chat", row, shared.ID)
	}
	if row := rowOf(0.15); row.Person != "abir" || row.Project != plain.ID || row.Chat != "" {
		t.Fatalf("non-private project row = %+v, want project %q", row, plain.ID)
	}
}
