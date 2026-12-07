package serve

import (
	"bytes"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Agent-Field/codeaf/internal/factory/api"
)

func canvasAsk(text, canvas, name, frame string) api.OrgAgentAsk {
	return api.OrgAgentAsk{Text: text, Place: api.OrgAgentPlace{Kind: api.OrgAgentPlaceCanvas, ID: canvas, Name: name, Frame: frame}}
}

func (o *wsOrg) reachable(t *testing.T, who string) []string {
	t.Helper()
	var list api.OrgAgentList
	o.do(t, who, "GET", "/v1/agents/reachable", -1, nil, 200, &list)
	names := []string{}
	for _, a := range list.Agents {
		names = append(names, a.Name)
	}
	return names
}

// A CANVAS ON THE PERSON'S OWN COMPUTER ASKS ONE OF THE ORGANIZATION'S AGENTS
// AS THAT PERSON: the words go into their chat with that agent in their space,
// one chat per canvas, and the agent answers there under that chat's rules.
func TestAnAskFromACanvasGoesToThePersonsChatWithTheAgent(t *testing.T) {
	o := newWSOrg(t)
	var turns []AgentTurn
	o.driverMode(t, spaceRunner(0.01, &turns))
	writer := o.agent(t, "santosh", "Brand voice", "Keep it plain.")
	if got := o.reachable(t, "santosh"); len(got) != 1 || got[0] != "Brand voice" {
		t.Fatalf("santosh may reach %v", got)
	}

	var asked api.OrgAgentAsked
	o.do(t, "santosh", "POST", "/v1/agents/"+writer.ID+"/ask", -1, canvasAsk("Does this sound like us?", "cv_launch", "Launch", "Hero"), 202, &asked)
	o.settle()
	var space api.MySpace
	o.do(t, "santosh", "GET", "/v1/myspace", -1, nil, 200, &space)
	if asked.Workstream != space.Workstream.ID || !chatIDPattern.MatchString(asked.Chat) || !strings.HasPrefix(asked.Turn, "turn_") || asked.Agent != (api.AgentRef{ID: writer.ID, Name: "Brand voice", Handle: "brand-voice"}) {
		t.Fatalf("asked = %+v", asked)
	}
	if len(turns) != 1 || turns[0].Asker != "santosh" || !turns[0].Space || turns[0].Agent == nil || turns[0].Agent.ID != writer.ID {
		t.Fatalf("turns = %+v", turns)
	}
	if want := "On my canvas “Launch”, frame “Hero”:\nDoes this sound like us?"; turns[0].Text != want {
		t.Fatalf("the agent read %q, want %q", turns[0].Text, want)
	}
	var convo api.WorkstreamAgent
	o.do(t, "santosh", "GET", "/v1/workstreams/"+asked.Workstream+"/agent?chat="+asked.Chat, -1, nil, 200, &convo)
	if n := len(convo.Entries); n != 2 || convo.Entries[1].Kind != api.AgentEntryAgent || convo.Entries[1].Turn != asked.Turn {
		t.Fatalf("the chat holds %+v", convo.Entries)
	}

	var again, elsewhere api.OrgAgentAsked
	o.do(t, "santosh", "POST", "/v1/agents/"+writer.ID+"/ask", -1, canvasAsk("And now?", "cv_launch", "Launch", ""), 202, &again)
	o.settle()
	o.do(t, "santosh", "POST", "/v1/agents/"+writer.ID+"/ask", -1, canvasAsk("Here?", "cv_other", "Pricing", ""), 202, &elsewhere)
	o.settle()
	if again.Chat != asked.Chat || again.Turn == asked.Turn || elsewhere.Chat == asked.Chat {
		t.Fatalf("one chat per canvas: %s, %s, %s", asked.Chat, again.Chat, elsewhere.Chat)
	}
	var chats api.AgentChatList
	o.do(t, "santosh", "GET", "/v1/workstreams/"+space.Workstream.ID+"/chats", -1, nil, 200, &chats)
	if len(chats.Chats) != 2 {
		t.Fatalf("chats = %+v", chats.Chats)
	}
	for _, c := range chats.Chats {
		if c.Agent == nil || c.Agent.ID != writer.ID || (c.Title != "Launch" && c.Title != "Pricing") {
			t.Fatalf("chat = %+v", c)
		}
	}
	// Nobody else hears of it: abir's space has no chat, and the ask's chat id is gone to them.
	o.do(t, "abir", "GET", "/v1/workstreams/"+asked.Workstream+"/agent?chat="+asked.Chat, -1, nil, 404, nil)

	o.do(t, "santosh", "POST", "/v1/agents/"+writer.ID+"/ask", -1, canvasAsk("  ", "cv_launch", "Launch", ""), 422, nil)
	o.do(t, "santosh", "POST", "/v1/agents/"+writer.ID+"/ask", -1, api.OrgAgentAsk{Text: "hi", Place: api.OrgAgentPlace{Kind: "page", ID: "p", Name: "Notes"}}, 422, nil)
}

// SOMEONE WHO IS NOT A MEMBER ASKS NOBODY: a person whose sign-in the
// operator ended is refused, and so is a caller with no sign-in.
func TestAnAskFromSomeoneNotAMemberIsRefused(t *testing.T) {
	o := newWSOrg(t)
	var turns []AgentTurn
	o.driverMode(t, spaceRunner(0.01, &turns))
	writer := o.agent(t, "mia", "Brand voice", "Keep it plain.")
	o.do(t, "mia", "PUT", "/v1/agents/"+writer.ID+"/roster", -1, api.OrgAgentRosterPut{On: true}, 200, nil)
	o.do(t, "owner", "PUT", "/v1/agents/"+writer.ID+"/roster", -1, api.OrgAgentRosterPut{On: true}, 200, nil)
	o.do(t, "owner", "DELETE", "/v1/people/mia/sessions", -1, nil, 200, nil)
	o.tokens["stranger"] = ""
	for _, who := range []string{"mia", "stranger"} {
		o.do(t, who, "GET", "/v1/agents/reachable", -1, nil, 401, nil)
		o.do(t, who, "POST", "/v1/agents/"+writer.ID+"/ask", -1, canvasAsk("hi", "cv_1", "Launch", ""), 401, nil)
	}
	if len(turns) != 0 {
		t.Fatalf("a refused ask ran: %+v", turns)
	}
}

