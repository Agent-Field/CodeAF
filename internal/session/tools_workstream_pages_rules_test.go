package session

import (
	"strings"
	"testing"
)

// ONE RULE FOR WHEN AN AGENT REWRITES A DOCUMENT. workstream_pages said only
// that a page someone has open is not written over, while the page and
// ws_file_create said an agent rewrites only what an agent made and no person
// has edited; the server keeps the stricter one (serve's WritePage), so both
// tools say it.
func TestThePagesAndFilesToolsAgreeOnWhenAnAgentRewrites(t *testing.T) {
	var create string
	for _, def := range WorkstreamWorkTools() {
		if def.Name == WSFileCreateTool {
			create = def.Description
		}
	}
	for name, said := range map[string]string{WorkstreamPagesTool: workstreamPagesDescription, WSFileCreateTool: create} {
		if !strings.Contains(said, "no person has edited") {
			t.Errorf("%s does not say an agent rewrites only what no person has edited: %q", name, said)
		}
	}
}

// THE CREATE VERB SAYS WHEN TO USE ITS NEIGHBOUR. Where the cards verb rides
// beside it, tasks that involve someone else, carry a date or make a plan go
// on cards; ws_task_create said only "create one", and the page had to
// override it.
func TestTaskCreateSaysWhenTheCardsVerbTakesOver(t *testing.T) {
	for _, def := range WorkstreamWorkTools() {
		if def.Name == WSTaskCreateTool && !strings.Contains(def.Description, WSTaskProposeTool) {
			t.Errorf("%s never names %s: %q", def.Name, WSTaskProposeTool, def.Description)
		}
	}
}

// THE SHARED RULES SAY NOTHING ABOUT WHO IS LISTENING, so a task's run, which
// the whole workstream reads, can carry them without being told its words
// are private; WorkstreamWorkRules adds that opening for a conversation.
func TestTheSharedRulesLeaveTheAudienceToThePage(t *testing.T) {
	if strings.Contains(WorkstreamSharedRules, "private to the person you are talking to") {
		t.Error("the shared rules still say the conversation is private")
	}
	if !strings.HasSuffix(WorkstreamWorkRules, WorkstreamSharedRules) || !strings.Contains(WorkstreamWorkRules, "private") {
		t.Error("WorkstreamWorkRules is no longer the conversation's opening and the shared rules")
	}
	for _, never := range []string{"the chat's name", "the chat that runs them"} {
		if strings.Contains(WorkstreamSharedRules, never) {
			t.Errorf("the shared rules name a group for a chat: %q", never)
		}
	}
}

// THE SET-UP CARD'S "me" IS SHOWN, NOT ONLY SAID. The rule only told the model
// to put "me" in every workstream, and the scenario eval found a card with a
// workstream that left the founder out.
func TestTheSetUpRuleShowsTheMeConventionByExample(t *testing.T) {
	for _, want := range []string{`"people": ["me", `, "never by their own name"} {
		if !strings.Contains(OrgSetupRule, want) {
			t.Errorf("the set-up rule does not say %q:\n%s", want, OrgSetupRule)
		}
	}
}
