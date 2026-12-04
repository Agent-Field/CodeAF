package session

import (
	"encoding/json"
	"path"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"
)

// A step's label says what Afi is doing ("Checking Gmail"). Its meaning says
// what a person cares about beside it: whose thing it looks at, what it
// found, what it does on their behalf, and what a failure means for them.
//
// Every part is read from the call itself: its tool, its arguments and its
// answer, by fixed rules in this file. NO MODEL IS ASKED: a step costs nothing
// more to explain than it did to run, and a reopened conversation says the
// same meaning its live rows did. A part the rules cannot read is left out,
// never guessed.

// StepRef is one of the person's things a step touches, as a client draws it
// as a chip: its kind, its id and the name a person knows it by.
type StepRef struct {
	Kind string `json:"kind"`
	ID   string `json:"id,omitempty"`
	Name string `json:"name,omitempty"`
}

// The kinds of thing a step touches.
const (
	StepRefConnector  = "connector"
	StepRefProject    = "project"
	StepRefTask       = "task"
	StepRefFile       = "file"
	StepRefChat       = "chat"
	StepRefPerson     = "person"
	StepRefAutomation = "automation"
)

// EffectKind is what a step does for the person in the world: sends,
// creates, changes or deletes something. [EffectNone] is a declared "only
// looks" and never travels.
type EffectKind string

const (
	EffectNone   EffectKind = ""
	EffectSend   EffectKind = "send"
	EffectCreate EffectKind = "create"
	EffectChange EffectKind = "change"
	EffectDelete EffectKind = "delete"
)

// StepEffect is what a step does on the person's behalf. While the step runs
// it is what it will do; once it ended well it is what it did, with what it
// made and how to take it back. A step that did not end well did nothing and
// carries no effect.
type StepEffect struct {
	Kind EffectKind `json:"kind"`
	// Words is the effect in one plain line, in the tense of where the step
	// is: "Creating a task: Book the venue", "Created a task: Book the venue".
	Words  string   `json:"words"`
	Target *StepRef `json:"target,omitempty"`
	// Undo is the id of the object the step made, which [StepUndoVerb] takes
	// back as {id: undo, rev: undo_rev} for the turn the step ran in; absent
	// when no engine path can take it back.
	Undo    string `json:"undo,omitempty"`
	UndoRev int    `json:"undo_rev,omitempty"`
	// Approval says the person was asked before it ran.
	Approval bool `json:"approval,omitempty"`
}

// StepUndoVerb is the method an Afi turn's creations are undone by: the
// effect's undo and undo_rev go in its objects, for the turn the step ran in.
// afi.turn.effects says whether the undo is still open.
const StepUndoVerb = "afi.turn.undo"

// StepFailure is what a failed step means for the person, in a class a
// client can say plainly, and the fix when there is one.
type StepFailure struct {
	Reason string   `json:"reason"`
	Fix    *StepFix `json:"fix,omitempty"`
}

// The classes of failure.
const (
	FailureNotConnected = "not_connected"
	FailureNoAccess     = "no_access"
	FailureNotFound     = "not_found"
	FailureTimedOut     = "timed_out"
	FailureOther        = "other"
)

// StepFix is the one action that puts a failure right.
type StepFix struct {
	Action    string `json:"action"`
	Connector string `json:"connector,omitempty"`
	Label     string `json:"label,omitempty"`
}

// FixConnect connects the named connector (plugins.describe says how).
const FixConnect = "connect"

// StepMeaning is a step's meaning beside its label. Every part is omitted
// when the rules cannot read it.
type StepMeaning struct {
	Source  *StepRef     `json:"source,omitempty"`
	Found   string       `json:"found,omitempty"`
	Effect  *StepEffect  `json:"effect,omitempty"`
	Failure *StepFailure `json:"failure,omitempty"`
}

// StepCall is one call as the meaning rules read it.
type StepCall struct {
	Tool string
	// Service and Connector are the connected account the call acts through,
	// by id and by display name; empty for a call that reaches none.
	Service, Connector string
	Args, Output       string
	// Ended is false while the call runs; OK is how it ended.
	Ended, OK bool
	// Refused is a door that turned the call away.
	Refused bool
	// Asked is an approval the person was asked for this call.
	Asked bool
}

