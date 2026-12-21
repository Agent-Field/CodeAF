package serve

import (
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory/api"
)

// A CHAT MAY BE MADE TO RUN ON ONE OF ITS PERSON'S OWN COMPUTERS: run_on
// names "server" (the default) or "runner:<id>" for a runner the caller
// registered. The chat keeps it, and the create answer and the list say it.
// Nobody may name someone else's computer or one that is not registered.
func TestAChatMayRunOnItsPersonsOwnComputer(t *testing.T) {
	o := newWSOrg(t)
	var turns []AgentTurn
	o.driverMode(t, spaceRunner(0.1, &turns))
	attachSessionRunner(t, o.h, o.tokens["santosh"], "santosh")
	var runners api.Runners
	o.do(t, "santosh", "GET", "/v1/runners", -1, nil, 200, &runners)
	if len(runners.Runners) != 1 {
		t.Fatalf("runners = %+v", runners)
	}
	mine := api.ChatRunOnRunnerPrefix + runners.Runners[0].ID

	var space api.MySpace
	o.do(t, "santosh", "GET", "/v1/myspace", -1, nil, 200, &space)
	sp := "/v1/workstreams/" + space.Workstream.ID

	var chat api.AgentChat
	o.do(t, "santosh", "POST", sp+"/chats", -1, api.AgentChatNew{Title: "Local", RunOn: mine}, 201, &chat)
	if chat.RunOn != mine {
		t.Fatalf("create answered %+v", chat)
	}
	var list api.AgentChatList
	o.do(t, "santosh", "GET", sp+"/chats", -1, nil, 200, &list)
	if len(list.Chats) != 1 || list.Chats[0].RunOn != mine {
		t.Fatalf("list = %+v", list.Chats)
	}

	var plain api.AgentChat
	o.do(t, "santosh", "POST", sp+"/chats", -1, api.AgentChatNew{Title: "Here", RunOn: api.ChatRunOnServer}, 201, &plain)
	if plain.RunOn != "" {
		t.Fatalf("a server chat named a runner: %+v", plain)
	}

	o.do(t, "santosh", "POST", sp+"/chats", -1, api.AgentChatNew{RunOn: "laptop"}, 422, nil)
	o.do(t, "santosh", "POST", sp+"/chats", -1, api.AgentChatNew{RunOn: api.ChatRunOnRunnerPrefix + "not-registered"}, 422, nil)

	var theirs api.MySpace
	o.do(t, "abir", "GET", "/v1/myspace", -1, nil, 200, &theirs)
	o.do(t, "abir", "POST", "/v1/workstreams/"+theirs.Workstream.ID+"/chats", -1, api.AgentChatNew{RunOn: mine}, 422, nil)
}

// THIS SERVER NEVER ANSWERS A CHAT THAT RUNS ON ITS PERSON'S COMPUTER: a
// message, a planning quote and making it always on are refused with the
// sentence the pane shows, and no turn runs here, so nothing is spent on the
// organization's key for it.
func TestTheServerLeavesARunnerChatToItsComputer(t *testing.T) {
	o := newWSOrg(t)
	var turns []AgentTurn
	o.driverMode(t, spaceRunner(0.1, &turns))
	attachSessionRunner(t, o.h, o.tokens["santosh"], "santosh")
	var runners api.Runners
	o.do(t, "santosh", "GET", "/v1/runners", -1, nil, 200, &runners)
	var space api.MySpace
	o.do(t, "santosh", "GET", "/v1/myspace", -1, nil, 200, &space)
	sp := "/v1/workstreams/" + space.Workstream.ID
	var chat api.AgentChat
	o.do(t, "santosh", "POST", sp+"/chats", -1, api.AgentChatNew{Title: "Local", RunOn: api.ChatRunOnRunnerPrefix + runners.Runners[0].ID}, 201, &chat)

	o.do(t, "santosh", "POST", sp+"/agent/messages", -1, api.AgentMessageNew{Text: "Hello", Chat: chat.ID}, 409, nil)
	o.settle()
	if len(turns) != 0 {
		t.Fatalf("the server answered a runner chat: %+v", turns)
	}
	var agent api.WorkstreamAgent
	o.do(t, "santosh", "GET", sp+"/agent?chat="+chat.ID, -1, nil, 200, &agent)
	if agent.CanTalk || agent.Cannot != chatRunsElsewhereWords {
		t.Fatalf("agent = %+v", agent)
	}
	o.do(t, "santosh", "POST", sp+"/chats/"+chat.ID+"/always-on", -1, api.OrgAgentNew{Name: "Helper", Instructions: "Help."}, 409, nil)
}

