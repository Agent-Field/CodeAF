package session

import (
	"encoding/json"
	"strings"
)

// A tool call is shown to a person as a step: "Checking Gmail" while it runs,
// "Checked Gmail" once it has ended, "Couldn't check Gmail" when it failed.
// Every surface says the same words because they are written here, once, in a
// table keyed by tool name, and no client names a tool itself.
//
// The words are the product's: project, task, plan, automation, chat. A tool
// id never reaches a person, and neither does "workspace" or "agent".

// StepWords are the three lines one tool call is said in.
type StepWords struct {
	// Running is said while the call runs: "Checking Gmail".
	Running string
	// Done is said once it ended well: "Checked Gmail".
	Done string
	// Failed is said once it ended without doing its work: "Couldn't check Gmail".
	Failed string
}

// ToolStepWords is how a call to tool is said. connector is the display name
// of the account the call acts through ("Notion"), empty for a call that
// reaches none: a connector's own tools, which no table can know in advance,
// are said as checking that connector. Any other tool with no row is said in
// generic words, never by its id.
func ToolStepWords(tool, connector string) StepWords {
	tool, connector = strings.TrimSpace(tool), strings.TrimSpace(connector)
	if phrase, ok := stepPhrases[tool]; ok && !(tool == "use_service" && connector != "") {
		return phrase.words()
	}
	if connector != "" {
		return stepPhrase{verbCheck, connector}.words()
	}
	return StepWords{Running: "Working on a step", Done: "Finished a step", Failed: "A step didn't finish"}
}

// ToolCallStepWords is how one call is said when its arguments change what
// it does: `ws_remind` sets up a watch when it carries a look, and a reminder
// otherwise. Every other call is said as [ToolStepWords] says it.
func ToolCallStepWords(tool, connector, args string) StepWords {
	if strings.TrimSpace(tool) == wsRemindToolName && wsRemindIsWatch(args) {
		return stepPhrase{verbSetUp, "a watch"}.words()
	}
	return ToolStepWords(tool, connector)
}

// wsRemindIsWatch reports whether ws_remind's arguments carry a look.
func wsRemindIsWatch(args string) bool {
	var parsed struct {
		Look json.RawMessage `json:"look"`
	}
	if json.Unmarshal([]byte(args), &parsed) != nil {
		return false
	}
	look := strings.TrimSpace(string(parsed.Look))
	return look != "" && look != "null"
}

// stepVerb is one verb in the three forms a step needs.
type stepVerb struct{ base, ing, past string }

// stepPhrase is a verb and what it acts on: "check" + "Gmail".
type stepPhrase struct {
	verb   stepVerb
	object string
}

func (p stepPhrase) words() StepWords {
	return StepWords{
		Running: capitalFirst(p.verb.ing + " " + p.object),
		Done:    capitalFirst(p.verb.past + " " + p.object),
		Failed:  "Couldn't " + p.verb.base + " " + p.object,
	}
}