// AN AGENT THE CALLER MAY NOT CHAT WITH IS NO AGENT TO THEM: someone else's
// own agent, and one still waiting on the operator (whom the operator sees
// but may not chat with), are left off the list and answered as gone.
func TestAnAskToAnAgentTheCallerMayNotChatWithIsRefused(t *testing.T) {
	o := newWSOrg(t)
	var turns []AgentTurn
	o.driverMode(t, spaceRunner(0.01, &turns))
	private := o.agent(t, "santosh", "Copywriter", "Write short, plain launch copy.")
	waiting := o.agent(t, "mia", "Planner", "Plan the week.")
	o.do(t, "mia", "PUT", "/v1/agents/"+waiting.ID+"/roster", -1, api.OrgAgentRosterPut{On: true}, 200, nil)
	if _, seen := o.agents(t, "owner")["Planner"]; !seen {
		t.Fatal("the operator does not see the agent waiting on them")
	}
	for _, who := range []string{"abir", "owner"} {
		if got := o.reachable(t, who); len(got) != 0 {
			t.Fatalf("%s may reach %v", who, got)
		}
	}
	o.do(t, "abir", "POST", "/v1/agents/"+private.ID+"/ask", -1, canvasAsk("hi", "cv_1", "Launch", ""), 404, nil)
	o.do(t, "owner", "POST", "/v1/agents/"+waiting.ID+"/ask", -1, canvasAsk("hi", "cv_1", "Launch", ""), 404, nil)
	o.do(t, "abir", "POST", "/v1/agents/ag_nothing/ask", -1, canvasAsk("hi", "cv_1", "Launch", ""), 404, nil)
	if len(turns) != 0 {
		t.Fatalf("a refused ask ran: %+v", turns)
	}
	var space api.MySpace
	o.do(t, "abir", "GET", "/v1/myspace", -1, nil, 200, &space)
	var chats api.AgentChatList
	o.do(t, "abir", "GET", "/v1/workstreams/"+space.Workstream.ID+"/chats", -1, nil, 200, &chats)
	if len(chats.Chats) != 0 {
		t.Fatalf("a refused ask made a chat: %+v", chats.Chats)
	}
}

// AN ASK SPENDS AS THE PERSON'S SPACE DOES: at the space's monthly limit it is
// refused with the pane's sentence and makes no chat, and the organization's
// monthly cap stops it the same way.
func TestAnAskOverTheSpendLimitIsRefused(t *testing.T) {
	o := newWSOrg(t)
	var turns []AgentTurn
	o.driverMode(t, spaceRunner(0.84, &turns))
	writer := o.agent(t, "santosh", "Brand voice", "Keep it plain.")
	var first api.OrgAgentAsked
	o.do(t, "santosh", "POST", "/v1/agents/"+writer.ID+"/ask", -1, canvasAsk("one", "cv_1", "Launch", ""), 202, &first)
	o.settle()

	o.do(t, "owner", "PUT", "/v1/myspace/limit", -1, api.MySpaceLimitPut{LimitUSD: 0.5}, 200, nil)
	code, body := o.askCall(t, "santosh", writer.ID, canvasAsk("two", "cv_1", "Launch", ""))
	if code != 409 || !strings.Contains(body, "this month's limit for your space") {
		t.Fatalf("at the limit: %d %s", code, body)
	}
	code, body = o.askCall(t, "santosh", writer.ID, canvasAsk("elsewhere", "cv_2", "Pricing", ""))
	if code != 409 {
		t.Fatalf("at the limit, a new place: %d %s", code, body)
	}
	var chats api.AgentChatList
	o.do(t, "santosh", "GET", "/v1/workstreams/"+first.Workstream+"/chats", -1, nil, 200, &chats)
	if len(chats.Chats) != 1 {
		t.Fatalf("an ask at the limit made a chat: %+v", chats.Chats)
	}

	o.do(t, "owner", "PUT", "/v1/myspace/limit", -1, api.MySpaceLimitPut{LimitUSD: 100}, 200, nil)
	o.do(t, "owner", "PUT", "/v1/org/monthly-cap", -1, map[string]any{"limit_usd": 0.5}, 200, nil)
	if code, body := o.askCall(t, "santosh", writer.ID, canvasAsk("three", "cv_1", "Launch", "")); code != 409 && code != 402 {
		t.Fatalf("over the organization's cap: %d %s", code, body)
	}
	if len(turns) != 1 {
		t.Fatalf("turns = %d, want the one under the limit", len(turns))
	}
}

func (o *wsOrg) askCall(t *testing.T, who, agent string, body api.OrgAgentAsk) (int, string) {
	t.Helper()
	data, _ := json.Marshal(body)
	r := httptest.NewRequest("POST", "/v1/agents/"+agent+"/ask", bytes.NewReader(data))
	r.RemoteAddr = "192.0.2.1:1234"
	r.Header.Set("Authorization", "Bearer "+o.tokens[who])
	w := httptest.NewRecorder()
	o.h.ServeHTTP(w, r)
	return w.Code, w.Body.String()
}
