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

// orgRemindDoor is the organization's workstream door ws_remind drafts
// through, when this is a private Afi conversation in an organization's
// workstream: its server keeps and fires the order (factory's
// workstream_order_said.go), and Afi only ever drafts one paused there.
func (c Config) orgRemindDoor() WorkstreamWorkDoor {
	if c.readingTask() || c.InTask || c.AutomationRun != nil || c.Workstream == nil {
		return nil
	}
	door, ok := c.Workstream.(WorkstreamWorkDoor)
	private, made := c.Workstream.(interface{ PrivateAfiCreation() bool })
	if !ok || !made || !private.PrivateAfiCreation() {
		return nil
	}
	return door
}

func (a *Agent) wsRemindTools() []bare.Tool {
	if !a.config.mayRemindInWorkstream() && a.config.orgRemindDoor() == nil {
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
	"A REMINDER says a fixed line (`say`) at a time: `when.at` (RFC 3339 with offset, worked out from the `Now` line) or `when.in` (\"20m\", \"2h\", \"1d\") for once, `when.every` for a rhythm. A WATCH looks at something on a rhythm (`when.every`, how often it looks: \"15m\", \"1h\", or a five-field cron line in the person's zone), with a `look` (exactly one of `command`, `files`, or `tool` with `args`; or `afi: true` alone when there is no fixed way to look and you decide at check time: that look is work, so it asks the person first until they trust it) and a `condition` (\"a reply from the venue arrived\"), and says its line when the condition turns true. `look.once` makes it tell once and stop. CHOOSE THE LOOK BY THE CONDITION: a `tool` look is for a condition one call's answer shows by itself (a count, a status, a list that gained an entry); a condition about what something says or means (a file says the date is confirmed, a reply agrees) needs reading and judging, so it is `afi: true`. On an organization's workstream a look is `tool` (its reading tools or the web) or `afi`; `command` and `files` look on this computer and are refused there.\n\n" +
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
	`"say":{"type":"string","description":"The line said to the person when it fires."},` +
	`"budget_per_check_usd":{"type":"number","description":"An organization's watch only: the most one check may spend, as the person said it."},` +
	`"zone":{"type":"string","description":"The person's IANA time zone, which a cron rhythm is read in."}` +
	`},"required":["when","say"]}`

// wsRemindWork is the refusal of work on a clock.
const wsRemindWork = "Invalid arguments: this verb sets up reminders and watches only, which say a line (`say`). Work on a clock is set up under People and rules › Keeps running — Add an automation…; tell the person so."

// wsRemindArguments are `automation`'s arguments and what an organization's
// watch adds.
type wsRemindArguments struct {
	automationArguments
	BudgetPerCheckUSD float64 `json:"budget_per_check_usd"`
	Zone              string  `json:"zone"`
}

func (a *Agent) wsRemindTool(ctx context.Context, args json.RawMessage) (string, bool, error) {
	var sent wsRemindArguments
	if len(args) > 0 {
		if err := decodeToolArguments(args, &sent); err != nil {
			return rejectToolArguments(ctx, "Invalid arguments: "+err.Error()), true, nil
		}
	}
	parsed := sent.automationArguments
	if door := a.config.orgRemindDoor(); door != nil {
		return a.wsRemindOrg(ctx, door, sent)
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

// wsRemindOrgSpend refuses an organization's watch that names no budget.
const wsRemindOrgSpend = "Invalid arguments: an organization's watch checks as a turn of the workstream's agent, so it names what one check may spend (budget_per_check_usd). Ask the person how much one check may spend."

// wsRemindOrg drafts the reminder or watch PAUSED on the organization's
// server, through the same ws_order_create a person's Afi drafts work with:
// the person who looks after the workstream switches it on there.
func (a *Agent) wsRemindOrg(ctx context.Context, door WorkstreamWorkDoor, sent wsRemindArguments) (string, bool, error) {
	p := sent.automationArguments
	if strings.TrimSpace(p.Do) != "" || strings.TrimSpace(p.Say) == "" {
		return rejectToolArguments(ctx, wsRemindWork), true, nil
	}
	set := 0
	var when string
	for _, w := range []struct{ word, value string }{{"at", p.When.At}, {"in", p.When.In}, {"every", p.When.Every}} {
		if v := strings.TrimSpace(w.value); v != "" {
			set++
			when = w.word + " " + v
		}
	}
	if set != 1 {
		return rejectToolArguments(ctx, "Invalid arguments: send exactly one of when.at, when.in or when.every"), true, nil
	}
	order := map[string]any{"name": strings.TrimSpace(p.Title), "kind": "reminder", "says": strings.TrimSpace(p.Say), "when": when}
	if zone := strings.TrimSpace(sent.Zone); zone != "" {
		order["zone"] = zone
	}
	if l := p.Look; l != nil {
		if sent.BudgetPerCheckUSD <= 0 {
			return rejectToolArguments(ctx, wsRemindOrgSpend), true, nil
		}
		look := map[string]any{}
		for k, v := range map[string]string{"command": l.Command, "files": l.Files, "tool": l.Tool} {
			if v = strings.TrimSpace(v); v != "" {
				look[k] = v
			}
		}
		if len(l.Args) > 0 && string(l.Args) != "null" {
			look["args"] = l.Args
		}
		if l.Afi != nil && *l.Afi {
			look["afi"] = true
		}
		order["kind"], order["look"], order["condition"], order["budget_per_run_usd"] = "watch", look, strings.TrimSpace(l.Condition), sent.BudgetPerCheckUSD
		if l.Once != nil && *l.Once {
			order["once"] = true
		}
	}
	read, err := door.Work(ctx, "ws_creation_context", json.RawMessage(`{}`))
	if err != nil {
		return "Nothing changed: " + oneLine(err.Error()), true, nil
	}
	var context struct {
		Rev int `json:"rev"`
	}
	if json.Unmarshal([]byte(read), &context) != nil || context.Rev <= 0 {
		return "Nothing changed: the workstream's revision could not be read", true, nil
	}
	order["rev"] = context.Rev
	body, _ := json.Marshal(order)
	made, err := door.Work(ctx, "ws_order_create", body)
	if err != nil {
		return "Nothing changed: " + oneLine(err.Error()), true, nil
	}
	return made + "\nDrafted switched off on the organization's server: it says nothing until the person who looks after this workstream switches it on under People and rules › Keeps running. Tell the person so.", false, nil
}
