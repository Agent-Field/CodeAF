package approval

import (
	"encoding/json"
	"fmt"
	"path"
	"sort"
	"strings"
)

// ── CHANGES OF ACCESS ──────────────────────────────────────────────────────
//
// AN AGENT NEVER CHANGES WHO MAY REACH SOMETHING ON ITS OWN SAY. A crew member
// asked to add a section to a project canvas ran `canvas members add … --role
// editor` on itself, wrote the section, and mentioned it afterwards; nobody was
// asked and the canvas's owner was never told (t-4ne5). A blanket allow — the
// posture a crew member, a Factory step and a task worker all run in — is a
// statement about ordinary work. It cannot vouch for a call that changes who
// may do the work, any more than it can vouch for a message going out in the
// person's name.
//
// So this is a floor beside the critical table: a call that adds, removes or
// changes a member, an editor, a grant, an invite or the organization's access
// policy asks a person, whatever the policy, a remembered answer, a setup grant
// or the guardian would otherwise have said. Where nobody can be asked (a task
// node, a Factory step, a headless run) the gate refuses it with the reason.
//
// A PERSON ACTING DIRECTLY IS UNAFFECTED. Their own `!` command, a desk control
// and a card they pressed are not judged by this table: it is read only on the
// model's road through the gate ([Policy.Check] for an agent's call).

// accessChangeRulePrefix starts every rule this floor answers with.
const accessChangeRulePrefix = "changes who may reach "

// accessChangingTools are the agent tools that change who may reach something:
// a team's membership is authority over the member's conversation and a read of
// its transcript.
var accessChangingTools = map[string]string{
	"team_add":    "a team: adds a member",
	"team_remove": "a team: removes a member",
}

// AccessChangingTools is the table above, by name and in one order, for the
// law that every agent tool which changes access is on it.
func AccessChangingTools() []string {
	names := make([]string, 0, len(accessChangingTools))
	for name := range accessChangingTools {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

// accessPaths are the engine and organization routes that change access when
// called with anything but a read.
var accessPaths = []string{"/grants", "/v1/org/policy", "/members", "/invites"}

// ChangesAccess reports whether a call changes who may reach something, with
// the rule to show for it.
func ChangesAccess(tool string, args json.RawMessage) (string, bool) {
	tool = strings.TrimSpace(tool)
	if what, ok := accessChangingTools[tool]; ok {
		return accessChangeRulePrefix + what, true
	}
	if tool != ToolBash {
		return "", false
	}
	command, ok := bashCommand(args)
	if !ok {
		return "", false
	}
	return commandChangesAccess(command)
}

// CommandChangesAccess is [ChangesAccess] for a shell command line, for the
// runtimes that run their own tool loop and never reach the session's gate (the
// senior-dev delegate, the exec toolbox). They have nobody to ask, so a hit is
// a refusal there.
func CommandChangesAccess(command string) (string, bool) {
	return commandChangesAccess(command)
}

// AccessChangeRefusal is the words such a runtime refuses with.
func AccessChangeRefusal(rule string) string {
	return "Refused: this command " + rule + ", and an agent may not change who can reach something without a person's yes. Nobody here can give it; tell the person what access you need and why, and let them make the change."
}

// AccessChangeRule reports whether a decision's rule is this floor's.
func AccessChangeRule(rule string) bool {
	return strings.HasPrefix(strings.TrimSpace(rule), accessChangeRulePrefix)
}

// commandChangesAccess reads every simple command of a line, and the text of
// any quoted word that is itself a command line (`bash -c '…'`, `ssh host '…'`).
func commandChangesAccess(command string) (string, bool) {
	return commandChangesAccessDepth(command, 0)
}

func commandChangesAccessDepth(command string, depth int) (string, bool) {
	for _, words := range commandWords(command, false) {
		if what, ok := wordsChangeAccess(words); ok {
			return accessChangeRulePrefix + what, true
		}
		if depth >= 3 {
			continue
		}
		for _, word := range words {
			if strings.ContainsAny(word, " \t\n;|&") {
				if rule, ok := commandChangesAccessDepth(word, depth+1); ok {
					return rule, true
				}
			}
		}
	}
	return "", false
}

// wordsChangeAccess is one simple command read for a change of access.
func wordsChangeAccess(words []string) (string, bool) {
	for i, word := range words {
		switch path.Base(word) {
		case "canvas":
			if what, ok := canvasChangesAccess(words[i+1:]); ok {
				return what, true
			}
		case "curl", "wget", "http", "https", "xh":
			if what, ok := requestChangesAccess(words[i+1:]); ok {
				return what, true
			}
		}
	}
	return "", false
}

// canvasChangesAccess reads the canvas program's own verbs: `members add`
// makes or changes a member's role, `invite` asks an actor in, and `rpc`
// applies raw operations, which can carry either.
func canvasChangesAccess(args []string) (string, bool) {
	var verbs []string
	for _, arg := range args {
		if !strings.HasPrefix(arg, "-") {
			verbs = append(verbs, arg)
		}
		if len(verbs) == 2 {
			break
		}
	}
	if len(verbs) == 0 {
		return "", false
	}
	switch {
	case verbs[0] == "members" && len(verbs) > 1 && verbs[1] == "add":
		return "a canvas: canvas members add", true
	case verbs[0] == "invite":
		return "a canvas: canvas invite", true
	case verbs[0] == "rpc":
		return "a canvas: canvas rpc", true
	}
	return "", false
}

// requestChangesAccess is an HTTP client call that writes to an access route.
// A plain read of who holds a role is not a change.
func requestChangesAccess(args []string) (string, bool) {
	route, writes := "", false
	for i, arg := range args {
		lower := strings.ToLower(arg)
		switch {
		case arg == "-X" || lower == "--request":
			if i+1 < len(args) && !readMethod(args[i+1]) {
				writes = true
			}
		case strings.HasPrefix(arg, "-X") && len(arg) > 2:
			writes = writes || !readMethod(arg[2:])
		case strings.HasPrefix(lower, "--request="):
			writes = writes || !readMethod(arg[len("--request="):])
		case strings.HasPrefix(lower, "--method="):
			writes = writes || !readMethod(arg[len("--method="):])
		case arg == "-d" || arg == "-F" || arg == "-T" || strings.HasPrefix(lower, "--data") || lower == "--json" || lower == "--form" || lower == "--upload-file" || strings.HasPrefix(lower, "--post-"):
			writes = true
		case arg == "POST" || arg == "PUT" || arg == "PATCH" || arg == "DELETE":
			// httpie and xh name the method as a word.
			writes = true
		}
		for _, p := range accessPaths {
			if strings.Contains(arg, p) {
				route = p
			}
		}
	}
	if route == "" || !writes {
		return "", false
	}
	return fmt.Sprintf("an access route: %s", route), true
}

// readMethod is an HTTP method that only reads.
func readMethod(method string) bool {
	return strings.EqualFold(method, "GET") || strings.EqualFold(method, "HEAD") || strings.EqualFold(method, "OPTIONS")
}

// accessFloor turns an allow into a question for a call that changes access.
func accessFloor(tool string, args json.RawMessage, decision Decision) Decision {
	if decision.Action != ActionAllow {
		return decision
	}
	if rule, hit := ChangesAccess(tool, args); hit {
		return Decision{Action: ActionPrompt, Rule: rule}
	}
	return decision
}
