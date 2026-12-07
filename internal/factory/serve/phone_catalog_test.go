package serve

import (
	"net/url"
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
	"github.com/Agent-Field/codeaf/internal/phonehistory"
)

func TestOrgPhoneLibraryAndPageReadsKeepExistingVisibility(t *testing.T) {
	o := newWSOrg(t)
	ws := o.create(t, "santosh", api.WorkstreamNew{Name: "Private work", Private: true})
	var first, second api.OrgLibraryPage
	o.do(t, "santosh", "POST", "/v1/library", -1, api.OrgLibraryNew{Title: "Release notes", Body: "Cobalt checklist", FromWorkstream: ws.ID}, 201, &first)
	o.do(t, "santosh", "POST", "/v1/library", -1, api.OrgLibraryNew{Title: "Cobalt handbook", Body: "Handbook words"}, 201, &second)
	var list api.OrgLibraryList
	o.do(t, "mia", "GET", "/v1/phone/library", -1, nil, 200, &list)
	if len(list.Pages) != 2 || list.Pages[0].Body != "" || list.Pages[1].Body != "" {
		t.Fatalf("library list: %+v", list)
	}
	var page api.OrgLibraryPage
	o.do(t, "mia", "GET", "/v1/phone/library/"+first.ID, -1, nil, 200, &page)
	if page.Body != "Cobalt checklist" || page.FromWorkstream != "" {
		t.Fatalf("library words or origin visibility: %+v", page)
	}
	const query = "/v1/phone/library/search?query=cobalt&limit=1"
	var hits phonehistory.Search
	o.do(t, "mia", "GET", query, -1, nil, 200, &hits)
	if len(hits.Hits) != 1 || hits.Hits[0].Kind != "library_page" || hits.Next == "" {
		t.Fatalf("first Library search page: %+v", hits)
	}
	previous := hits.Hits[0].ID
	o.do(t, "mia", "GET", query+"&cursor="+hits.Next, -1, nil, 200, &hits)
	if len(hits.Hits) != 1 || hits.Hits[0].ID == previous {
		t.Fatalf("second Library search page: %+v", hits)
	}
	o.do(t, "mia", "GET", "/v1/phone/search?query=cobalt", -1, nil, 200, &hits)
	if len(hits.Hits) != 2 || hits.Hits[0].Kind != "library_page" || hits.Hits[1].Kind != "library_page" {
		t.Fatalf("global search skipped Library pages: %+v", hits)
	}
	path := "/v1/workstreams/" + ws.ID + "/phone/pages/" + ws.Pages[0].ID
	var workPage factory.WorkstreamPage
	o.do(t, "santosh", "GET", path, -1, nil, 200, &workPage)
	if workPage.ID != ws.Pages[0].ID || workPage.Title == "" {
		t.Fatalf("workstream page: %+v", workPage)
	}
	o.do(t, "mia", "GET", path, -1, nil, 404, nil)
	o.do(t, "santosh", "PATCH", "/v1/phone/library/"+first.ID, -1, api.OrgLibraryPatch{}, 405, nil)
}

func TestOrgPhoneWorkAliasesKeepMembershipAndTaskScope(t *testing.T) {
	o := newWSOrg(t)
	mine := o.create(t, "owner", api.WorkstreamNew{Name: "My work"})
	other := o.create(t, "mia", api.WorkstreamNew{Name: "Private work", Private: true})
	root := "/v1/workstreams/" + mine.ID
	task := o.task(t, "owner", root, api.TaskCreate{Title: "Release", DoneBy: factory.TaskDoneBy{Kind: factory.TaskByAfi}})
	var home api.WorkHome
	o.do(t, "owner", "GET", "/v1/phone/work", -1, nil, 200, &home)
	if len(home.Workstreams) != 1 || home.Workstreams[0].ID != mine.ID || len(home.Tasks) != 1 {
		t.Fatalf("phone Work: %+v", home)
	}
	var got factory.WorkstreamTask
	o.do(t, "owner", "GET", root+"/phone/tasks/"+task.ID, -1, nil, 200, &got)
	if got.ID != task.ID {
		t.Fatalf("phone task: %+v", got)
	}
	o.do(t, "mia", "GET", root+"/phone/tasks/"+task.ID, -1, nil, 404, nil)
	o.do(t, "owner", "GET", "/v1/workstreams/"+other.ID+"/phone/tasks/"+task.ID, -1, nil, 404, nil)
}