// A READ SCOPE KEEPS A CHAT OFF ITS COMPUTER: a project whose agent read
// scope restricts its sources refuses run_on at create, and a scope set after
// a runner chat was made turns its pane's sentence into the scope's, which
// the computer does not take as leave to run it.
func TestAReadScopeKeepsAChatOffItsComputer(t *testing.T) {
	o := newWSOrg(t)
	var turns []AgentTurn
	o.driverMode(t, spaceRunner(0.1, &turns))
	attachSessionRunner(t, o.h, o.tokens["santosh"], "santosh")
	var runners api.Runners
	o.do(t, "santosh", "GET", "/v1/runners", -1, nil, 200, &runners)
	mine := api.ChatRunOnRunnerPrefix + runners.Runners[0].ID
	ws := o.create(t, "santosh", api.WorkstreamNew{Name: "Scoped"})
	p := "/v1/workstreams/" + ws.ID
	var chat api.AgentChat
	o.do(t, "santosh", "POST", p+"/chats", -1, api.AgentChatNew{Title: "Local", RunOn: mine}, 201, &chat)

	var scope api.ProjectAgentReadScope
	o.do(t, "santosh", "PUT", p+"/agent-read-scope", ws.Rev, map[string]any{"scope": map[string]any{"file_ids": []string{}, "repository_ids": []string{}, "collection_ids": []string{}}}, 200, &scope)
	var agent api.WorkstreamAgent
	o.do(t, "santosh", "GET", p+"/agent?chat="+chat.ID, -1, nil, 200, &agent)
	if agent.CanTalk || agent.Cannot != errChatRunOnScope.Error() {
		t.Fatalf("agent = %+v", agent)
	}
	o.do(t, "santosh", "POST", p+"/chats", -1, api.AgentChatNew{RunOn: mine}, 409, nil)
}

// A RUNNER CHAT'S COMPUTER READS WHAT STILL STOPS IT: local_cannot is the
// project's own limits (budget, space limit, monthly caps, archive, pause)
// with the runs-elsewhere line and the organization's key left out, "" when
// nothing stops a turn there. A server chat carries none.
func TestARunnerChatsComputerReadsItsLocalCaps(t *testing.T) {
	o := newWSOrg(t)
	var turns []AgentTurn
	o.driverMode(t, spaceRunner(0.1, &turns))
	attachSessionRunner(t, o.h, o.tokens["santosh"], "santosh")
	var runners api.Runners
	o.do(t, "santosh", "GET", "/v1/runners", -1, nil, 200, &runners)
	ws := o.create(t, "santosh", api.WorkstreamNew{Name: "Local"})
	p := "/v1/workstreams/" + ws.ID
	var chat, plain api.AgentChat
	o.do(t, "santosh", "POST", p+"/chats", -1, api.AgentChatNew{Title: "Local", RunOn: api.ChatRunOnRunnerPrefix + runners.Runners[0].ID}, 201, &chat)
	o.do(t, "santosh", "POST", p+"/chats", -1, api.AgentChatNew{Title: "Here"}, 201, &plain)

	var agent api.WorkstreamAgent
	o.do(t, "santosh", "GET", p+"/agent?chat="+chat.ID, -1, nil, 200, &agent)
	if agent.Cannot != chatRunsElsewhereWords || agent.LocalCannot == nil || *agent.LocalCannot != "" {
		t.Fatalf("agent = %+v", agent)
	}
	agent = api.WorkstreamAgent{}
	o.do(t, "santosh", "GET", p+"/agent?chat="+plain.ID, -1, nil, 200, &agent)
	if agent.LocalCannot != nil {
		t.Fatalf("a server chat read local caps: %+v", agent)
	}

	budget := 1.0
	var got api.Workstream
	o.do(t, "santosh", "GET", p, -1, nil, 200, &got)
	o.do(t, "santosh", "PATCH", p, got.Rev, api.WorkstreamPatch{BudgetUSD: &budget}, 200, nil)
	o.do(t, "santosh", "POST", p+"/spend", -1, api.WorkstreamSpendNew{USD: 2, Chat: chat.ID}, 200, nil)
	o.do(t, "santosh", "GET", p+"/agent?chat="+chat.ID, -1, nil, 200, &agent)
	if agent.Cannot != chatRunsElsewhereWords || agent.LocalCannot == nil || *agent.LocalCannot != "This workstream has spent its budget." {
		t.Fatalf("agent = %+v", agent)
	}
}