// ToolStepMeaning is one call's meaning where it stands.
func ToolStepMeaning(c StepCall) StepMeaning {
	c.Tool = strings.TrimSpace(c.Tool)
	args := stepFields(c.Args)
	out := stepFields(c.Output)
	m := StepMeaning{Source: stepSource(c, args, out)}
	failed := c.Ended && (!c.OK || c.Refused)
	if failed {
		m.Failure = stepFailure(c, m.Source)
		return m
	}
	if kind := stepEffects[c.Tool]; kind != EffectNone {
		m.Effect = &StepEffect{Kind: kind, Target: stepTarget(c.Tool, args), Approval: c.Asked}
		if c.Ended {
			if made := stepMade(c.Tool, out); made != nil {
				m.Effect.Target = made
			}
			m.Effect.Undo, m.Effect.UndoRev = stepUndo(c.Tool, out)
		}
		m.Effect.Words = stepEffectWords(c, m.Effect.Target)
	}
	if c.Ended {
		m.Found = stepFound(c.Tool, c.Output, out)
	}
	return m
}

// ToolStepIntent is the action a call takes for the person, restated in one
// line from its own arguments: "Send an email to venue@example.com: Dates".
// It is "" for a call that does nothing for the person.
func ToolStepIntent(tool, args string) string {
	tool = strings.TrimSpace(tool)
	if stepEffects[tool] == EffectNone {
		return ""
	}
	phrase, ok := stepPhrases[tool]
	if !ok {
		return ""
	}
	f := stepFields(args)
	line := capitalFirst(phrase.verb.base + " " + phrase.object)
	switch tool {
	case "gmail_send":
		if to := f.str("to"); to != "" {
			line += " to " + to
		}
		return stepIntentLine(line, f.str("subject"))
	case "slack_send":
		if ch := f.str("channel"); ch != "" {
			line += " to " + ch
		}
		return line
	case "team_send":
		if to := strings.TrimPrefix(f.str("to"), "@"); to != "" {
			line = "Message @" + to
		}
		return stepIntentLine(line, "")
	case "ws_remind":
		said := f.str("title")
		if said == "" {
			said = f.str("say")
		}
		if when := f.obj("when").str("words"); when != "" && said != "" {
			said += ", " + when
		}
		return stepIntentLine(line, said)
	case "write", "edit":
		if p := f.firstStr("path", "file_path"); p != "" {
			return stepIntentLine(line, path.Base(p))
		}
	}
	return stepIntentLine(line, f.firstStr("title", "name", "subject"))
}

func stepIntentLine(line, what string) string {
	if what = stepLine(what, 80); what != "" {
		return line + ": " + what
	}
	return line
}

