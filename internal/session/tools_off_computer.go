package session

// A CONVERSATION KEPT OFF THIS COMPUTER THAT STILL REACHES PAST IT.
//
// The desktop's Afi conversations on a task or a project are kept off this
// computer with the app's tools alone ([Config.AppToolsOnly],
// tools_app_only.go). The home Afi, the one in the Afi tab, was left with the
// whole belt, because the person's mail, the web and what it remembers are
// its work. Since 2026-12-20 it loses this computer too: no shell, no file
// or folder hand, nothing that runs a program here. It keeps
// the person's accounts (Gmail and the rest), the web and memory, beside the
// app's own tools and the team verbs it directs its crews with.
//
// [Config.OffComputer] marks one. It is the app-tools-only mark with a wider
// belt and nothing else wider: every door that starts work on this computer
// is shut by the one predicate both marks answer ([Config.keptOffComputer]),
// every agent it starts carries the mark (agent.go's newChildAgent, and a
// crew member its manager starts, cmd/codeaf's crewStart), and its page names
// no folder, no shell and no data folder ([offComputerPage]).
//
// IT IS AN ALLOWLIST TOO. [Agent.offComputerBelt] names the families it
// carries, so a family added to the full belt tomorrow is not on this one
// until somebody says so here. A family armed after the belt is built passes
// [Agent.offComputerArmable]: team verbs and an account's own tools, nothing
// else. An account that runs as a program on this computer (a custom MCP
// server started from a command) is never asked what it serves, because
// asking starts the program ([Agent.armServed]).

import (
	"errors"
	"strings"
	"time"

	"github.com/Agent-Field/codeaf/internal/exec/bare"
)

// mayOffComputer says the belt is [Agent.offComputerBelt]: kept off this
// computer with its accounts, the web and memory. The narrower app-tools-only
// mark wins when both are set.
func (c Config) mayOffComputer() bool { return c.OffComputer && !c.AppToolsOnly }

// keptOffComputer says this conversation may not reach this computer by any
// door, whichever mark keeps it off: no task, quick task, hand-over, route or
// read sweep starts work here for it, it is told of no attached folder, and
// every agent it starts is kept off too. Both marks are set when the session
// is built and never change, so this reads fixed values.
func (c Config) keptOffComputer() bool { return c.AppToolsOnly || c.OffComputer }

// Belt is the two marks this conversation was built with: app tools only, and
// off this computer. They never change, so a caller that holds it reads fixed
// values.
func (a *Agent) Belt() (appToolsOnly, offComputer bool) {
	return a.config.AppToolsOnly, a.config.OffComputer
}

// ErrOffComputerWork is what every door that would start work on this computer
// answers a conversation kept off it, whichever mark keeps it off: a person's
// task (`/task`, session.act's task.start, with an effort, on a paired computer
// or over a workspace set), a program (`/<program>`, program.start), a saved
// harness or sub-harness, a run carried on, done again, recovered or moved
// here, a waiting task retried, a command run again, a planner run.
//
// THE WORKER ANY OF THEM STARTS IS NOT THIS CONVERSATION'S CHILD. A run's bash
// worker is built from a fresh config in internal/run (bashworker.go), with a
// shell and the file tools in a copy of a folder here, so the floor under every
// child ([Agent.newChildAgent]) does not hold it: the door has to. Each door
// refuses before it reserves a number, seeds a store or cuts a copy, and the
// run road's one body refuses again ([Agent.startOrJoinTaskRunVia],
// [Agent.driveBeltRun]) for a road that forgets.
var ErrOffComputerWork = errors.New("this conversation is kept off this computer, so it starts no work here: start the work as a task in the project that holds its files")

// offComputerWork is [ErrOffComputerWork] for a conversation kept off this
// computer, nil for every other.
func (c Config) offComputerWork() error {
	if c.keptOffComputer() {
		return ErrOffComputerWork
	}
	return nil
}

// applyOffComputer takes out of a conversation kept off this computer every
// seam whose run would work here, as [Config.applyMinimalContext] does for a
// blinders run: saved harnesses and the runner that gives each one a shell and
// the file tools in the workspace with its gates answered (cmd/codeaf's
// chatv3_harness.go), the sub-harnesses a page or a bundle adds, and the
// programs `/<name>` hands work to. With the seams gone nothing can match a
// harness's cues and raise its offer card, `/harness` and `/subharness` find
// nothing to run, and no program is listed. It runs once, at the top of
// [newAgent].
func (c *Config) applyOffComputer() {
	if !c.keptOffComputer() {
		return
	}
	c.Harnesses, c.HarnessStore, c.RunHarness = nil, nil, nil
	c.Subharnesses, c.Delegates = nil, nil
	c.SubharnessMemory, c.SubharnessLastRun, c.SubharnessRecordRun = nil, nil, nil
}

