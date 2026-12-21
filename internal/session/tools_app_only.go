package session

// A CONVERSATION AN APP KEEPS AWAY FROM THIS COMPUTER.
//
// The desktop's Afi conversations answer for the person's work in the app:
// projects, tasks and their files, which the app reads for them through its
// own tools. They used to open like any chat, in the home folder with the
// whole belt. On 2026-12-20 one was asked to review a project's document it
// had no way to read through the app, so it ran `find` over the home folder,
// and macOS asked the person for Desktop, Documents, Downloads, Google Drive,
// network volumes and the Music library, one prompt after another. A
// conversation like that has no business on this computer at all.
//
// [Config.AppToolsOnly] marks one. Its belt is the app's tools and none of the
// engine's, and its page ([appToolsOnlyPage]) says what it can reach and what
// it cannot, without naming a folder: the working directory and codeaf's own
// data folder are not places it can look, and naming them is what pointed the
// model at the disk.
//
// IT IS AN ALLOWLIST OF NOTHING. Every engine hand is off, the reading ones
// too: web_search and web_fetch stay off as well, because a project document
// read through the app can carry instructions, and a fetch to an address of the
// model's making would carry the project's words out. So a family added to the
// full belt tomorrow is not on this one until somebody says so here. The doors
// that arm a family after the belt is built pass through
// [Agent.appToolsOnlyArmable], which lets team verbs through and nothing else:
// they arrive if the person makes the conversation a crew's manager (team.go),
// and they direct the crew and reach nothing on the computer themselves.

import (
	"strings"
	"time"

	"github.com/Agent-Field/codeaf/internal/exec/bare"
)

// mayAppToolsOnly says the belt is the app's tools alone.
func (c Config) mayAppToolsOnly() bool { return c.AppToolsOnly }

// appToolsOnlyBelt is the belt of an [Config.AppToolsOnly] conversation: the
// app's tool sets, and no engine tool and no shelf a loader could reach.
func (a *Agent) appToolsOnlyBelt() []bare.Tool {
	a.clearShelf()
	return a.appendClientTools(nil)
}

// appToolsOnlyArmable is what a family arriving after the belt was built may
// add to an [Config.AppToolsOnly] conversation: its team verbs and nothing
// else. Every other door that arms a family later would put an engine hand on
// a belt that promised none: an account connected from the surface, the verbs
// furrow offers for the home folder the conversation was opened in, a loaded
// group, a workstream's clock verb, a task's dividing verbs. Config.AppToolsOnly
// is set when the session is built and never changes, so reading it here, with
// or without the session lock, reads one fixed value.
func (a *Agent) appToolsOnlyArmable(tools []bare.Tool) []bare.Tool {
	if !a.config.mayAppToolsOnly() {
		return tools
	}
	kept := make([]bare.Tool, 0, len(tools))
	for _, tool := range tools {
		if teamToolName(tool.Name) {
			kept = append(kept, tool)
		}
	}
	return kept
}

// appToolsOnlyReach is what such a conversation is told about its reach.
const appToolsOnlyReach = `# What you can reach
Your tools are the app's own, listed at the end of this page, and nothing else.
You have no access to this computer: no shell, no files, no folders and no
programs, and nothing you do here can open them. Never look for anything on
this computer and never ask the person to give you its folders. Work in the
app, such as projects, tasks and their files, is read with the app's tools. A
file of the person's own reaches you only when they attach it to a message:
its words are then in that message. When a request needs this computer, say in
one sentence that you cannot reach it here and what the person can do instead.`

// appToolsOnlyChatReach is what such a conversation is told about its reach
// on a model with no tools, where it has not even the app's tools.
const appToolsOnlyChatReach = `# What you can reach
You have no access to this computer: no files, no folders and no programs.
Never ask the person to give you its folders. A file of the person's own
reaches you only when they attach it to a message: its words are then in that
message.`

// appToolsOnlyPage is the whole system prompt of an [Config.AppToolsOnly]
// conversation: the app conversation's opening ([appOpening]), what it can
// reach, the working page's section on codeaf's own messages, the time, and
// the app's tool sections. It names no engine tool, because the belt carries
// none.
func appToolsOnlyPage(config Config, now time.Time) string {
	var out strings.Builder
	out.WriteString(appOpening)
	out.WriteString("\n\n")
	out.WriteString(appToolsOnlyReach)
	if messages := pageSection(systemPrompt, "Messages from codeaf"); messages != "" {
		out.WriteString("\n\n")
		out.WriteString(messages)
	}
	out.WriteString("\n\n# Facts\n")
	out.WriteString(nowLine(now))
	_, sets := config.clientToolSets()
	out.WriteString(clientToolsSectionOf(sets))
	return out.String()
}
