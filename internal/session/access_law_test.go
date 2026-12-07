package session

import (
	"context"
	"encoding/json"
	"regexp"
	"slices"
	"sort"
	"strings"
	"testing"

	"github.com/Agent-Field/agentfield/sdk/go/ai"
	"github.com/Agent-Field/codeaf/internal/approval"
)

// LAW: NO AGENT TOOL CHANGES WHO MAY REACH SOMETHING WITHOUT A PERSON'S YES.
//
// A crew member asked to add a section to a project canvas made itself an
// editor of that canvas, wrote the section, and mentioned the grant afterwards
// (t-4ne5). The approval floor now asks a person for every change of access
// (internal/approval's access.go). This law keeps a future tool from walking
// round it: every tool any agent belt carries whose name speaks of access —
// members, invites, grants, sharing, roles, editors, permissions — is either on
// the floor's table or named below with the reason it changes nobody's access.

// accessWords is the vocabulary a tool that changes access is named in.
// Words are whole parts of a snake_case name, so "remember" is not "member".
var accessWords = regexp.MustCompile(`(?i)(^|_)(members?|membership|invites?|grants?|share[sd]?|sharing|roles?|editors?|access|permissions?|collaborators?|admit|join|owners?|acl|policy)(_|$)`)

// accessReviewed are the tools whose names speak of access and which change
// nobody's, each with why.
var accessReviewed = map[string]string{
	"share_deliverable": "lists a file the agent made among this conversation's deliverables for the person it answers; it reaches nobody new",
}

// agentToolUniverse is every tool any agent belt in this package can carry:
// the shipped shapes and the bash worker, the team verbs a crew manager is armed
// with later, and the workstream server's own belt.
func agentToolUniverse(t *testing.T) []string {
	t.Helper()
	names := universeToolNames(t)
	for _, name := range teamToolNames {
		names[name] = true
	}
	for _, tool := range WorkstreamWorkTools() {
		names[tool.Name] = true
	}
	for _, tool := range WorkstreamAfiTools() {
		names[tool.Name] = true
	}
	for _, tool := range privateAfiCreationTools {
		names[tool.Name] = true
	}
	names[WSCanvasTool] = true
	out := make([]string, 0, len(names))
	for name := range names {
		out = append(out, name)
	}
	sort.Strings(out)
	return out
}

func TestLawEveryAgentToolThatChangesAccessAsksAPerson(t *testing.T) {
	universe := agentToolUniverse(t)
	onFloor := approval.AccessChangingTools()
	for _, name := range universe {
		if !accessWords.MatchString(name) {
			continue
		}
		if slices.Contains(onFloor, name) {
			continue
		}
		if reason := accessReviewed[name]; reason == "" {
			t.Errorf("agent tool %q is named for access but is neither on internal/approval's access table (accessChangingTools) nor reviewed here (accessReviewed) with why it changes nobody's access", name)
		}
	}
	for _, name := range onFloor {
		if !slices.Contains(universe, name) {
			t.Errorf("%q is on the access table but no agent belt carries it; drop it or add its belt to agentToolUniverse", name)
		}
	}

	// THE TABLE IS A FLOOR, NOT A WORD. Under the blanket allow every unattended
	// agent runs in, with the person's remembered yes for the very tool in hand,
	// a change of access still needs a person — and with nobody to ask it does
	// not run.
	calls := map[string]string{"bash": `{"command":"canvas members add cv_1 did:key:design --role editor"}`}
	for _, name := range onFloor {
		calls[name] = `{"chat":"other"}`
	}
	for tool, args := range calls {
		agent, _ := newTestAgent(t, &scriptedCompleter{}, func(config *Config) {
			config.ApprovalPolicy = &approval.Policy{Default: approval.ActionAllow, Tools: map[string]approval.Action{tool: approval.ActionAllow}}
			config.AskConsent = false
		})
		agent.rememberConsent(tool, true)
		call := ai.ToolCall{ID: "c1", Function: ai.ToolCallFunction{Name: tool, Arguments: args}}
		result, ok := agent.approve(context.Background(), nil, call)
		if ok {
			t.Errorf("%s %s ran with nobody asked", tool, args)
			continue
		}
		if !strings.Contains(result.text, "changes who may reach") {
			t.Errorf("%s refused for the wrong reason: %q", tool, result.text)
		}
		if _, hit := approval.ChangesAccess(tool, json.RawMessage(args)); !hit {
			t.Errorf("%s %s is not read as a change of access", tool, args)
		}
	}
}