func capitalFirst(s string) string {
	if s == "" {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}

var (
	verbAdd      = stepVerb{"add", "adding", "added"}
	verbAnswer   = stepVerb{"answer", "answering", "answered"}
	verbApply    = stepVerb{"apply", "applying", "applied"}
	verbAsk      = stepVerb{"ask", "asking", "asked"}
	verbCheck    = stepVerb{"check", "checking", "checked"}
	verbClose    = stepVerb{"close", "closing", "closed"}
	verbComment  = stepVerb{"comment", "commenting", "commented"}
	verbCopy     = stepVerb{"copy", "copying", "copied"}
	verbCreate   = stepVerb{"create", "creating", "created"}
	verbDesign   = stepVerb{"design", "designing", "designed"}
	verbDraft    = stepVerb{"draft", "drafting", "drafted"}
	verbEdit     = stepVerb{"edit", "editing", "edited"}
	verbForget   = stepVerb{"forget", "forgetting", "forgot"}
	verbHandOff  = stepVerb{"hand off", "handing off", "handed off"}
	verbLink     = stepVerb{"link", "linking", "linked"}
	verbList     = stepVerb{"list", "listing", "listed"}
	verbLoad     = stepVerb{"load", "loading", "loaded"}
	verbLookAt   = stepVerb{"look at", "looking at", "looked at"}
	verbLookFor  = stepVerb{"look for", "looking for", "looked for"}
	verbLookUp   = stepVerb{"look up", "looking up", "looked up"}
	verbMake     = stepVerb{"make", "making", "made"}
	verbMerge    = stepVerb{"merge", "merging", "merged"}
	verbMessage  = stepVerb{"message", "messaging", "messaged"}
	verbNote     = stepVerb{"note", "noting", "noted"}
	verbOffer    = stepVerb{"offer", "offering", "offered"}
	verbPassUp   = stepVerb{"pass up", "passing up", "passed up"}
	verbPost     = stepVerb{"post", "posting", "posted"}
	verbPropose  = stepVerb{"propose", "proposing", "proposed"}
	verbRaise    = stepVerb{"raise", "raising", "raised"}
	verbRead     = stepVerb{"read", "reading", "read"}
	verbSetUp    = stepVerb{"set up", "setting up", "set up"}
	verbRecord   = stepVerb{"record", "recording", "recorded"}
	verbRemove   = stepVerb{"remove", "removing", "removed"}
	verbReport   = stepVerb{"report", "reporting", "reported"}
	verbRestore  = stepVerb{"restore", "restoring", "restored"}
	verbResume   = stepVerb{"resume", "resuming", "resumed"}
	verbRevise   = stepVerb{"revise", "revising", "revised"}
	verbRun      = stepVerb{"run", "running", "ran"}
	verbSave     = stepVerb{"save", "saving", "saved"}
	verbSearch   = stepVerb{"search", "searching", "searched"}
	verbSend     = stepVerb{"send", "sending", "sent"}
	verbSet      = stepVerb{"set", "setting", "set"}
	verbShare    = stepVerb{"share", "sharing", "shared"}
	verbSplit    = stepVerb{"split", "splitting", "split"}
	verbStart    = stepVerb{"start", "starting", "started"}
	verbStop     = stepVerb{"stop", "stopping", "stopped"}
	verbSuggest  = stepVerb{"suggest", "suggesting", "suggested"}
	verbSync     = stepVerb{"sync", "syncing", "synced"}
	verbTurn     = stepVerb{"turn", "turning", "turned"}
	verbUpdate   = stepVerb{"update", "updating", "updated"}
	verbUse      = stepVerb{"use", "using", "used"}
	verbWatchFor = stepVerb{"watch for", "watching for", "watched for"}
	verbWorkOn   = stepVerb{"work on", "working on", "worked on"}
	verbWrite    = stepVerb{"write", "writing", "wrote"}
	verbChange   = stepVerb{"change", "changing", "changed"}
)

// stepPhrases is every tool a session or Afi can call, said in plain words.
// The law in steplabel_test.go holds it whole against every belt.
var stepPhrases = map[string]stepPhrase{
	// The hands every belt starts from (internal/exec/bare).
	"bash":         {verbRun, "a command"},
	ScriptToolName: {verbRun, "a script"},
	"read":         {verbRead, "a file"},
	"write":        {verbWrite, "a file"},
	"edit":         {verbEdit, "a file"},
	"grep":         {verbSearch, "the files"},
	"find":         {verbLookFor, "files"},
	"ls":           {verbList, "a folder"},

	// Asking the person.
	"ask":                 {verbAsk, "you a question"},
	RequestSecretToolName: {verbAsk, "you for a key"},

	// Files, documents, pictures and sound.
	"read_document":     {verbRead, "a document"},
	"view_image":        {verbLookAt, "an image"},
	"generate_image":    {verbMake, "an image"},
	"generate_music":    {verbMake, "music"},
	"generate_video":    {verbMake, "a video"},
	"edit_video":        {verbEdit, "a video"},
	"speak":             {verbRecord, "spoken audio"},
	"share_deliverable": {verbShare, "a file"},

	// The web and connected accounts.
	"web_search":          {verbSearch, "the web"},
	"web_fetch":           {verbRead, "a web page"},
	"use_service":         {verbUse, "a connected account"},
	"services":            {verbCheck, "connected accounts"},
	"gmail_search":        {verbCheck, "Gmail"},
	"gmail_read":          {verbRead, "an email"},
	"gmail_send":          {verbSend, "an email"},
	"calendar_list":       {verbCheck, "your calendar"},
	"calendar_create":     {verbAdd, "a calendar event"},
	"slack_search":        {verbCheck, "Slack"},
	"slack_read_thread":   {verbRead, "a Slack thread"},
	"slack_list_channels": {verbCheck, "Slack channels"},
	"slack_send":          {verbSend, "a Slack message"},
	"ws_mail":             {verbCheck, "Mail"},

	// Memory, notes and what this chat has said before.
	"remember":             {verbSave, "a memory"},
	"forget":               {verbForget, "a memory"},
	"search_memories":      {verbSearch, "memories"},
	"search_conversations": {verbSearch, "past chats"},
	"search_knowledge":     {verbSearch, "knowledge"},
	"read_knowledge":       {verbRead, "knowledge"},
	"track":                {verbNote, "progress"},
	"recall":               {verbCheck, "notes"},
	"commit":               {verbClose, "a note"},

	// Settings, help and the chat's own place.
	"settings":        {verbCheck, "settings"},
	"change_setting":  {verbChange, "a setting"},
	"manual":          {verbRead, "the manual"},
	"workspace":       {verbSet, "this chat's folder"},
	"load_capability": {verbLoad, "a tool"},
	"use_skill":       {verbLookUp, "a skill"},
	"jobs":            {verbCheck, "background work"},
	"watch":           {verbWatchFor, "changes"},
	"start_chat":      {verbStart, "a new chat"},

	// Saved versions of a folder.
	"workspace_snapshots": {verbCheck, "saved versions"},
	"workspace_restore":   {verbRestore, "a saved version"},
	"workspace_merge":     {verbMerge, "changes"},
	"workspace_fork":      {verbCopy, "this chat"},

	// Tasks and plans.
	"propose_task":      {verbDraft, "a task"},
	"quick_task":        {verbStart, "a quick task"},
	"tasks":             {verbCheck, "tasks"},
	"read_task":         {verbRead, "a task"},
	"items":             {verbUpdate, "the checklist"},
	"divide_work":       {verbSplit, "the task"},
	"revise_assignment": {verbUpdate, "the task"},
	"revise_design":     {verbRevise, "the design"},
	"plan_edit":         {verbSuggest, "plan changes"},
	"stage_result":      {verbReport, "a stage result"},

	// Automations.
	"automation":        {verbWorkOn, "an automation"},
	"automation_report": {verbReport, "how the run went"},

	// Saved programs.
	"build_harness":      {verbDesign, "a saved program"},
	"propose_subharness": {verbOffer, "a saved program"},
	"list_harnesses":     {verbCheck, "saved programs"},
	"list_subharnesses":  {verbCheck, "saved programs"},

	// The Factory.
	"factory_add":           {verbAdd, "a Factory job"},
	"factory_start":         {verbStart, "a Factory job"},
	"factory_floor":         {verbCheck, "the Factory"},
	"factory_status":        {verbCheck, "the job"},
	"factory_run":           {verbUpdate, "the job's stages"},
	"factory_item":          {verbSuggest, "a change to the job"},
	"factory_recipe":        {verbSuggest, "a recipe change"},
	"factory_answer":        {verbAnswer, "a step question"},
	"factory_task":          {verbHandOff, "work in the job"},
	"factory_act":           {verbPropose, "pull request updates"},
	"factory_follow_pr":     {verbResume, "work on the pull request"},
	stagePRBaseSyncToolName: {verbSync, "the pull request"},

	// A team and its members.
	"team_status":       {verbCheck, "the team"},
	"team_read":         {verbRead, "a team member's page"},
	"team_send":         {verbMessage, "a team member"},
	"team_post":         {verbPost, "to the team"},
	"team_start":        {verbStart, "a team member"},
	"team_stop":         {verbStop, "a team member"},
	"team_add":          {verbAdd, "a team member"},
	"team_remove":       {verbRemove, "a team member"},
	"team_decide":       {verbAnswer, "a team member"},
	"team_escalate":     {verbPassUp, "a question"},
	"team_raise":        {verbRaise, "a conflict"},
	"team_link":         {verbLink, "a result to the team"},
	"team_close_report": {verbSend, "the closing report"},
	"team_dissolve":     {verbClose, "the team"},
	// The app's own client tool (cmd/codeaf's appcrewseat.go).
	"crew_propose": {verbPropose, "a crew"},

	// An organization's projects, tasks, files and automations.
	WorkstreamPagesTool:   {verbUpdate, "project pages"},
	WSCanvasTool:          {verbUpdate, "a canvas"},
	hostedCanvasTool:      {verbCheck, "canvases"},
	"ws_project_create":   {verbCreate, "a project"},
	"ws_creation_context": {verbCheck, "the project"},
	"ws_tasks":            {verbCheck, "tasks"},
	"ws_task_create":      {verbCreate, "a task"},
	"ws_task_propose":     {verbSuggest, "a task"},
	"ws_task_update":      {verbUpdate, "a task"},
	"ws_task_comment":     {verbComment, "on a task"},
	"ws_files":            {verbCheck, "files"},
	"ws_file_read":        {verbRead, "a file"},
	"ws_remind":           {verbSetUp, "a reminder"},
	"ws_file_create":      {verbCreate, "a file"},
	"ws_file_suggest":     {verbSuggest, "a file edit"},
	"ws_file_comment":     {verbComment, "on a file"},
	"ws_chats":            {verbCheck, "chats"},
	"ws_chat_start":       {verbStart, "a chat"},
	WSDecisionsTool:       {verbCheck, "decisions"},
	"ws_ask_answer":       {verbApply, "your answer"},
	"ws_order_create":     {verbDraft, "an automation"},
	"ws_order_pause":      {verbTurn, "off an automation"},
	OrgLibraryTool:        {verbCheck, "the library"},
	OrgProposeSetupTool:   {verbPropose, "an organization setup"},
}