// stepEffects is what every tool with step words does for the person. Each
// tool declares it, EffectNone included; the law in stepmeaning_test.go
// holds it whole against stepPhrases. A connector's own tools, which no table
// can know in advance, declare nothing and say no effect.
var stepEffects = map[string]EffectKind{
	"bash": EffectChange, "read": EffectNone, "write": EffectChange, "edit": EffectChange,
	"grep": EffectNone, "find": EffectNone, "ls": EffectNone,

	"ask": EffectNone, RequestSecretToolName: EffectNone,

	"read_document": EffectNone, "view_image": EffectNone,
	"generate_image": EffectCreate, "generate_music": EffectCreate, "generate_video": EffectCreate,
	"edit_video": EffectChange, "speak": EffectCreate, "share_deliverable": EffectSend,

	"web_search": EffectNone, "web_fetch": EffectNone,
	"use_service": EffectChange, "services": EffectNone,
	"gmail_search": EffectNone, "gmail_read": EffectNone, "gmail_send": EffectSend,
	"calendar_list": EffectNone, "calendar_create": EffectCreate,
	"slack_search": EffectNone, "slack_read_thread": EffectNone, "slack_list_channels": EffectNone,
	"slack_send": EffectSend, "ws_mail": EffectNone,

	"remember": EffectCreate, "forget": EffectDelete,
	"search_memories": EffectNone, "search_conversations": EffectNone,
	"search_knowledge": EffectNone, "read_knowledge": EffectNone,
	"track": EffectNone, "recall": EffectNone, "commit": EffectNone,

	"settings": EffectNone, "change_setting": EffectChange, "manual": EffectNone,
	"workspace": EffectChange, "load_capability": EffectNone, "use_skill": EffectNone,
	"jobs": EffectNone, "watch": EffectCreate, "start_chat": EffectCreate,

	"workspace_snapshots": EffectNone, "workspace_restore": EffectChange,
	"workspace_merge": EffectChange, "workspace_fork": EffectCreate,

	"propose_task": EffectCreate, "quick_task": EffectCreate, "tasks": EffectNone,
	"read_task": EffectNone, "items": EffectChange, "divide_work": EffectCreate,
	"revise_assignment": EffectChange, "revise_design": EffectChange,
	"plan_edit": EffectChange, "stage_result": EffectChange,

	"automation": EffectCreate, "automation_report": EffectNone,

	"build_harness": EffectCreate, "propose_subharness": EffectCreate,
	"list_harnesses": EffectNone, "list_subharnesses": EffectNone,

	"factory_add": EffectCreate, "factory_start": EffectChange,
	"factory_floor": EffectNone, "factory_status": EffectNone,
	"factory_run": EffectChange, "factory_item": EffectChange, "factory_recipe": EffectChange,
	"factory_answer": EffectChange, "factory_task": EffectCreate, "factory_act": EffectChange,
	"factory_follow_pr": EffectChange, stagePRBaseSyncToolName: EffectChange,

	"team_status": EffectNone, "team_read": EffectNone,
	"team_send": EffectSend, "team_post": EffectSend,
	"team_start": EffectChange, "team_stop": EffectChange,
	"team_add": EffectCreate, "team_remove": EffectDelete,
	"team_decide": EffectSend, "team_escalate": EffectSend, "team_raise": EffectSend,
	"team_link": EffectChange, "team_close_report": EffectSend, "team_dissolve": EffectDelete,
	"crew_propose": EffectCreate,

	WorkstreamPagesTool: EffectChange, WSCanvasTool: EffectChange,
	"ws_project_create": EffectCreate, "ws_creation_context": EffectNone,
	"ws_tasks": EffectNone, "ws_task_create": EffectCreate, "ws_task_propose": EffectCreate,
	"ws_task_update": EffectChange, "ws_task_comment": EffectSend,
	"ws_files": EffectNone, "ws_file_read": EffectNone, "ws_remind": EffectCreate,
	"ws_file_create": EffectCreate, "ws_file_suggest": EffectChange, "ws_file_comment": EffectSend,
	"ws_chats": EffectNone, "ws_chat_start": EffectCreate, WSDecisionsTool: EffectNone,
	"ws_ask_answer": EffectChange, "ws_order_create": EffectCreate, "ws_order_pause": EffectChange,
	OrgLibraryTool: EffectNone, OrgProposeSetupTool: EffectCreate,
}

// actingVerbs are the step words that say a step acts for the person; a tool
// said with one must declare an effect (the law).
var actingVerbs = map[string]bool{
	"add": true, "create": true, "send": true, "remove": true, "write": true, "edit": true,
	"change": true, "update": true, "draft": true, "make": true, "post": true, "message": true,
	"share": true, "set up": true, "restore": true, "merge": true, "turn": true, "save": true,
	"forget": true, "comment": true, "apply": true,
}

// stepConnectors are the built-in connector tools' accounts, by tool prefix:
// the account's id (what plugins.* name it by) and the name a person knows.
var stepConnectors = []struct{ prefix, id, name string }{
	{"gmail_", "google", "Gmail"},
	{"calendar_", "google", "Google Calendar"},
	{"slack_", "slack", "Slack"},
	{"ws_mail", "mail", "Mail"},
}

func stepConnector(c StepCall) *StepRef {
	for _, k := range stepConnectors {
		if strings.HasPrefix(c.Tool, k.prefix) {
			return &StepRef{Kind: StepRefConnector, ID: k.id, Name: k.name}
		}
	}
	if c.Service != "" || c.Connector != "" {
		name := c.Connector
		if name == "" {
			name = c.Service
		}
		return &StepRef{Kind: StepRefConnector, ID: c.Service, Name: name}
	}
	return nil
}

// stepSource is the person's thing the call looks at or acts in.
func stepSource(c StepCall, args, out stepFieldSet) *StepRef {
	if ref := stepConnector(c); ref != nil {
		return ref
	}
	switch c.Tool {
	case "read", "write", "edit":
		return stepFileRef(args.firstStr("path", "file_path"))
	case "ws_task_update", "ws_task_comment":
		return stepRef(StepRefTask, args.str("task"), out.obj("task").str("title"))
	case "read_task":
		return stepRef(StepRefTask, args.firstStr("task", "id"), "")
	case "ws_file_read":
		return stepRef(StepRefFile, args.str("file"), out.str("name"))
	case "ws_file_suggest", "ws_file_comment":
		return stepRef(StepRefFile, args.str("file"), "")
	case "ws_order_pause":
		return stepRef(StepRefAutomation, args.str("order"), "")
	case "team_send", "team_read":
		return stepPerson(args.firstStr("to", "member", "handle"))
	case "use_service":
		return stepRef(StepRefConnector, args.str("service"), "")
	}
	return nil
}

