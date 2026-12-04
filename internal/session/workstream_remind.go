package session

// workstream_remind.go is a workstream conversation's one verb on the clock:
// `ws_remind` sets up a reminder or a watch for the workstream. Work on a
// clock is not this verb's; it is set up under People and rules, where the
// person writes its brief and sets its budget.
//
// It is the `automation` tool's proposal and nothing more ([Agent.proposeAutomation]):
// the order is saved PROPOSED before its card is up, so NOTHING RUNS BEFORE
// RATIFY (internal/automation's trust.go), and the card's yes ratifies it. An
// unanswered card leaves it proposed, where the workstream's People and rules
// page switches it on. It belongs to the workstream and answers nowhere but its
// own row ([automation.ScopeNotHere]), so the app puts a fired line in the
// Inbox (Needs you) and Afi's Today, and NEVER a task: only work (kind
// "order") makes a run the workstream's task.

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	"github.com/Agent-Field/codeaf/internal/automation"
	"github.com/Agent-Field/codeaf/internal/exec/bare"
)

const wsRemindToolName = "ws_remind"

// personalWorkstream is the conversation's workstream mark when it is a
// Personal workstream's, and "" otherwise: an organization's workstream runs
// its orders on its server, never on this computer.
func (c Config) personalWorkstream() string {
	if c.Workstream != nil {
		return ""
	}
	mark := WorkstreamAt(c.Place.Dir)
	if mark == "" || (automation.Automation{Workstream: mark}).OrgWorkstream() {
		return ""
	}
	return mark
}

// mayRemindInWorkstream is the whole rule for `ws_remind`: the `automation`
// verb's own rule ([Config.mayAutomate]) for a conversation that belongs to a
// Personal workstream.
func (c Config) mayRemindInWorkstream() bool {
	return !c.readingTask() && c.automationStore() != nil && c.AutomationRun == nil && !c.InTask && c.personalWorkstream() != ""
}

func (a *Agent) wsRemindTools() []bare.Tool {
	if !a.config.mayRemindInWorkstream() {
		return nil
	}
	return []bare.Tool{{
		Name:        wsRemindToolName,
		Description: wsRemindDescription,
		Schema:      json.RawMessage(wsRemindSchemaJSON),
		Execute:     a.wsRemindTool,
	}}
}

var wsRemindDescription = "Set up a reminder or a watch for this workstream. THE PERSON NEVER NAMES THIS TOOL; use it when they say \"remind me…\", \"keep an eye on…\", \"tell me when…\" or \"keep track of…\".\n\n" +
	"A REMINDER says a fixed line (`say`) at a time: `when.at` (RFC 3339 with offset, worked out from the `Now` line) or `when.in` (\"20m\", \"2h\", \"1d\") for once, `when.every` for a rhythm. A WATCH looks at something on a rhythm (`when.every`, how often it looks: \"15m\", \"1h\", or a five-field cron line in the person's zone), with a `look` (exactly one of `command`, `files`, or `tool` with `args`; or `afi: true` alone when there is no fixed way to look and you decide at check time: that look is work, so it asks the person first until they trust it) and a `condition` (\"a reply from the venue arrived\"), and says its line when the condition turns true. `look.once` makes it tell once and stop.\n\n" +
	"The person sees a card and nothing runs until they say yes; keep their sentence verbatim in `words` and give a short `title`. When it fires, its line waits for them in Needs you. Work on a clock (\"every Monday, draft the update\") is NOT this tool: tell them to set it up under People and rules › Keeps running — Add an automation…"

var wsRemindSchemaJSON = `{"type":"object","properties":{` +
	`"title":{"type":"string","description":"A short name, a few words."},` +
	`"words":{"type":"string","description":"The person's own sentence, verbatim."},` +
	`"when":{"type":"object","properties":{` +
	`"at":{"type":"string","description":"One moment, RFC 3339 with its offset."},` +
	`"in":{"type":"string","description":"One moment as a distance from now: 20m, 2h, 1d."},` +
	`"every":{"type":"string","description":"A rhythm: a five-field cron line in the person's zone, or an interval of at least a minute (15m, 2h, 1d)."},` +
	`"words":{"type":"string","description":"The schedule as the person said it."}}},` +
	`"look":{"type":"object","description":"A watch's look; absent for a reminder.","properties":{` +
	`"command":{"type":"string","description":"A shell command."},` +
	`"files":{"type":"string","description":"A glob; ** spans folders."},` +
	`"tool":{"type":"string","description":"A tool to call."},` +
	`"service":{"type":"string","description":"The connected account the tool belongs to."},` +
	`"args":{"type":"object","description":"The tool's arguments."},` +
	`"condition":{"type":"string","description":"What every look is checked against, as a plain sentence."},` +
	`"once":{"type":"boolean","description":"Tell once, then stop watching."},` +
	`"afi":{"type":"boolean","description":"A plain-words watch: no command, files or tool; you decide how to look at check time."}}},` +
	`"say":{"type":"string","description":"The line said to the person when it fires."}` +
	`},"required":["when","say"]}`

// wsRemindWork is the refusal of work on a clock.
const wsRemindWork = "Invalid arguments: this verb sets up reminders and watches only, which say a line (`say`). Work on a clock is set up under People and rules › Keeps running — Add an automation…; tell the person so."

func (a *Agent) wsRemindTool(ctx context.Context, args json.RawMessage) (string, bool, error) {
	var parsed automationArguments
	if len(args) > 0 {
		if err := decodeToolArguments(args, &parsed); err != nil {
			return rejectToolArguments(ctx, "Invalid arguments: "+err.Error()), true, nil
		}
	}
	store, workstream := a.config.automationStore(), a.config.personalWorkstream()
	if store == nil || workstream == "" {
		return "there is nothing here to keep reminders in", true, nil
	}
	if strings.TrimSpace(parsed.Do) != "" || strings.TrimSpace(parsed.Say) == "" {
		return rejectToolArguments(ctx, wsRemindWork), true, nil
	}
	parsed.Worktree, parsed.Limits = nil, automationLimitsArguments{}
	now := time.Now()
	item, problem := a.automationFrom(ctx, parsed, now)
	if problem != "" {
		return rejectToolArguments(ctx, problem), true, nil
	}
	item.Workstream, item.AnswersIn = workstream, automation.ScopeNotHere
	out, failed, err := a.proposeAutomation(ctx, store, item, parsed.When.Words, now, true)
	if err != nil {
		return out, failed, err
	}
	return out + "\nnow: " + time.Now().Format("15:04 -07:00"), failed, nil // the card may have been up for minutes
}
