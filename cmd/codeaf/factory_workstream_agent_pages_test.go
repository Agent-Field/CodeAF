package main

import (
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/Agent-Field/codeaf/internal/factory/serve"
	"github.com/Agent-Field/codeaf/internal/session"
)

var pageToolNames = regexp.MustCompile(`\b(ws_[a-z_]+|workstream_pages|org_[a-z_]+|web_search|web_fetch)\b`)

// THE PAGE NAMES WHAT THE BELT CARRIES, NO MORE AND NO LESS. Before, the org
// Afi page listed nine task and file tools while its belt carried the
// decisions, the cards and the private creation verbs too, and the rules
// leaned on tools the list never named.
func TestEachServerPageNamesExactlyTheToolsItsBeltCarries(t *testing.T) {
	critic := serve.AgentPersona{ID: "ag_1", Name: "Critic", Instructions: "Find the weakest claim."}
	for name, turn := range map[string]serve.AgentTurn{
		"org Afi":     {Workstream: "ws_1", Name: "Pantry", Asker: "priya", Text: "hi", Library: true, Door: &peDoor{cards: true, private: true, canvases: true}},
		"My space":    {Workstream: "ws_2", Name: "My space", Asker: "priya", Text: "hi", Space: true, Library: true, Door: &peDoor{allWork: true}},
		"named agent": {Workstream: "ws_1", Name: "Pantry", Asker: "priya", Text: "hi", Chat: "ch_1", Agent: &critic, Library: true, Door: &peDoor{canvases: true}},
		"task run":    {Workstream: "ws_1", Name: "Pantry", Asker: "priya", Text: "hi", Task: &serve.AgentTask{ID: "tk_1", Title: "Draft"}, Library: true, Door: &peDoor{}},
		"org setup":   {Asker: "priya", Text: "hi", Org: &serve.AgentOrg{Name: "Acme", Setup: peSetupDoor{}}},
	} {
		msgs, tools := peCapture(t, turn)
		page := msgs[0].Content
		var belt []string
		for _, tl := range tools {
			belt = append(belt, tl.Name)
			if !strings.Contains(page, tl.Name) {
				t.Errorf("%s: the belt carries %s and the page never names it", name, tl.Name)
			}
		}
		for _, named := range pageToolNames.FindAllString(page, -1) {
			if !slices.Contains(belt, named) {
				t.Errorf("%s: the page names %s, which the belt does not carry", name, named)
			}
		}
	}
}

// A TASK'S RUN IS READ BY THE WHOLE WORKSTREAM, AND NOBODY IS CHATTING. Its
// page was the conversation's page with the run appended, so it opened by
// telling the run its words were private to the one person it talked to.
func TestATaskRunIsNeverToldItIsAPrivateConversation(t *testing.T) {
	p := factoryWorkstreamAgentTurnSystem(serve.AgentTurn{Name: "Pantry", Asker: "mia", Task: &serve.AgentTask{ID: "tk_1", Title: "Draft the post"}, Door: &peDoor{}}, factoryAgentWeb{})
	for _, never := range []string{"private to the one person", "private to the person you are talking to", "You are talking to", "whose message you are answering"} {
		if strings.Contains(p, never) {
			t.Errorf("the run's page says %q:\n%s", never, p)
		}
	}
	if !strings.HasPrefix(p, "You are Afi") || !strings.Contains(p, "Draft the post") {
		t.Errorf("the run's page does not open with who it is and its task:\n%s", p)
	}
}

// ON THE SERVER A GROUP IS A PLAN, NEVER A CHAT'S NAME, everywhere the
// server's agent reads it: the shared rules and the create verb said a group
// takes "the chat's name", and the page then overrode them.
func TestNothingTheServersAfiReadsNamesAGroupForAChat(t *testing.T) {
	_, tools := peCapture(t, serve.AgentTurn{Workstream: "ws_1", Name: "Pantry", Asker: "priya", Text: "hi", Door: &peDoor{cards: true}})
	read := factoryWorkstreamAgentTurnSystem(serve.AgentTurn{Name: "Pantry", Asker: "priya", Door: &peDoor{cards: true}}, factoryAgentWeb{})
	for _, tl := range tools {
		read += "\n" + tl.Description
	}
	for _, never := range []string{"the chat's name", "the chat that runs them"} {
		if strings.Contains(read, never) {
			t.Errorf("the server's Afi reads %q", never)
		}
	}
	if !strings.Contains(read, session.WSTaskProposeTool) {
		t.Fatal("the capture lost the cards verb")
	}
}