// stepTarget is what an acting call will act on, from its arguments.
func stepTarget(tool string, args stepFieldSet) *StepRef {
	switch tool {
	case "gmail_send":
		if to := args.str("to"); to != "" {
			return &StepRef{Kind: StepRefPerson, Name: to}
		}
	case "team_send":
		return stepPerson(args.firstStr("to", "member", "handle"))
	case "ws_task_create", "ws_task_propose", "propose_task", "quick_task":
		return stepRef(StepRefTask, "", args.str("title"))
	case "ws_task_update", "ws_task_comment":
		return stepRef(StepRefTask, args.str("task"), "")
	case "ws_file_create":
		return stepRef(StepRefFile, "", args.str("name"))
	case "ws_file_suggest", "ws_file_comment":
		return stepRef(StepRefFile, args.str("file"), "")
	case "write", "edit":
		return stepFileRef(args.firstStr("path", "file_path"))
	case "ws_project_create":
		return stepRef(StepRefProject, "", args.str("name"))
	case "ws_order_create", "ws_remind", "automation":
		return stepRef(StepRefAutomation, "", args.firstStr("name", "title"))
	case "ws_order_pause":
		return stepRef(StepRefAutomation, args.str("order"), "")
	case "start_chat", "ws_chat_start":
		return stepRef(StepRefChat, "", args.firstStr("title", "name"))
	}
	return nil
}

// stepMadeKinds are the tools whose answer names the thing they made or
// changed, and where in it.
var stepMadeKinds = map[string]struct{ kind, at string }{
	"ws_task_create":    {StepRefTask, "task"},
	"ws_task_update":    {StepRefTask, "task"},
	"ws_task_propose":   {StepRefTask, "task"},
	"ws_file_create":    {StepRefFile, "file"},
	"ws_project_create": {StepRefProject, ""},
	"ws_order_create":   {StepRefAutomation, ""},
	"ws_order_pause":    {StepRefAutomation, ""},
}

func stepMade(tool string, out stepFieldSet) *StepRef {
	k, ok := stepMadeKinds[tool]
	if !ok {
		return nil
	}
	row := out
	if k.at != "" {
		row = out.obj(k.at)
	}
	return stepRef(k.kind, row.str("id"), row.firstStr("title", "name"))
}

// stepUndoable are the creations an Afi turn records and afi.turn.undo takes
// back (internal/factory/serve's afi_turn_effects.go).
var stepUndoable = map[string]string{
	"ws_task_create": "task", "ws_file_create": "file",
	"ws_project_create": "", "ws_order_create": "",
}

func stepUndo(tool string, out stepFieldSet) (string, int) {
	at, ok := stepUndoable[tool]
	if !ok {
		return "", 0
	}
	row := out
	if at != "" {
		row = out.obj(at)
	}
	id, rev := row.str("id"), row.int("rev")
	if id == "" || rev <= 0 {
		return "", 0
	}
	return id, rev
}

// stepEffectWords says the effect in the step's own words and tense, with
// what it acts on: "Sent an email to venue@example.com".
func stepEffectWords(c StepCall, target *StepRef) string {
	words := ToolStepWords(c.Tool, c.Connector)
	line := words.Running
	if c.Ended {
		line = words.Done
	}
	if target == nil || target.Name == "" {
		return line
	}
	if target.Kind == StepRefPerson {
		return line + " to " + target.Name
	}
	return line + ": " + target.Name
}

// stepLists are the list answers counted for found, by field and noun.
var stepLists = []struct{ field, one, many string }{
	{"tasks", "task", "tasks"},
	{"files", "file", "files"},
	{"decisions", "decision", "decisions"},
	{"orders", "automation", "automations"},
	{"results", "result", "results"},
	{"items", "item", "items"},
	{"messages", "message", "messages"},
	{"threads", "thread", "threads"},
	{"events", "event", "events"},
	{"chats", "chat", "chats"},
}

// stepCountLine is a tool's own first line that already says what it found:
// "2 messages match "venue".", "No events between …".
var stepCountLine = regexp.MustCompile(`^(No|[0-9]+) [^\n]{1,100}$`)