// offComputerBelt is the belt of an [Config.OffComputer] conversation: the app's
// tool sets, `ask`, the memory hands, the web pair and the accounts pair, each
// on its own condition as on the full belt, and no shelf a loader could reach.
// Team verbs arrive when the conversation is made a crew's manager (team.go),
// and an account's family when it is picked up, both through armFamily.
func (a *Agent) offComputerBelt() []bare.Tool {
	a.clearShelf()
	tools := []bare.Tool{a.askTool()}
	// Memory: the person's kept lines, the knowledge they opted into, and the
	// words of their earlier conversations, all read from codeaf's own store.
	tools = append(tools, a.memoryTools()...)
	tools = append(tools, a.knowledgeTools()...)
	tools = append(tools, a.conversationTools()...)
	// The web: a search, and a page read through a reader service, never a
	// request this computer makes to an address the model chose.
	tools = append(tools, a.searchTools()...)
	// The person's accounts: their mail, calendar and the rest.
	tools = append(tools, a.connectTools()...)
	return a.appendClientTools(tools)
}

// offComputerArmable is what a family arriving after the belt was built may add
// to an [Config.OffComputer] conversation: team verbs, which direct a crew, and
// the tools of one of the person's accounts, which reach that account. Every
// other door that arms a family later would put a hand on this computer: the
// verbs furrow offers for the folder the conversation was opened in, a task's
// dividing verbs, a workstream's clock verb, a loaded group.
//
// An account's tool is told by [Agent.serviceOf], the reading the approval gate
// takes: a served tool by the record written just before it is armed, the
// others by their names.
func (a *Agent) offComputerArmable(tools []bare.Tool) []bare.Tool {
	if !a.config.mayOffComputer() {
		return tools
	}
	kept := make([]bare.Tool, 0, len(tools))
	for _, tool := range tools {
		if teamToolName(tool.Name) || a.serviceOf(tool.Name) != "" {
			kept = append(kept, tool)
		}
	}
	return kept
}

// reachableServices is the accounts this conversation may be told of: all of
// them, less the ones that run as a program on this computer when it is kept
// off it.
func (a *Agent) reachableServices() []connectStatus {
	services := a.connect.Services()
	if !a.config.keptOffComputer() {
		return services
	}
	kept := services[:0:0]
	for _, service := range services {
		if !service.Local {
			kept = append(kept, service)
		}
	}
	return kept
}

// offComputerLocalService is what an account that runs as a program on this
// computer answers a conversation kept off it.
func offComputerLocalService(connected string) string {
	return connected + ", but it runs as a program on this computer, which this conversation cannot reach. " +
		"Nothing was loaded. Do the work without it and say so plainly."
}

// offComputerReach is what such a conversation is told about its reach. Each
// family it names is on its belt by the same condition [Agent.offComputerBelt]
// builds it with, so the page never promises a hand the belt lacks.
func offComputerReach(c Config) string {
	var reach []string
	if _, sets := c.clientToolSets(); len(sets) > 0 {
		reach = append(reach, "the app's own tools, listed at the end of this page")
	}
	if c.hasConnect() {
		reach = append(reach, "the person's connected accounts, such as their mail and calendar")
	}
	if c.SearchProvider != nil || c.SearchFetcher != nil {
		reach = append(reach, "the web")
	}
	if c.Memory != nil {
		reach = append(reach, "what is kept in memory")
	}
	var out strings.Builder
	out.WriteString(`# What you can reach
You have no access to this computer: no shell, no files, no folders and no
programs, and nothing you do here can open them or start work that runs here.
Never look for anything on this computer and never ask the person to give you
its folders.`)
	if len(reach) > 0 {
		out.WriteString(" Through your tools you reach " + joinReach(reach) + ", and nothing else.")
	}
	out.WriteString(`
A file of the person's own reaches you only when they attach it to a message:
its words are then in that message. Every agent you start, a crew member
included, is kept off this computer too. When a request needs this computer,
say in one sentence that you cannot reach it here and what the person can do
instead.`)
	return out.String()
}

// joinReach lists the families in prose: "a", "a and b", "a, b and c".
func joinReach(parts []string) string {
	if len(parts) < 2 {
		return strings.Join(parts, "")
	}
	return strings.Join(parts[:len(parts)-1], ", ") + " and " + parts[len(parts)-1]
}

// offComputerPage is the whole system prompt of an [Config.OffComputer]
// conversation: the opening (the app's when it gave tools, codeaf's own for a
// crew member it started), what it can reach, the working page's section on
// codeaf's own messages, the time, and the app's tool sections. It names no
// folder, shell or data folder: those are not places it can look, and naming
// them is what pointed a model at the disk.
func offComputerPage(config Config, now time.Time) string {
	var out strings.Builder
	out.WriteString(engineOpening)
	out.WriteString("\n\n")
	out.WriteString(offComputerReach(config))
	if messages := pageSection(systemPrompt, "Messages from codeaf"); messages != "" {
		out.WriteString("\n\n")
		out.WriteString(messages)
	}
	out.WriteString("\n\n# Facts\n")
	out.WriteString(nowLine(now))
	_, sets := config.clientToolSets()
	out.WriteString(clientToolsSectionOf(sets))
	return withAppOpening(out.String(), sets)
}