// A RUNNER CHAT SAYS WHEN IT IS WORKING: its own person's computer posts
// working or idle, the chat's rows (and others' rows of it) read that, and a
// computer that stops saying so (a laptop asleep) lapses to idle. Only its
// person may say it, and only of a chat run on a computer.
func TestARunnerChatReportsItsWorkingState(t *testing.T) {
	o := newWSOrg(t)
	var turns []AgentTurn
	o.driverMode(t, spaceRunner(0.1, &turns))
	attachSessionRunner(t, o.h, o.tokens["santosh"], "santosh")
	var runners api.Runners
	o.do(t, "santosh", "GET", "/v1/runners", -1, nil, 200, &runners)
	ws := o.create(t, "santosh", api.WorkstreamNew{Name: "Local"})
	p := "/v1/workstreams/" + ws.ID
	var chat, plain api.AgentChat
	o.do(t, "santosh", "POST", p+"/chats", -1, api.AgentChatNew{Title: "Local", RunOn: api.ChatRunOnRunnerPrefix + runners.Runners[0].ID}, 201, &chat)
	o.do(t, "santosh", "POST", p+"/chats", -1, api.AgentChatNew{Title: "Here"}, 201, &plain)

	stateOf := func() string {
		var list api.AgentChatList
		o.do(t, "santosh", "GET", p+"/chats", -1, nil, 200, &list)
		for _, c := range list.Chats {
			if c.ID == chat.ID {
				return c.State
			}
		}
		return ""
	}
	var got api.ChatRunOnState
	o.do(t, "santosh", "POST", p+"/chats/"+chat.ID+"/state", -1, api.ChatRunOnState{State: api.AgentWorking}, 200, &got)
	if got.State != api.AgentWorking || got.TTL <= 0 || stateOf() != api.AgentWorking {
		t.Fatalf("working: %+v, row %s", got, stateOf())
	}
	o.now = o.now.Add(chatRunOnStateTTL + time.Second)
	if s := stateOf(); s != api.AgentIdle {
		t.Fatalf("a lapsed working read %s", s)
	}
	o.do(t, "santosh", "POST", p+"/chats/"+chat.ID+"/state", -1, api.ChatRunOnState{State: api.AgentWorking}, 200, nil)
	o.do(t, "santosh", "POST", p+"/chats/"+chat.ID+"/state", -1, api.ChatRunOnState{State: api.AgentIdle}, 200, nil)
	if s := stateOf(); s != api.AgentIdle {
		t.Fatalf("idle read %s", s)
	}

	o.do(t, "santosh", "POST", p+"/chats/"+chat.ID+"/state", -1, api.ChatRunOnState{State: "stopping"}, 422, nil)
	o.do(t, "santosh", "POST", p+"/chats/"+plain.ID+"/state", -1, api.ChatRunOnState{State: api.AgentWorking}, 409, nil)
	o.do(t, "abir", "POST", p+"/chats/"+chat.ID+"/state", -1, api.ChatRunOnState{State: api.AgentWorking}, 404, nil)
}