// stepFound is what a call that ended well found, said shortly.
func stepFound(tool, raw string, out stepFieldSet) string {
	if stepEffects[tool] != EffectNone && tool != "bash" {
		return ""
	}
	switch tool {
	case "grep", "find":
		n := 0
		for _, line := range strings.Split(raw, "\n") {
			if strings.TrimSpace(line) != "" {
				n++
			}
		}
		if tool == "find" {
			return stepCount(n, "file", "files")
		}
		return stepCount(n, "match", "matches")
	case "bash", "read", "ls", "web_fetch", "read_document", "manual":
		return ""
	}
	if out != nil {
		for _, l := range stepLists {
			if list, ok := out[l.field]; ok {
				var rows []json.RawMessage
				if json.Unmarshal(list, &rows) == nil {
					return stepCount(len(rows), l.one, l.many)
				}
			}
		}
		return ""
	}
	first, _, _ := strings.Cut(strings.TrimSpace(raw), "\n")
	first = strings.TrimSpace(first)
	if stepCountLine.MatchString(first) {
		return strings.TrimSuffix(first, ".")
	}
	return ""
}

func stepCount(n int, one, many string) string {
	switch n {
	case 0:
		return "No " + many
	case 1:
		return "1 " + one
	}
	return strconv.Itoa(n) + " " + many
}

// stepFailure classes a failed call by the engine's and tool's own words.
func stepFailure(c StepCall, source *StepRef) *StepFailure {
	if c.Refused {
		return &StepFailure{Reason: FailureNoAccess}
	}
	said := strings.ToLower(c.Output)
	has := func(words ...string) bool {
		for _, w := range words {
			if strings.Contains(said, w) {
				return true
			}
		}
		return false
	}
	switch {
	case has("is not connected", "isn't connected", "not connected yet", "is not reachable from this conversation", "client_unavailable"):
		f := &StepFailure{Reason: FailureNotConnected}
		if source != nil && source.Kind == StepRefConnector && source.ID != "" {
			name := source.Name
			if name == "" {
				name = source.ID
			}
			f.Fix = &StepFix{Action: FixConnect, Connector: source.ID, Label: "Connect " + name}
		}
		return f
	case has("timed out", "deadline exceeded", "timeout"):
		return &StepFailure{Reason: FailureTimedOut}
	case has("not found", "no such", "404"):
		return &StepFailure{Reason: FailureNotFound}
	case has("forbidden", "permission", "not allowed", "unauthorized", "access denied", "401", "403"):
		return &StepFailure{Reason: FailureNoAccess}
	}
	return &StepFailure{Reason: FailureOther}
}

func stepRef(kind, id, name string) *StepRef {
	id, name = stepLine(id, 200), stepLine(name, 120)
	if id == "" && name == "" {
		return nil
	}
	return &StepRef{Kind: kind, ID: id, Name: name}
}

func stepFileRef(p string) *StepRef {
	if p = strings.TrimSpace(p); p == "" {
		return nil
	}
	return stepRef(StepRefFile, p, path.Base(p))
}

func stepPerson(handle string) *StepRef {
	if handle = strings.TrimPrefix(strings.TrimSpace(handle), "@"); handle == "" {
		return nil
	}
	return &StepRef{Kind: StepRefPerson, ID: handle, Name: "@" + handle}
}

func stepLine(s string, most int) string {
	s = strings.Join(strings.Fields(s), " ")
	if utf8.RuneCountInString(s) > most {
		s = string([]rune(s)[:most-1]) + "…"
	}
	return s
}

// stepFieldSet is a JSON object's fields, nil when the text is not one.
type stepFieldSet map[string]json.RawMessage

func stepFields(raw string) stepFieldSet {
	raw = strings.TrimSpace(raw)
	if !strings.HasPrefix(raw, "{") || len(raw) > 1<<20 {
		return nil
	}
	var f stepFieldSet
	if json.Unmarshal([]byte(raw), &f) != nil {
		return nil
	}
	return f
}

func (f stepFieldSet) str(key string) string {
	var s string
	if raw, ok := f[key]; ok && json.Unmarshal(raw, &s) == nil {
		return strings.TrimSpace(s)
	}
	return ""
}

func (f stepFieldSet) firstStr(keys ...string) string {
	for _, k := range keys {
		if s := f.str(k); s != "" {
			return s
		}
	}
	return ""
}

func (f stepFieldSet) int(key string) int {
	var n int
	if raw, ok := f[key]; ok && json.Unmarshal(raw, &n) == nil {
		return n
	}
	return 0
}

func (f stepFieldSet) obj(key string) stepFieldSet {
	if raw, ok := f[key]; ok {
		return stepFields(string(raw))
	}
	return nil
}