func TestOrgPhoneReceiptHistoryKeepsTheCallerScope(t *testing.T) {
	o := newWSOrg(t)
	o.do(t, "mia", "POST", "/v1/phone/decide", -1, map[string]any{
		"key": "private-key", "not_after": o.h.clock().Add(time.Minute).UnixMilli(),
		"items": []map[string]string{{"id": "no-such-object", "revision": "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", "action": "answer"}},
	}, 200, nil)
	var page struct {
		Rows []struct{ Key, Method string }
	}
	o.do(t, "mia", "GET", "/v1/phone/receipts", -1, nil, 200, &page)
	if len(page.Rows) != 1 || page.Rows[0].Key != "private-key" || page.Rows[0].Method != "phone.decide" {
		t.Fatalf("caller's receipts: %+v", page)
	}
	o.do(t, "santosh", "GET", "/v1/phone/receipts", -1, nil, 200, &page)
	if len(page.Rows) != 0 {
		t.Fatalf("another caller's receipts: %+v", page)
	}
}

func TestOrgPhoneSearchFindsVisibleWorkstreamsAndOwnChat(t *testing.T) {
	o := newWSOrg(t)
	ws, _ := chatsSharedWorkstream(t, o)
	chat := contractChat(t, o, ws, "")
	o.h.addAgentEntry(agentSeat{ws, "santosh", chat.ID},
		api.AgentEntry{Kind: api.AgentEntryPerson, By: "santosh", Text: "The draft notes"})
	search := func(t *testing.T, who string, params url.Values) []phonehistory.Hit {
		t.Helper()
		var out phonehistory.Search
		o.do(t, who, "GET", "/v1/phone/search?"+params.Encode(), -1, nil, 200, &out)
		return out.Hits
	}
	t.Run("name", func(t *testing.T) {
		private := o.create(t, "santosh", api.WorkstreamNew{Name: "Private Pantry", Private: true})
		for _, kind := range []string{"", "workstream"} {
			hits := search(t, "mia", url.Values{"query": {"pantry"}, "kind": {kind}})
			var found bool
			for _, hit := range hits {
				if hit.Space == private.ID {
					t.Fatalf("private workstream leaked: %+v", hit)
				}
				found = found || hit.Kind == "workstream" && hit.ID == ws && hit.Space == ws && hit.Title == "Pantry"
			}
			if !found {
				t.Errorf("kind %q: missing workstream name in %+v", kind, hits)
			}
		}
	})
	t.Run("named chat", func(t *testing.T) {
		p := url.Values{"query": {"draft"}, "space": {ws}, "chat": {chat.ID}}
		hits := search(t, "santosh", p)
		if len(hits) != 2 || hits[0].Kind != "chat" || hits[0].ID != chat.ID ||
			hits[1].Kind != "message" || hits[1].Container != chat.ID || hits[1].Anchor != "1" {
			t.Fatalf("named chat hits: %+v", hits)
		}
		if hits := search(t, "mia", p); len(hits) != 0 {
			t.Fatalf("another person's chat leaked: %+v", hits)
		}
	})
	t.Run("Afi history", func(t *testing.T) {
		o.h.addAgentEntry(agentSeat{ws, "santosh", ""},
			api.AgentEntry{Kind: api.AgentEntryPerson, By: "santosh", Text: "Cobalt notes"})
		o.h.addAgentEntry(agentSeat{ws, "mia", ""},
			api.AgentEntry{Kind: api.AgentEntryPerson, By: "mia", Text: "Cobalt plans"})
		p := url.Values{"query": {"cobalt"}, "space": {ws}, "chat": {""}, "kind": {"message"}}
		hits := search(t, "santosh", p)
		if len(hits) != 1 || hits[0].Space != ws || hits[0].Excerpt != "Cobalt notes" || hits[0].Anchor != "1" {
			t.Fatalf("Afi history hits: %+v", hits)
		}
	})
}

func TestOrgPhoneSearchQFindsWorkstreamAlongsideLiveCatalogKinds(t *testing.T) {
	o := newWSOrg(t)
	ws := o.create(t, "mia", api.WorkstreamNew{Name: "RIG Phone Verification"})
	if _, err := o.st.Create(factory.Item{Title: "RIG Verify proof", Body: "Verification steps", Repo: "workaf/rig-repo", Assignee: "mia", State: factory.StateNeedsYou}); err != nil {
		t.Fatal(err)
	}
	o.create(t, "santosh", api.WorkstreamNew{Name: "Private RIG Verification", Private: true})
	var page api.OrgLibraryPage
	o.do(t, "santosh", "POST", "/v1/library", -1, api.OrgLibraryNew{Title: "RIG Library proof", Body: "Verification notes"}, 201, &page)
	for _, term := range []string{"RIG", "Verification"} {
		t.Run(term, func(t *testing.T) {
			var got phonehistory.Search
			o.do(t, "mia", "GET", "/v1/phone/search?q="+term, -1, nil, 200, &got)
			if len(got.Hits) != 3 || got.Next != "" || got.Hits[0].Kind != "job" || got.Hits[1].Kind != "library_page" ||
				got.Hits[2].Kind != "workstream" || got.Hits[2].ID != ws.ID ||
				got.Hits[2].Space != ws.ID || got.Hits[2].Title != "RIG Phone Verification" {
				t.Fatalf("search hits: %+v", got)
			}
		})
	}
}