// SOMEONE ELSE'S AGENT STAYS ON THE SERVER (review of PR 3170): an agent its
// person shared into a project lends it a name, never its instructions, so a
// chat with it on another person's computer could never run. local_cannot
// says so before anything is quoted; a chat with the person's own agent, or
// one on the organization's list, runs there.
func TestARunnerChatWithSomeoneElsesAgentRunsOnlyOnTheServer(t *testing.T) {
	o, path := taskOrg(t, "edit")
	var turns []AgentTurn
	o.driverMode(t, spaceRunner(0.1, &turns))
	attachSessionRunner(t, o.h, o.tokens["santosh"], "santosh")
	var runners api.Runners
	o.do(t, "santosh", "GET", "/v1/runners", -1, nil, 200, &runners)
	mine := api.ChatRunOnRunnerPrefix + runners.Runners[0].ID
	theirs := o.agent(t, "abir", "Copywriter", "Write short, plain launch copy.")
	o.do(t, "abir", "PUT", path+"/agents/"+theirs.ID, -1, nil, 200, nil)
	own := o.agent(t, "santosh", "Tester", "Check the release.")
	o.do(t, "santosh", "PUT", path+"/agents/"+own.ID, -1, nil, 200, nil)
	local := func(agent string) string {
		t.Helper()
		var chat api.AgentChat
		o.do(t, "santosh", "POST", path+"/chats", -1, api.AgentChatNew{Title: "Local", RunOn: mine, Agent: agent}, 201, &chat)
		var pane api.WorkstreamAgent
		o.do(t, "santosh", "GET", path+"/agent?chat="+chat.ID, -1, nil, 200, &pane)
		if pane.Cannot != chatRunsElsewhereWords || pane.LocalCannot == nil {
			t.Fatalf("the pane of a chat with %s = %+v", agent, pane)
		}
		return *pane.LocalCannot
	}
	if got := local(theirs.ID); got != api.ChatAgentRunsOnServerWords {
		t.Fatalf("someone else's agent on this computer: local_cannot %q", got)
	}
	if got := local(own.ID); got != "" {
		t.Fatalf("the person's own agent: local_cannot %q", got)
	}
}

// A CHAT WHOSE OWN AGENT WAS DELETED IS TOLD SO, not that the agent is
// someone else's: local_cannot skipped an agent it could not find, so the
// engine's roster check said "someone else's" about the person's own agent.
func TestARunnerChatWhoseAgentWasDeletedSaysSo(t *testing.T) {
	o, path := taskOrg(t, "edit")
	var turns []AgentTurn
	o.driverMode(t, spaceRunner(0.1, &turns))
	attachSessionRunner(t, o.h, o.tokens["santosh"], "santosh")
	var runners api.Runners
	o.do(t, "santosh", "GET", "/v1/runners", -1, nil, 200, &runners)
	own := o.agent(t, "santosh", "Tester", "Check the release.")
	o.do(t, "santosh", "PUT", path+"/agents/"+own.ID, -1, nil, 200, nil)
	var chat api.AgentChat
	o.do(t, "santosh", "POST", path+"/chats", -1, api.AgentChatNew{Title: "Local", RunOn: api.ChatRunOnRunnerPrefix + runners.Runners[0].ID, Agent: own.ID}, 201, &chat)
	o.do(t, "santosh", "DELETE", "/v1/agents/"+own.ID, -1, nil, 204, nil)
	var pane api.WorkstreamAgent
	o.do(t, "santosh", "GET", path+"/agent?chat="+chat.ID, -1, nil, 200, &pane)
	if pane.LocalCannot == nil {
		t.Fatal("a chat whose agent was deleted: no local_cannot")
	}
	if *pane.LocalCannot != api.ChatAgentDeletedWords {
		t.Fatalf("a chat whose agent was deleted: local_cannot %q", *pane.LocalCannot)
	}
	var list api.AgentChatList
	o.do(t, "santosh", "GET", path+"/chats", -1, nil, 200, &list)
	for _, row := range list.Chats {
		if row.ID == chat.ID && (row.Agent == nil || row.Agent.Name != api.DeletedAgentName || row.Agent.Handle != "") {
			t.Fatalf("the chat row names its deleted agent %+v", row.Agent)
		}
	}
}
