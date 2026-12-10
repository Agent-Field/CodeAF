package tui3

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/Agent-Field/codeaf/internal/config"
	"github.com/Agent-Field/codeaf/internal/connect"
	"github.com/Agent-Field/codeaf/internal/crewroute"
	"github.com/Agent-Field/codeaf/internal/fuzzy"
	"github.com/Agent-Field/codeaf/internal/modelsource"
	"github.com/Agent-Field/codeaf/internal/provider"
	"github.com/Agent-Field/codeaf/internal/roles"
	"github.com/Agent-Field/codeaf/internal/session"
	teamstore "github.com/Agent-Field/codeaf/internal/teams"
)

// THE SETTINGS PANEL: /settings, or ctrl+, — the FIRST of the three fullscreen
// pages this surface draws at every width, and the one the other two are
// modelled on. The second is the task page (taskview.go's [taskSheet]), which
// ctrl+. opens; the third is home (home.go's [homeView]), which /home and a
// double space open. The phone tier's status deck (statusdeck.go) and tool
// detail (expand.go) take the frame as well, but only at [tierPhone]. All of
// them take the frame WHOLE, and this file is where the grammar for doing that
// was written down.
//
// It is omp's INTERACTIONS sheet over codeaf's own registry, and the whole of
// what this file adds to that registry is a UI SKIN: which tab a row belongs
// under, what it is called there, the one line it says about itself, and which
// widget answers it. NOT ONE SETTING IS DECLARED HERE. Every row comes from
// [config.Settings] — the same rows the v2 sheet renders, written through the
// same writers — because a second place to declare a knob is a second place for
// a knob to disagree with itself.
//
// Four rules hold the design together:
//
//   - THE MAP IS TOTAL over the registry. A row nobody placed would be a row
//     nobody could reach, so chrome_test.go fails the build when a registry key
//     has no [settingMeta]. A new setting lands as one registry row plus one
//     line in [settingUI], which is the same trade omp makes.
//   - The panel is MODAL and fullscreen. A settings sheet is not something you
//     read the conversation past, and the alternative — a bottom-anchored list
//     of twenty-eight rows — would have taken the frame anyway while pretending
//     not to. It was the ONLY such thing for a while and is not any more; the
//     rule it established is that a surface which takes the frame takes it
//     WHOLE, keyboard and pointer with it, and every fullscreen surface since
//     has been written to it. THE THREE ARE MUTUALLY EXCLUSIVE BY CONSTRUCTION:
//     opening any one of settings, the task page or home closes the other two
//     ([app.openSettings], [app.showTaskPlace] and [app.openHome] each say so),
//     because two pages that both believe they own the frame is a frame that
//     draws one and takes keys for the other.
//   - Every write goes through [config.Setting.Apply], which validates in plain
//     language and persists to the GLOBAL profile. The project layer
//     (<workspace>/.codeaf/config.json) is deliberately not writable from here:
//     it is a file a repository commits, and a panel that edited it would be
//     this surface committing to somebody's repository on their behalf.
//   - A refusal is SHOWN, never swallowed. A pinned row, a seam the door did
//     not wire, a number outside its band — each answers in the registry's own
//     words on the foot line.
//
// The two-space indent, the dim values and the single accent are styles.go's
// palette and nothing new: the panel is a list, and this surface already knows
// what a list looks like (palette.go's overlayRow draws every row here).

// Category labels are presentation only; persisted setting keys stay unchanged.
const (
	tabGeneral   = "General"
	tabProviders = "Models"
	tabMemory    = "Memory"
	tabTasks     = "Tasks"
	tabTeams     = "AI teams"
	tabSafety    = "Permissions"
	tabSpending  = "Spending"
	tabPrivacy   = "Privacy"
	// Compatibility names keep existing internal entry points on their new category.
	tabSession   = tabMemory
	tabContext   = tabProviders
	tabWorkspace = tabGeneral
	tabDisplay   = tabGeneral
)

var settingTabs = []string{tabGeneral, tabProviders, tabMemory, tabTasks, tabTeams,
	tabSafety, tabSpending, tabConnections, tabDevices, tabPrivacy}
var settingTabCategory = map[string]string{
	tabSpending: config.CategorySpending, tabSafety: config.CategorySafety,
	tabTasks: config.CategoryTasks, tabTeams: config.CategoryTeams,
}

// settingWidget is how a row is ANSWERED, which is not quite how it reads.
// The registry's [config.SettingKind] says what a value is; this says what the
// keyboard does to it.
type settingWidget uint8

const (
	// widgetText opens the one-line submenu: enter saves, empty clears, esc
	// cancels. It is the default because most rows are a word or a number.
	widgetText settingWidget = iota
	// widgetToggle flips in place on enter or space. Booleans only.
	widgetToggle
	// widgetCycle opens the registry's short list of choices before saving.
	widgetCycle
	// widgetLane walks the four answers to "which machine behind this model" —
	// auto, pinned, pinned but borrowable, and openrouter. It is not
	// [widgetCycle] because two of the four carry a NAME the registry cannot
	// list: the lanes come from what has been measured, and a row of static
	// choices could only offer the ones somebody thought of on the day.
	widgetLane
	// widgetSelect opens THE MODEL PICKER — the same component /model opens
	// (palette.go), filter box, ranking, and rows carrying window, price and
	// arena score. A slot row is a model choice, and a model choice is a thing
	// this surface already knows how to ask; a second, plainer list would be a
	// worse way to answer the same question in the same product.
	widgetSelect
)

// settingMeta is the UI half of a registry row: where it is shown, what it is
// called there, the one line under it, and the widget that answers it.
//
// label and about may be empty, and then the registry's own Label and the first
// sentence of its Hint are used. That is not laziness — the registry's words are
// already the product's words (internal/config, rule 14), and repeating them
// here would be a second copy to keep in step. The overrides exist for the rows
// whose registry hint is three sentences long: a panel row gets ONE line.
// Masking is deliberately NOT one of these fields. A credential row masks
// itself — [config.Setting] carries Secret and its reader already hands back
// dots and a tail — so this panel never sees the key at all, which is the only
// arrangement in which it cannot leak one. What the flag buys HERE is the edit
// box: it opens on the row's displayed value (the mask), and the registry's
// writer treats an unchanged mask as "no change", so enter on a row somebody
// only looked at does not overwrite their key with a row of bullets.
type settingMeta struct {
	tab    string
	label  string
	about  string
	widget settingWidget
}

// settingUI is the skin: registry key → where it lives and how it is answered.
//
// The tabs are a reading of the rows and not of the categories: internal/config
// groups by what a row IS (models, spending, practice, interface); a person
// opening this panel is looking for what a row is ABOUT. "session ceiling" is a
// dollar figure and it lives under Session, because the question it answers is
// "what may THIS conversation do".
var settingUI = map[string]settingMeta{
	config.KeyChatModelRotation: {
		tab: tabProviders, label: "quick switch models", widget: widgetSelect,
		about: "choose your chat models in rotation order. Enter adds or removes a model; remove and add again to move it to the end. The switch beside your chat model uses this list.",
	},
	// ── Session ─────────────────────────────────────────────────────────────
	config.KeyToolApprovalMode: {
		tab: tabSafety, label: "tool approvals", widget: widgetCycle,
		about: "what happens when the model asks to run a tool. Dangerous shell " +
			"commands are asked about whichever way this is set.",
	},
	config.KeyToolApprovals: {
		tab: tabSafety, label: "tool exceptions", widget: widgetText,
		about: "exceptions to the answer above, one per tool: read:allow, bash:prompt.",
	},
	// And under the tool exceptions, the exceptions for the one tool a per-tool
	// answer cannot really answer. It is where "always, this command" on an
	// approval question lands, so it is also where a person comes to take one
	// back: this is the row the card's receipt sends them to.
	config.KeyBashApprovals: {
		tab: tabSafety, label: "shell command rules", widget: widgetText,
		about: "answers for single shell commands, first match wins: " +
			"allow git status*, deny rm -rf *.",
	},
	// It sits directly under the two rows it modifies, because that is what it
	// is: not a fourth approval mode but a filter in front of the one above —
	// it can only spare you a question, never answer one those rows refuse.
	config.KeyGuardian: {
		tab: tabSafety, label: "guardian", widget: widgetCycle,
		about: "asks a small model first whether a call is plainly safe, so you " +
			"are only asked about the rest.",
	},
	// And directly under those three, because it is the last thing that can
	// happen to the question they raise: the reminder clock. It used to count
	// toward NO (F41) and does not — at expiry the card pauses and keeps
	// waiting, which is why it still sits here and not beside the task
	// countdown that starts work on its own.
	config.KeyConsentTimeout: {
		tab: tabSafety, label: "approval countdown", widget: widgetText,
		about: "seconds an approval question counts down before it pauses and keeps waiting. " +
			"Never answers no; any key stops the clock; 0 waits from the start.",
	},
	config.KeyBashBackgroundAfter: {
		tab: tabSafety, label: "background after", widget: widgetText,
		about: config.BashBackgroundAfterHint,
	},
	config.KeyFactoryCommandTimeout: {
		tab: tabSafety, label: "factory command limit", widget: widgetText,
		about: config.FactoryCommandTimeoutHint,
	},
	// THE FOUR ssh ROWS ARE THE MACHINE'S AND NOT THE CONVERSATION'S, and that
	// is a correction. They sat under Session for four waves on the argument
	// that a link is a property of the session running over it — but every one
	// of them lands NEXT LAUNCH, which the registry's own hint says, so none of
	// them is about the conversation in front of the reader at all. What a
	// person is actually looking for when their `--host` link keeps dropping is
	// "how does this machine reach that one", and this tab is already the one
	// that answers what codeaf may reach on your behalf: the Google and Slack
	// sign-in rows below are the same question asked about a service.
	//
	// THE TAB LITERALLY NAMED `Connections` COULD NOT TAKE THEM. It builds its
	// rows from the engine's account catalog rather than from the registry
	// (connectcaps.go), so a registry row filed there would be a row nobody can
	// reach — which is the fault this map exists to prevent. The word doing two
	// jobs on one screen is a real defect and it is still open; moving these off
	// Session is the half of it that can be fixed without renaming a tab whose
	// rows are all sign-ins.
	config.KeySSHControlPersist: {
		tab: tabWorkspace, label: "ssh reuse", widget: widgetText,
		about: "seconds an ssh connection stays reusable after it closes, so a quick " +
			"reconnect skips the handshake. 0 turns it off; a change lands next launch.",
	},
	config.KeySSHServerAlive: {
		tab: tabWorkspace, label: "ssh heartbeat", widget: widgetText,
		about: "seconds of silence before ssh asks whether the far machine is still there. " +
			"0 turns heartbeats off; a change lands next launch.",
	},
	config.KeySSHServerMisses: {
		tab: tabWorkspace, label: "ssh missed heartbeats", widget: widgetText,
		about: "how many unanswered heartbeats end a dead connection — three with the " +
			"default heartbeat notices one in about nine seconds. A change lands next launch.",
	},
	config.KeySSHIPQoS: {
		tab: tabWorkspace, label: "ssh traffic", widget: widgetCycle,
		about: "how ssh marks its traffic: lowdelay by default, af21 on networks that honor " +
			"it, none where marking is filtered. A change lands next launch.",
	},
	// THE MACHINERY IS NOT THE SURFACE'S TO NAME, and a settings row is as much
	// the surface as a card is. The key is the engine's ([config.KeyTaskAudit])
	// and it keeps its name; what a person reads is what the switch DOES to their
	// work — the task's own claim that it is finished is taken on trust, or it is
	// not — because that, and not the shape of the apparatus behind it, is the
	// thing they are being asked to decide.
	// And above the check, the other end of a task's life: what happens the
	// moment you type /task. Both answers start ONE worker — the planned-graph
	// answer went with the road it named — so what a person is choosing between is
	// whether their brief is READ for width before that worker starts, and the row
	// is written as that question rather than as a switch over machinery.
	config.KeyTaskStart: {
		tab: tabTasks, label: "starting a task", widget: widgetCycle,
		about: "what /task does with your brief: sized reads it for width first, so " +
			"the one worker that starts can hand the parts out once it has opened the " +
			"material, single starts that worker without reading the brief at all.",
	},
	config.KeyTaskAudit: {
		tab: tabTasks, label: "check task work", widget: widgetCycle,
		about: "each task's work is checked over before it merges. " +
			"Off merges on the task's own word.",
	},
	// And under the check, the row that says what happens when the check came
	// back with nothing. It reads as a question about WHO — you, or the chat —
	// because that is the thing a person is deciding here; the state it is about
	// is spelled the way the card and the roster spell it, "your call",
	// rather than as the machinery that could not answer.
	config.KeyTaskSettle: {
		tab: tabSafety, label: "who settles work that needs a look", widget: widgetCycle,
		about: "ask puts it on the landed card for you. auto lets the chat read the " +
			"work and decide, and ask you only when it cannot tell.",
	},
	// The noticing row's label and detail are the registry's own (config's
	// settings.go Hint and its presentation), so the panel, the settings tool
	// and the manual read one spelling of what it does.
	config.KeyMemoryEnabled: {
		tab: tabSession, widget: widgetCycle,
	},
	// The countdown sits under the gate rows for the same reason the guardian
	// does: it is not a fourth approval mode but the OTHER clock in the room —
	// how long a proposed task waits for you before it starts on its own.
	config.KeyTaskAutoApprove: {
		tab: tabSafety, label: "task countdown", widget: widgetText,
		about: "seconds a proposed task waits for you before it starts. " +
			"0 waits for your answer instead.",
	},
	// And under the countdown, what happens at the OTHER end of a task: how many
	// times work that came back with something missing is sent back to finish it.
	config.KeyTaskRepairRounds: {
		tab: tabTasks, label: "task repair rounds", widget: widgetText,
		about: "times a task that came back with something missing is sent back to " +
			"finish it before it lands as incomplete. 0 lets the first gap end it.",
	},
	// And the three that say how much of it happens at once: the number you may
	// name, and the two readings of the machine that hold the next one back
	// whatever you named.
	config.KeyTaskParallel: {
		tab: tabTasks, label: "tasks at once", widget: widgetText,
		about: "how many tasks may run at the same time. Blank is no limit — the machine " +
			"and the provider are the real ceilings.",
	},
	config.KeyTaskMaxLoad: {
		tab: tabTasks, label: "busy machine", widget: widgetText,
		about: "the load per core at which new tasks wait instead of starting. Running " +
			"tasks are never touched. 0 stops watching.",
	},
	config.KeyTaskMinFreeMB: {
		tab: tabTasks, label: "memory floor", widget: widgetText,
		about: "MB of memory that must be free before another task starts. 0 stops " +
			"watching.",
	},
	// The disk budget sits with the machine's other limits because it is the same
	// kind of question: how much of this computer the work may occupy.
	config.KeyCellBudget: {
		tab: tabTasks, label: "disk for conversations", widget: widgetText,
		about: "GB the working files of finished conversations may use before the oldest " +
			"are shrunk to their saved copy. Fractions work: 0.5 is half a GB. Your own folders " +
			"are never touched. 0 is no limit.",
	},
	// And beside it, the other thing that is true of every task you hand off:
	// whose hands it goes into. It is answered by the PICKER, like the two tier
	// rows below it and for the same reason — a row that asks "which model" and
	// offers a blank line is asking a person to be the catalog.
	config.KeyTaskModel: {
		tab: tabTasks, label: "task model", widget: widgetSelect,
		about: "the model a task's worker runs on when you have not asked for another. " +
			"Blank leaves it to the crew: your /crew pin, or the model picked for each task.",
	},
	// Placement sits beside the worker model because both describe the work
	// handed out from this conversation rather than the chat's own calls.
	config.KeyTaskRunsOn: {
		tab: tabTasks, label: "Run tasks on", widget: widgetCycle,
		about: taskComputerHint,
	},
	// THE CREW'S THREE SEATS ARE REGISTRY ROWS AND ARE NOT DRAWN AS THREE ROWS.
	// Each is empty for AUTO — codeaf routes that seat per task — and a model id
	// written there is a PIN, the same pin `/crew pin` writes (internal/config's
	// crew.go). They are kept on this map because the map is total over the
	// registry, and the Providers tab draws them as ONE row, `seats`, whose
	// enter opens the crew panel ([sheet.crewDoorItem], crewpanel.go): one
	// place edits a seat, and it is the place that also says which models a
	// seat may be picked from and what the crews may spend.
	config.KeyTierReflexModel: {
		tab: tabProviders, label: "reflex", widget: widgetSelect,
		about: "near-free · reads every turn — memory, titles, safety",
	},

	config.KeyTierLowModel: {
		tab: tabProviders, label: "small work", widget: widgetSelect,
		about: "cheap · the small calls — names, digests, the safety gate",
	},
	config.KeyTierWorkerModel: {
		tab: tabProviders, label: "worker", widget: widgetSelect,
		about: "does the work · every task, its parts, every run node — most of the bill. Empty is auto: routed per task",
	},
	config.KeyTierHighModel: {
		tab: tabProviders, label: "checker", widget: widgetSelect,
		about: "reads finished work and checks what must not be wrong. Empty is auto: routed per task",
	},
	// The fourth class is the one whose value may name a LEVEL as well as a
	// model, so it is a TEXT box and not a picker: the picker returns an id, and
	// `moonshotai/kimi-k3:high` is an id with an instruction on it. ctrl+t in the
	// picker dials the CONVERSATION's effort and lives on the session; this one is
	// written down and outlives it.
	config.KeyTierMastermindModel: {
		tab: tabProviders, label: "planner", widget: widgetText,
		about: "plans runs and designs harnesses — add :low, :medium or :high. Empty is auto: routed per task",
	},
	config.KeyKnowledgeModel: {
		tab: tabProviders, label: "knowledge", widget: widgetSelect,
		about: "learns and organizes project knowledge in the background through OpenRouter. Applies to the next compilation; separate from your chat model.",
	},
	config.KeyModelRoles: {
		tab: tabProviders, label: "pinned roles", widget: widgetText,
		about: "exceptions to the five rows above, one per role: title:openai/gpt-5-mini.",
	},
	// It is a TEXT box and not a select, unlike the three class rows on Providers,
	// because the answer is an ORDER rather than a choice: a picker that returns
	// one id cannot express "this one, then that one", and a fallback list of one
	// is most of what makes this row worth having.
	config.KeyModelFallbacks: {
		tab: tabSession, label: "fallback models", widget: widgetText,
		about: "where a conversation goes when no host will take the request: " +
			"slugs, comma-separated, first tried first. Blank picks the nearest one.",
	},
	// It sits with the model rows and not with the approval ones because the
	// question it answers is about a MODEL'S OUTPUT rather than about what codeaf
	// is allowed to do on your behalf: the row decides what happens when the
	// model on the row above stops writing language.
	config.KeyReplyGuard: {
		tab: tabProviders, label: "reply guard", widget: widgetCycle,
		about: "on cuts a reply that has come apart — one line or one letter " +
			"repeated, alphabets mixed inside words — throws it away and asks " +
			"once more. Code blocks are never judged.",
	},

	// ── Context ─────────────────────────────────────────────────────────────
	//
	// The four rows of the context law, which is where compaction is actually
	// configured: fill decides WHEN a conversation is compacted, and the other
	// three decide what a call carries when it is.
	config.KeyContextFill: {
		tab: tabContext, label: "compact at", widget: widgetText,
		about: "how much of the model's window codeaf fills before it compacts, " +
			"as a percent. The rest stays as thinking and answer room.",
	},
	config.KeyCompletionReserve: {
		tab: tabContext, label: "answer room", widget: widgetText,
		about: "tokens every call keeps free for its answer and its reasoning.",
	},
	config.KeyWorkingSet: {
		tab: tabContext, label: "working set", widget: widgetText,
		about: "the most material kept quoted in front of a worker at once, " +
			"however large the model's window is.",
	},
	// THE UNIT IS A MULTIPLE AND THE PANEL SAYS SO. The row reads 250 by
	// default, and one line of "as a percent" over that number reads as a
	// percentage OF something — of a window, of a budget — which makes 250 look
	// like a mistake or like tokens mislabelled. It is neither: the registry's
	// figure is cumulative re-sends of the whole context expressed in hundredths,
	// so 100 is once and 250 is two and a half times over, and it is floored at
	// 100 rather than capped at 100 (internal/config's writeContextReuse: below
	// one whole context it is a refusal, not a governor). The label carries the
	// worked example, because the number a person sees is 250 and the sentence
	// under it has one job — making that number mean something.
	config.KeyContextReuse: {
		tab: tabContext, label: "context reuse", widget: widgetText,
		about: "how many times over one piece of work may re-send its whole " +
			"context before codeaf tells it to land: 100 is once, 250 is two and " +
			"a half times. At least 100.",
	},
	// Search is a context row for the reason the four above it are: it decides
	// what a model can put IN its context that it did not already have.
	config.KeySearchProvider: {
		tab: tabContext, label: "searching", widget: widgetCycle,
		about: "where a web search goes. auto uses the best back end your keys " +
			"reach and falls back to one that needs none.",
	},
	// THE KEY EVERY CALL RIDES sits on the Providers tab above the three search
	// keys: it is the credential the browser connection or a manual paste writes
	// (firstrun.go), and remains the replacement door after that.
	config.KeyAPIKey: {
		tab: tabProviders, label: "openrouter key", widget: widgetText,
		about: "the key codeaf talks to models with. A missing default key opens " +
			"connect openrouter in your browser; paste a replacement here if needed. " +
			"A change lands on this conversation at once.",
	},
	config.KeyExaKey: {
		tab: tabContext, label: "exa key", widget: widgetText,
		about: "an exa.ai key, which buys better results and page fetches than " +
			"the free back end. Optional.",
	},
	config.KeyFirecrawlKey: {
		tab: tabContext, label: "firecrawl key", widget: widgetText,
		about: "a firecrawl.dev key, for when the free monthly allowance runs " +
			"out. Optional.",
	},
	config.KeyJinaKey: {
		tab: tabContext, label: "jina key", widget: widgetText,
		about: "a jina.ai key. It buys nothing but headroom: page fetches already " +
			"work unauthenticated.",
	},

	// ── Spending ────────────────────────────────────────────────────────────
	//
	// MONEY, AND NOTHING THAT IS NOT MONEY. The three rows are the three rails a
	// person can actually turn, and the label of each one is THE SCOPE it bounds
	// — per day, per conversation, per plan — because that is the question being
	// asked and `daily budget` / `session ceiling` are the names of the keys
	// behind it. The order they read in, and the three readings that
	// stand between them, are settingspend.go's ([spendingItems]).
	//
	// EVERY HINT ENDS WITH WHAT HAPPENS AT THE LINE. A rail whose consequence is
	// unstated is a surprise rather than a setting, so each of these says what
	// the moment of reaching it looks like — waits, asks, refuses, stops — and
	// the registry's own hint says the same thing at more length.
	config.KeyDailyBudget: {
		tab: tabSpending, label: "per day", widget: widgetText,
		about: "what codeaf may spend on your work in a day. When the day's calls " +
			"reach it, new work waits for midnight or for you to raise it here. " +
			"none removes the limit.",
	},
	config.KeyPlanConsent: {
		tab: tabSpending, label: "per plan", widget: widgetText,
		about: "above this estimate a planned job quotes its step count and its " +
			"price and waits for your go-ahead — it asks, it does not stop. " +
			"none never asks.",
	},
	// It is `per conversation` and not `session ceiling` for this tab's whole
	// reason: the label is the SCOPE and the person is reading a column of
	// scopes. It sat on Session for four waves, one tab away from every other
	// figure it is compared against.
	config.KeySpendRail: {
		tab: tabSpending, label: "per conversation", widget: widgetText,
		about: "what one conversation may spend before it stops starting turns. " +
			"The turn in flight always finishes and your message stays yours to " +
			"send again. none removes the limit.",
	},

	// ── Workspace ───────────────────────────────────────────────────────────
	//
	// This machine and this project: what codeaf does with its own time here,
	// and what it may reach on your behalf.
	//
	// THE UPDATE ROW READS THE WAY UP ITS KEY DOES, unlike the hints row above:
	// on means codeaf keeps itself current. It sits on Workspace because it
	// answers what this MACHINE does on its own rather than how the surface
	// draws itself.
	config.KeyUpdateAuto: {
		tab: tabWorkspace, label: "auto update", widget: widgetToggle,
		// NO `about`: the registry's own hint is the sentence, said once.
	},
	// THE SIGNATURE AND THE MODEL'S NAME INSIDE IT: `attribution` turns signing
	// commits, pull requests, issues and comments on or off, and
	// `attribution.model` chooses whether the `Assisted-by` line says which
	// model it was.
	config.KeyAttribution: {
		tab: tabWorkspace, label: "attribution", widget: widgetToggle,
		about: config.AttributionHint,
	},
	config.KeyAttributionModel: {
		tab: tabWorkspace, label: "model in commits", widget: widgetToggle,
		about: config.AttributionModelHint,
	},
	config.KeyIdleHandoff: {
		tab: tabWorkspace, label: "idle handoff", widget: widgetToggle,
		about: config.IdleHandoffHint,
	},
	// REMOTE CONTROL SITS ON THE DEVICES TAB, below the computers it is about
	// (settings_devices.go). It is a registry row like the ones above, so the
	// toggle, the write and the "set by CODEAF_REMOTE_CONTROL" note are the code
	// every other switch already runs.
	config.KeyRemoteControl: {
		tab: tabDevices, label: "remote control", widget: widgetToggle,
		about: config.RemoteControlHint,
	},
	// The three rows Google and Slack connections are signed with. They belong on this tab
	// and not under Providers because they are not about which model answers
	// what: they are about what codeaf may REACH on your behalf, which is the
	// question this tab already holds.
	//
	// Neither of them is where a person connects an account — /connect is, and it
	// asks nothing but a keypress. These are for somebody signing in through
	// their own Google or Slack application rather than the ones codeaf ships
	// with, which is a setting and not a step.
	config.KeyGoogleOAuthClient: {
		tab: tabWorkspace, label: "google sign-in id", widget: widgetText,
		about: "identifies codeaf to Google when you connect an account. Blank " +
			"uses the one codeaf ships with.",
	},
	config.KeyGoogleOAuthSecret: {
		tab: tabWorkspace, label: "google sign-in secret", widget: widgetText,
		about: "the secret that goes with the id above. It is kept masked once saved.",
	},
	config.KeySlackOAuthClient: {
		tab: tabWorkspace, label: "slack sign-in id", widget: widgetText,
		about: "identifies codeaf to Slack when you connect a workspace. Blank uses " +
			"the one codeaf ships with.",
	},

	// ── Privacy ─────────────────────────────────────────────────────────────
	// Label and description come from the registry's own presentation, which
	// already files this switch under Privacy.
	config.KeyAfiMailTriage: {
		tab: tabPrivacy, widget: widgetToggle,
	},

	// ── Display ─────────────────────────────────────────────────────────────
	config.KeyHistoryEnabled: {
		tab: tabDisplay, label: "input history", widget: widgetToggle,
		about: "remembers the messages you send, so the up arrow walks them back " +
			"in a later session.",
	},
	config.KeyTelemetry: {
		tab: tabDisplay, label: "telemetry", widget: widgetToggle,
		about: "sends anonymous usage counts (version, OS, mode, session and error " +
			"counts); never prompts, code, paths or names. Off stops sending immediately. " +
			"Turning it on takes effect the next time codeaf starts. " +
			"docs/TELEMETRY.md in the repository lists every field.",
	},
	config.KeyDraftPersist: {
		tab: tabDisplay, label: "keep drafts", widget: widgetToggle,
		about: "keeps the half-typed message in the box across a restart, per directory.",
	},
	config.KeyTaskColumn: {
		tab: tabDisplay, label: "task column", widget: widgetToggle,
		about: "stands the task roster beside the chat. With no foreground command " +
			"to background, ctrl+g closes it and brings it back; this is where the answer is remembered.",
	},
	config.KeyQuickSwitch: {
		tab: tabDisplay, label: "quick switch", widget: widgetToggle,
		about: "ctrl+tab switches on the press where the terminal can send it. " +
			"Off, it waits for enter. alt+k always opens the list and waits for your choice.",
	},
	// THE ROW IS ON WORKSPACE AND READS THE OTHER WAY UP (the owner's placing,
	// 2026-09-22): `disable hints`, off by default, on to silence them. The key
	// underneath is still `ui.hints` meaning shown — a persisted identifier keeps
	// its bytes — and internal/config's row inverts on the way in and out, so
	// this door and `codeaf config` say the same word.
	config.KeyHints: {
		tab: tabWorkspace, label: "disable hints", widget: widgetToggle,
	},
	config.KeySplitPct: {
		tab: tabDisplay, label: "chat width", widget: widgetText,
		about: "the chat pane's share of the frame while the task rail is open.",
	},

	// ── Providers ───────────────────────────────────────────────────────────
	//
	// The model slots themselves are added by [init] from [config.ModelSlots],
	// so a sixth role or a sixth modality reaches this panel without anybody
	// editing this file — the same contract internal/config's own sheet keeps.
	//
	// EVERY ONE OF THEM ASKS ITS OWN QUESTION ([filterFor]). Five of these rows
	// are not conversations at all — drawing, speaking, composing, filming, and
	// the one that hears you — and the looking row wants a model that can SEE.
	// Answering all seven with the chat law, which is what this panel did, does
	// not give a media slot a list that is merely too wide: it gives it the exact
	// complement of the rows that could answer it.
	config.KeyMouse: {
		tab: tabDisplay, label: "mouse", widget: widgetCycle,
		about: "on gives hover and click; off gives the terminal's own text selection back.",
	},
	config.KeyTimestamps: {
		tab: tabDisplay, label: "timestamps", widget: widgetCycle,
		about: "footers puts a receipt under each finished turn; separators only marks the gaps.",
	},
	config.KeyWork: {
		tab: tabDisplay, label: "turn work", widget: widgetCycle,
		about: "fold completed turn machinery into one worked chip, or keep it open.",
	},
	config.KeyTeamsShare: {
		tab: tabGeneral, label: "share teams", widget: widgetCycle,
	},
	config.KeyIcons: {
		tab: tabDisplay, label: "step icons",
		about:  "Rich icons normally; plain symbols when your terminal needs them.",
		widget: widgetCycle,
	},
	// The pool row sits with the models it chooses among: the word decides
	// whether this machine reads the shared measurements and whether its own
	// runs are sent back, and nothing about the code leaves either way.
	config.KeyModelPool: {
		tab: tabProviders, label: "model pool", widget: widgetCycle,
		about: "codeaf picks your models from the public Model Pool, and your runs " +
			"improve it. On by default: what leaves is computed, text-free numbers " +
			"under a per-install nonce, never code, prompts or paths. read uses " +
			"the pool and sends nothing; off does neither.",
	},
	// The key sits under the pool row it guards: a private relay is the same
	// code under another keypair, and this is where the install is told whose
	// signature to trust. Blank is the key built into this binary.
	config.KeyModelPoolPublicKey: {
		tab: tabProviders, label: "pool key", widget: widgetText,
		about: "the public key a Model Pool index must be signed with. Blank " +
			"trusts the key built into codeaf; set it to read a relay of your own.",
	},
	config.KeyVisionModel: {
		tab: tabProviders, label: "looking", widget: widgetSelect,
		about: "the model that looks at images. Blank picks one that can see.",
	},
	config.KeyDocumentEngine: {
		tab: tabProviders, label: "reading", widget: widgetCycle,
		about: "which rung reads your documents. auto walks local, then free, then paid OCR.",
	},
	// HOW HARD EVERYTHING ON THIS MACHINE THINKS, on the tab that lists the
	// models it thinks with. The rung is not a model and not a price, but it is
	// the other half of what a call is made of, and a person who has just picked
	// a model is exactly the person deciding how hard to work it. It is the LAST
	// scope the resolver consults (internal/effort) and therefore the answer for
	// every conversation nobody has dialled by hand.
	//
	// IT IS ONE OF SEVERAL DOORS ONTO ONE LADDER and it says so plainly, because
	// a setting a person can reach many ways has to read the same in all of them:
	// this row is where the INSTALL'S rung is written, and the nearer scopes that
	// outrank it — a conversation's own rung beside the model above the message box
	// (effortchip.go), a task's (taskeffort.go), and the level dialled onto one
	// model in `/model` (palette.go) — take the same chord or key over their own
	// surfaces. A row that set a default without saying the default could be
	// overridden is a row people come back to confused.
	//
	// HOME'S RESTING CARD USED TO BE A SECOND DOOR ONTO THIS ROW and is retired,
	// so the sentence no longer offers it.
	config.KeyEffort: {
		tab: tabProviders, label: "thinking", widget: widgetCycle,
		about: "how hard the model thinks, unless something nearer the work says " +
			"otherwise. " + effortKey + " moves the rung of whatever you stand on — the rung " +
			"beside the model above the message box for one conversation or a task — and " +
			"ctrl+t in /model dials one model. This row answers for everything nobody dialled.",
	},
	// It belongs on this tab and not under Session because it is a question
	// about WHERE a request goes, not about what this conversation may do: one
	// model id is served by many endpoints, and this is which of their
	// differences the session pays attention to.
	config.KeyRouting: {
		tab: tabProviders, label: "routing", widget: widgetCycle,
		about: "one model is served by many hosts. simple is the one it ships with and " +
			"sends no preference of ours — no pinned host means the router's own default " +
			"answers, and a pinned host is the whole request; latency asks for the fastest " +
			"and demotes one that keeps being slow; price asks for the cheapest; off asks " +
			"for nothing, measures nothing, and leaves the two rows above it with no " +
			"host to name. a change here takes effect on your next message.",
	},
	// AND UNDER IT, THE MACHINE ITSELF. routing is about what every request
	// prefers; this is about which endpoint your conversation actually lands on.
	// ITS EXPLANATION IS NOT WRITTEN HERE. What `auto` does is the routing row's
	// answer and not this row's, so the words come from the one place that knows
	// them ([laneAutoSaid], filled in by [sheet.metaFor]) — the same door the
	// picker's own `auto` row reads. A sentence spelled here as well would be
	// this panel promising a takeover on a routing that runs none.
	config.LaneSettingKey(talkSlot): {
		tab: tabProviders, label: "host", widget: widgetLane,
	},
	config.KeyLaneGuard: {
		tab: tabProviders, label: "speed guard", widget: widgetToggle,
		about: "an answer that is slow to start is asked of the next-best host as well, " +
			"and you read whichever replies first. One extra call, under a tenth of spend.",
	},
	// HOW LONG A QUIET MODEL IS WAITED ON. It is the last row of the Models tab
	// (the registry places it there, so no row above it moves), and the sentence
	// under it is the registry's own (internal/config's responsePatienceSetting),
	// which interpolates the local multiple from the one constant, so this panel
	// cannot say a figure the transport does not use.
	config.KeyResponsePatience: {
		tab: tabProviders, label: "patience", widget: widgetText,
	},
	// AND THE OTHER HALF OF THE SAME QUESTION: the three rows above are about
	// WHERE a request goes, this is about how much rides in front of it. It is
	// on this tab and not under Session because the answer is a fact about the
	// model — how much room it has — rather than about this conversation.
	config.KeyPromptProfile: {
		tab: tabProviders, label: "prompt profile", widget: widgetCycle,
		about: "how much codeaf tells the model before you type. auto reads the model's " +
			"context window and goes lean under 32,000 tokens; lean and full say so yourself, " +
			"for a host that reports a window its model does not really have.",
	},
	// ── Teams ───────────────────────────────────────────────────────────────
	// The five defaults every team inherits, in the order a person reaches
	// for them (DESIGN.md section 8, the settings tab's Teams group).
	config.KeyTeamsQuestionsUp: {
		tab: tabTeams, label: "questions go to the manager", widget: widgetToggle,
		about: "a member's clarifying question goes to its manager first; you are asked only " +
			"what no manager can answer. Permission prompts always come to you.",
	},
	config.KeyTeamsWake: {
		tab: tabTeams, label: "team messages wake", widget: widgetToggle,
		about: "a manager's directive starts an idle member's turn, and a member's reply " +
			"starts the manager's. Off, messages wait for the next turn.",
	},
	config.KeyTeamsCapUSDDay: {
		tab: tabTeams, label: "daily cap per team", widget: widgetText,
		about: "what a team and the teams under it may spend in a day before its manager " +
			"asks you whether to go on. Blank or 0 is no cap.",
	},
	config.KeyTeamsSubSharePct: {
		tab: tabTeams, label: "sub-team share", widget: widgetText,
		about: "the share of its parent's cap a new sub-team starts with. Teams that " +
			"already exist keep theirs.",
	},
	config.KeyTeamsDepthLimit: {
		tab: tabTeams, label: "team depth", widget: widgetText,
		about: "how many levels of teams a manager may build, the top team counting as one. " +
			"1 means no sub-teams.",
	},
}

func init() {
	for _, slot := range config.ModelSlots() {
		settingUI[config.ModelSettingKey(slot.Slot)] = settingMeta{
			tab: tabProviders, label: slot.Label, widget: widgetSelect,
		}
	}
	// AND THE ONE SLOT THAT IS NOT A SLOT TO A READER. The registry calls it
	// "conversation", which is what it binds; a person opening this tab reads a
	// list of models codeaf uses and wants to know which one is theirs. It is the
	// same row, the same write, the same live seam onto [app.switchModel] — only
	// the word above the Models section changed.
	talk := settingUI[config.ModelSettingKey(talkSlot)]
	talk.label = "your model"
	talk.about = "the model you are talking to. Everything below it is a model codeaf " +
		"uses on your behalf."
	settingUI[config.ModelSettingKey(talkSlot)] = talk
}

// modelsSection is the order the Models rows LEAD the Providers tab in: your
// model, the crew word, the five classes in [roles.Tiers] order, and then the
// pins with the roles list hanging off them.
//
// It exists because registry order is not reading order. internal/config builds
// the model slot rows first and the tier rows a hundred lines later, which is the
// order they were written rather than the order a person meets them — and the
// crew only makes sense read directly above the five rows it writes. Every other
// row on the tab follows in registry order, so a row nobody placed here is still
// reachable rather than dropped ([sheet.build] states that).
//
// THE FOUR CLASSES COME FROM [roles.Tiers] and are not listed again here. A fifth
// tier is one line in that package and no lines in this one, which is the same
// contract the model slots keep.
var modelsSection = modelsSectionOrder()

func modelsSectionOrder() []string {
	// THE MACHINE COMES DIRECTLY UNDER THE MODEL, and that is the whole of why
	// this list exists at all. In registry order these three sat at the FOOT of
	// the tab, under the crew, the four classes and every role codeaf has —
	// forty rows below the one they are about — so a person who changed their
	// model never met the row saying which endpoint would serve it. They read
	// narrowest first: which machine answers THIS conversation, what `auto` may
	// spend to keep an answer moving, and then what every request prefers.
	//
	// THEY LIVE HERE AND NOWHERE ELSE. A row on two tabs is two places to look
	// for one answer and two rows that can disagree on screen.
	order := []string{
		config.ModelSettingKey(talkSlot),
		config.KeyChatModelRotation,
		config.LaneSettingKey(talkSlot),
		config.KeyLaneGuard,
		config.KeyRouting,
		config.KeyPromptProfile,
	}
	for _, tier := range roles.Tiers {
		order = append(order, tierSettingKey(tier))
	}
	return append(order, config.KeyKnowledgeModel, config.KeyModelRoles)
}

// tierSettingKey is the registry row one tier is set by. It is total over
// [roles.Tiers] and is the ONE place the mapping is written — the panel's tier
// word, its own roles source and the section order all read it, and a fifth tier
// with no row here would fail the build's own totality check rather than quietly
// read the cheap row.
func tierSettingKey(tier roles.Tier) string {
	switch tier {
	case roles.TierHigh:
		return config.KeyTierHighModel
	case roles.TierWorker:
		return config.KeyTierWorkerModel
	case roles.TierReflex:
		return config.KeyTierReflexModel
	case roles.TierMastermind:
		return config.KeyTierMastermindModel
	}
	return config.KeyTierLowModel
}

// settingMetaFor is the skin for one row, with the registry's own words filled
// in where the map left them out.
func settingMetaFor(row config.Setting) (settingMeta, bool) {
	meta, ok := settingUI[row.Key]
	if !ok {
		return settingMeta{}, false
	}
	presentation := row.ChatPresentation()
	if presentation.Hidden {
		return settingMeta{}, false
	}
	if presentation.Category != "" {
		meta.tab = presentation.Category
	}
	if presentation.Label != "" {
		meta.label = presentation.Label
	}
	if meta.label == "" {
		meta.label = row.Label
	}
	if presentation.Description != "" {
		meta.about = presentation.Description
	}
	if meta.about == "" {
		meta.about = row.Hint
	}
	return meta, true
}

// finishCategory keeps advanced controls discoverable without making the common
// path a catalog of engine details. Search deliberately bypasses this fold.
func (s *sheet) finishCategory() {
	title := settingTabs[s.tab]
	shown := make([]sheetItem, 0, len(s.items))
	if title == tabMemory {
		shown = append(shown, sheetItem{memoryDoor: true, meta: settingMeta{label: "Open the Memory tab", about: "See every remembered line, who kept it, and fix, move, forget or put one back (" + placeChord(pageMemory) + ")."}})
	}
	advanced := make([]sheetItem, 0)
	catalog := make([]sheetItem, 0)
	for at, item := range s.items {
		if title == tabConnections && item.heading() && at+1 < len(s.items) && s.items[at+1].service != nil {
			shown = append(shown, item)
			continue
		}
		if title == tabConnections && (item.conn != nil || item.heading()) {
			catalog = append(catalog, item)
			continue
		}
		if item.row.Key != "" && item.row.ChatPresentation().Hidden {
			continue
		}
		if item.heading() || item.row.ChatPresentation().Advanced || item.role != nil || item.autonomy != nil || item.crewDoor {
			advanced = append(advanced, item)
		} else if !item.heading() || title == tabConnections {
			shown = append(shown, item)
		}
	}
	// Lead with the controls a developer commonly changes, not registry order.
	if title == tabTasks {
		priority := map[string]int{config.KeyTaskParallel: 0, config.KeyTaskModel: 1, config.KeyTaskRunsOn: 2, config.KeyTaskAudit: 3, config.KeyTaskSettle: 4, config.KeyTaskRepairRounds: 5}
		rank := func(item sheetItem) int {
			if n, ok := priority[item.row.Key]; ok {
				return n
			}
			return len(priority)
		}
		sort.SliceStable(shown, func(i, j int) bool { return rank(shown[i]) < rank(shown[j]) })
	}
	if len(advanced) > 0 {
		shown = append(shown, sheetItem{advancedDoor: true, meta: settingMeta{label: "Advanced", about: "Less common controls. Search finds these even while collapsed."}})
		if s.advanced[title] {
			shown = append(shown, advanced...)
		}
	}
	s.items = append(shown, catalog...)
	s.cursor = s.clampCursor(s.cursor)
}

// firstSentence is the registry hint cut to one line. A hint is written as
// prose for a sheet with room; a panel row has one line and takes the sentence
// that carries the meaning.
func firstSentence(hint string) string {
	hint = strings.TrimSpace(hint)
	if at := strings.IndexByte(hint, '.'); at > 0 {
		return hint[:at+1]
	}
	return hint
}

// sheetRows is how many list rows the panel wants at most. It is a ceiling and
// not a promise: the panel is fullscreen, so what it actually draws is whatever
// the terminal has after the head and the foot.
const sheetRows = 16

// sheetItem is one line of the list: a row, or — while a search is on — the
// faint tab heading a group of them sits under.
type sheetItem struct {
	advancedDoor bool
	memoryDoor   bool
	head         string
	row          config.Setting
	meta         settingMeta
	// conn is set on the rows of the Connections tab, which are accounts rather
	// than registry rows (connectcaps.go). It hangs here so that the cursor
	// walk, the scroll, the pointer and the hover need to know nothing about
	// them: an item is an item, and only what DRAWS it and what ANSWERS it ask
	// which kind this one is.
	conn *connRow
	// service is one connected model service on Providers. It draws through
	// the settings row grammar while its value remains in model_sources.
	service *modelServiceRow
	// role is set on the rows of the roles section, on exactly those terms.
	role *roleRow
	// autonomy is set on the rows that say what this project does with a
	// question while nobody is there (settingsautonomy.go), on the same terms:
	// they are kept by the engine rather than by the registry, and they draw
	// through this page's own row grammar.
	autonomy *autonomyRow
	// crewDoor is set on the Providers tab's one `seats` row, which stands where
	// the crew's three seat rows would and opens the crew panel (crewpanel.go);
	// crewValue is what it says about the crew beside its name.
	crewDoor  bool
	crewValue string
	// read is set on a row of the Spending tab that is a RECEIPT and not a
	// setting — `today`, and the two rails this build has but does not keep a
	// registry row for (settingspend.go). It hangs here for [sheetItem.conn]'s
	// reason: an item is an item, and only what draws it and what the cursor
	// does with it ask which kind this one is.
	read *railReading
	// dev is set on the rows of the Devices tab, which reuse [deviceCard] and
	// add one door to `/pair` rather than reading the settings registry
	// (settings_devices.go).
	dev *deviceSheetRow
	// hitAt and hitLen say where the search landed on this row's own label —
	// an offset and a length into the sheet's hit span, the bytes the query
	// matched, which the row draws carried in bold ([overlayLinesHit]). Both
	// are zero outside a search, and a row whose match lives in a field that
	// is not its label carries nothing either: the emphasis goes exactly
	// where the word landed and nowhere else.
	hitAt, hitLen int
}

func (i sheetItem) heading() bool { return i.head != "" }

// restful reports whether the CURSOR MAY STOP HERE. A heading is a label, and a
// reading is a fact — neither is a thing `enter` could do anything to — so the
// walk steps over both, which is the whole of what makes `today` "not
// selectable" (DESIGN.md, the Spending tab's first rule).
func (i sheetItem) restful() bool { return i.head == "" && i.read == nil }

// sheet is the panel's whole state. The zero value is closed and costs the
// frame nothing.
type sheet struct {
	taskComputers    bool
	taskComputerRows []session.TaskComputer
	advanced         map[string]bool
	tab              int
	// host is the machine the session runs on over --host, "" otherwise.
	host string
	// teamDefaultsWrite says the teams seam can change that machine's `teams.`
	// rows ([TeamsSeam.ApplyDefault]). False over --host against an engine
	// without the door, and the Teams tab stays read-only.
	teamDefaultsWrite bool
	// farTeams is that machine's five defaults, once the seam has answered.
	// Nil until then, and nil on a local launch.
	farTeams *teamstore.Defaults
	// hostNote is the settings sentence already written into the transcript
	// for this visit. The same words are not written again when the tab
	// moves between two tabs that share a disk.
	hostNote string

	registry *config.Settings
	// profileDir is retained only for live explanations derived from several
	// rows. The registry remains the writer and reader of every individual row.
	profileDir string
	// conns is the door onto the accounts, for the Connections tab. It is the
	// surface's own door (app.conns) and not a second one: two readings of "is
	// this connected" is how a tab and a panel disagree about somebody's mail.
	conns     Connections
	modelRows func() []connect.Status
	sources   modelsource.Set
	// force is what the wire will do with the `lane` row, asked of the surface
	// that owns the four states where no machine may be named at all — a hosted
	// window, routing `off`, no model, a model served direct (lanes.go's
	// [app.laneForceNow]).
	//
	// IT IS A DOOR AND NOT A SNAPSHOT, unlike the two fields under it. The answer
	// moves inside this panel — a pin written on the row two lines up changes it
	// in the same keystroke — so a value copied when the panel opened would be
	// the tail describing the pin before the one a person had just set.
	force func() laneForce
	// liveModel is this conversation's LIVE model, asked of the surface rather
	// than copied, for the switcher's active-connection row
	// (connectionSwitcherRow). IT IS A DOOR FOR THE SAME REASON `force` IS: a
	// snapshot taken here would name the model the conversation had when the
	// panel opened, and the switcher is exactly the row whose answer changes
	// from underneath a panel — a move made from the tab itself, or the one
	// waiting out a working turn ([app.deferredModelServiceModel]).
	liveModel func() string

	// conn is what that tab remembers between builds (connectcaps.go).
	conn connTab
	// cellsUnavailable, approvals, dev and now serve the Devices tab, which
	// hosts a [deviceCard] over the surface's own [Approvals] door and clock
	// (settings_devices.go).
	cellsUnavailable string
	storageCode      string
	storageState     string
	storageSampled   bool
	storageRequest   bool
	storageReceipt   string
	approvals        Approvals
	dev              *deviceCard
	now              func() time.Time
	rows             []config.Setting
	// matchFields is the field list the search hands the fuzzy matcher one row
	// at a time, reused rather than rebuilt: a rebuild runs per keystroke over
	// every row, and a fresh slice per row is the one allocation it does not
	// need.
	matchFields []string
	// hitTerms and hitSpan are the search's scratch over one row — the terms'
	// answers, rewritten per row — and itemSpan is the span a whole search is
	// drawn from: every kept row's label hits appended back to back, with the
	// row's item carrying its own offset and length into it. One buffer per
	// keystroke, not per row, for [matchFields]' reason.
	hitTerms []fuzzy.TermHit
	hitSpan  []int
	itemSpan []int
	// defaults is every row's reading on a profile nobody has touched, so a row
	// that differs from it can be marked. See [settingDefaults].
	defaults map[string]string
	// routing is the routing row in force ([app.routing]), taken when the panel
	// opens for the same reason [sheet.sessionModel] is — a panel that re-read
	// the disk on every frame would be a list that moved while somebody looked
	// at it — and REWRITTEN the moment this panel is the thing that changed it
	// (lanes.go's [app.routingRowChanged]). The row lands on the next message,
	// so the sentence explaining the `lane` row under it may not go on
	// describing the word that was there a keystroke ago.
	routing string
	// sessionModel is the model this conversation is on — the FLOOR of every
	// role's ladder ([roles.Resolve]), and therefore what a role row resolves to
	// when nothing above it is set. It is taken once, when the panel opens: the
	// rows below it are about settings, and a value that changed under a person
	// reading them would be a list that moved while they looked at it.
	sessionModel string

	// autonomy is what this project does with a question of each shape while
	// nobody is there (settingsautonomy.go). It is the conversation's own
	// reading, taken on the way up and refreshed after every write, and it is
	// nil until that first answer lands.
	autonomy map[session.AskKind]session.Policy

	// autonomyDoor says this conversation HAS somewhere to keep question rules.
	//
	// IT IS A DIFFERENT QUESTION FROM `autonomy == nil` AND THE TWO WERE ONE
	// FIELD ONCE, which is the bug this exists to prevent: nil meant both "no
	// project to keep rules in" and "the rules have not come back yet", so a page
	// opened in the instant before the first answer landed drew no rows — and a
	// page that drew them anyway would have had to invent values. Whether the
	// door exists is a type assertion on the agent, which is local and free; what
	// it SAYS is a call to another process. So the rows are decided by this and
	// the words by the map above, and a row whose value has not arrived draws an
	// empty right-hand column rather than a guess.
	autonomyDoor bool

	// items is the current list — one tab's rows, or every tab's matches under
	// their headings while a search is on. cursor indexes it and skips headings.
	items  []sheetItem
	cursor int
	top    int

	// query is the type-to-search box. It filters across ALL tabs; the tab bar
	// follows the first match so that leaving the search leaves you where the
	// thing you found lives.
	query editor

	// edit is the text submenu and sel the select submenu. At most one is open,
	// and while one is, it owns the keyboard.
	edit   *sheetEdit
	sel    *sheetSelect
	choice *sheetChoice

	// today is the Spending tab's first row: what the day has cost, against what
	// it is allowed. It is TAKEN ONCE, when the panel opens (settingspend.go's
	// [app.readDayCost]), for the reason [sheet.sessionModel] is taken once — the
	// rows below it are about settings, and a figure that moved under a person
	// reading them would be a list that changed while they looked at it. Nil is
	// a day nothing has counted, and the row is then absent.
	today *railReading

	// msg is the last refusal, in the registry's own words.
	msg      string
	savedKey string // Set only after a setting write succeeds.
}

// sheetEdit is the one-line text submenu.
type sheetEdit struct {
	pending bool // A remote write keeps the draft until its acknowledgement.
	key     string
	label   string
	secret  bool
	box     editor
}

// sheetEditNote is what the panel says ABOUT the box a value is being typed
// into — the line above it, where the one thing the box cannot say goes.
//
// IT SAYS WHAT THE ROW TAKES AS WELL AS WHICH ROW IT IS, because the box itself
// asks the wrong question. Opening an empty money limit leaves the composer's
// own resting sentence — `say what you want done` — in the place a dollar
// amount is typed, which invites prose into a field that refuses it and tells
// nobody what it wants instead. The sentence is [config.Setting.Accepts], the
// row's own writer read forwards, so the invitation and the refusal cannot
// drift apart.
//
// A PLAIN TEXT ROW HAS NOTHING TO ADD. Its answer is the word "text", which is
// not a fact about the row — a row with an off word ("text, or blank for none")
// is, and so is every kind that names a shape.
func sheetEditNote(label string, row config.Setting) string {
	if row.Kind == config.SettingText && row.EmptyLabel == "" {
		return label
	}
	accepts := row.Accepts()
	// Only optional counts with the registry's no-limit reading can make this
	// promise; other blank values may restore a default or have another meaning.
	if row.Kind == config.SettingCount && row.EmptyLabel == config.NoLimitWord {
		accepts += " · blank for no limit"
	}
	if accepts == "" {
		return label
	}
	return label + " · " + accepts
}

// sheetSelect is a model slot being answered: which registry row is being
// written, what it is called on the panel, and THE PICKER ITSELF — the same
// [picker] /model opens, not a copy of it.
//
// It was a list of id strings with a substring filter over it, which is to say
// a second, worse picker: no ranking, and rows that said nothing about the
// models they named. A person choosing which model does the careful work is
// asking the same three questions they ask in /model — how much does it hold,
// what does it cost, is it any good — and the answer is one component with two
// entry points.
type sheetSelect struct {
	key   string
	label string
	// role is set when the picker was opened from a role row. The key is still
	// the registry row that gets written — every pin lives in "pinned roles" —
	// and this says WHICH PAIR inside it the chosen model belongs to.
	role roles.Role
	// keep is the QUESTION THIS ROW ASKS of a model (models.go's [modelFilter]),
	// chosen from the key by [filterFor]. It is held rather than applied and
	// forgotten because it is the row's own meaning: "looking" is not a slot
	// that happens to have been opened over a shorter list, it is a slot that
	// only models which can see may answer.
	keep modelFilter
	pick picker
}

// filterFor is the WHOLE map from a settings row to the question its picker
// asks, and it is deliberately one function: a second slot with a modality of
// its own is one case here, and a slot nobody thought about gets the general
// chat law rather than the whole catalog.
//
// THE FIVE MEDIA SLOTS ARE THE REASON THIS IS A MAP AND NOT AN IF. Every one of
// them was answered with [chatModel], which is not "a list that was too wide" —
// it is the exact complement of the right list, so "drawing" offered a picker in
// which no row could draw. The slot words are [config.ModelSlots]'s own
// (modelslots.go's mediaSlotWords), and the predicates are models.go's; a sixth
// modality is one line in each place and no new list anywhere.
func filterFor(key string) modelFilter {
	switch key {
	case config.KeyVisionModel:
		return inspectsImages
	case config.ModelSettingKey("image"):
		return drawsImages
	case config.ModelSettingKey("speech"):
		return speaksAloud
	case config.ModelSettingKey("music"):
		return composesMusic
	case config.ModelSettingKey("video"):
		return filmsVideo
	case config.ModelSettingKey("voice"):
		return hearsSpeech
	}
	return chatModel
}

// choice is the id under the cursor. It answers a STRING and not a [Model]
// because that is what the registry writer takes: a slot row holds an id.
func (s *sheetSelect) choice() (string, bool) {
	model, ok := s.pick.choice()
	return model.ID, ok
}

// ── opening, and the registry behind it ─────────────────────────────────────

// pristineProfile is a profile directory that does not exist, and is never
// created. [config] answers a missing config.json with an empty map, so a
// registry built over it reads every row's built-in default — which is exactly
// the comparison the changed-mark needs, without this package having to know
// what any default IS or where the file lives.
var pristineProfile = filepath.Join(os.TempDir(), "codeaf-settings-defaults-do-not-create")

// settingDefaults is every row as a profile nobody has touched reads it.
func settingDefaults() map[string]string {
	registry := config.NewSettings(config.SettingsOptions{ProfileDir: pristineProfile})
	rows := registry.Rows()
	out := make(map[string]string, len(rows))
	for _, row := range rows {
		out[row.Key] = row.Value()
	}
	return out
}

// registry is the settings this panel edits: the one the door handed over, or
// one built here over the profile directory it named.
//
// The two live seams it wires are the two this surface can honestly answer. The
// conversation model is the model in the status line, and setting it is the
// same road /model takes ([app.switchModel]) — one door, one effect. The five
// capability slots do not come through here at all: they are written down in
// the profile by the registry itself and read back by the use-time resolver
// (docs/MULTIMODAL.md Decision 5), which is what makes their writes ACCEPTED
// rather than refused. What is left is the ROLE slots, answered somewhere this
// process cannot reach, and they say so ([app.slotRefusal]).
func (a *app) registry() *config.Settings {
	if a.settings != nil {
		return a.settings
	}
	a.settings = config.NewSettings(config.SettingsOptions{
		ProfileDir: a.profileDir,
		ModelValue: func(slot string) string {
			if slot == talkSlot {
				return a.model
			}
			return ""
		},
		SetModel: func(slot, slug string) error {
			if slot != talkSlot {
				return a.slotRefusal()
			}
			a.switchModel(slug, 0)
			return nil
		},
		// THE TWO MONEY RECEIPTS: what the day has cost, and what this
		// conversation has. They are seams and not reads this package makes,
		// because a receipt is derived from a LIVE reading and internal/config
		// has no way to ask a running surface what it has spent.
		SpentTodayUSD:       a.spentTodayUSD,
		SpentThisSessionUSD: a.spentThisSessionUSD,
		// A key written through the row — from the first-run screen or from the
		// sheet — reaches the running session here, in the same breath as the
		// file (firstrun.go's [app.handAPIKey]). It is the one row whose write
		// has a live half on this surface.
		Applied: func(key string) {
			a.touch()
			if key == config.KeyAPIKey {
				a.handAPIKey()
			}
		},
	})
	return a.settings
}

// talkSlot is the model slot this surface is: the conversation.
const talkSlot = "talk"

// slotRefusal is what a slot this surface cannot write answers, and THE ONLY
// SLOTS LEFT IN IT ARE THE ROLES.
//
// The five media slots used to land here, and the refusal they got was the
// wrong sentence about the wrong thing: "that model is chosen where its session
// is opened" sent a person looking for a door that did not exist, and the
// version that named an environment variable was true only because the row
// itself was dead. Since Decision 5 they are not refused at all — a pick writes
// the slot key straight into the profile ([config.Settings]'s own model row) and
// the use-time resolver reads it on the very next picture.
//
// What remains is a ROLE bound in the roles table and resolved nowhere on this
// surface: planning, verification, naming. Those genuinely belong to the session
// that opens them, and the old sentence is the true one for them.
func (a *app) slotRefusal() error {
	return fmt.Errorf("that model is chosen where its session is opened")
}

// openSettings is /settings and ctrl+,, and it is THE ROUTER'S DOOR like every
// other way into a place (pages.go's [app.showPage]).
func (a *app) openSettings() { a.showPage(pageSettings) }

// raiseSettings builds the panel. It is [placeSettings]'s `open` and nothing
// else calls it, which is what makes the router the one road in.
func (a *app) raiseSettings() {
	// The day's own figure, read once for the whole of this visit (see
	// [app.spentTodayUSD]).
	a.readDayCost()
	// AND THIS CONVERSATION'S, off the same ledger and on the same beat, so the
	// `this one` receipt is as fresh as the day above it and says the same
	// number the status line's money segment does (settingspend.go's
	// [app.spentThisSessionUSD], issue #269). It is a tail read
	// ([session.UsageCache]) and it happens once per visit, never on a draw.
	a.readTreeSpend()
	write := false
	if a.hosted() && a.teamsDisk.door.present() && a.teamsDisk.door.ApplyDefault != nil && a.teamsDisk.door.Defaults != nil {
		write = true
	}
	a.sheet = sheet{
		taskComputers:     a.taskComputersAvailable(),
		taskComputerRows:  a.taskComputerRows,
		host:              a.host,
		teamDefaultsWrite: write,
		registry:          a.registry(),
		profileDir:        a.profileDir,
		// AND WHAT THIS PROJECT DOES WITH A QUESTION WHILE NOBODY IS THERE. The
		// rows are the engine's rather than the registry's (settingsautonomy.go),
		// and a page that asked the engine per frame would be paying for an
		// answer that changes only when somebody changes it — so this is the
		// conversation-wide reading taken on the way up and refreshed after every
		// write ([app.readAutonomy]), not a door asked here. Opening a page is on
		// the update loop, where a surface may not wait on a network.
		autonomy:         a.autonomyRules,
		autonomyDoor:     a.hasAutonomyDoor(),
		conns:            a.conns,
		cellsUnavailable: a.cellsUnavailable,
		approvals:        a.approvals,
		now:              a.now,
		modelRows:        a.modelConnectionRows,
		liveModel:        a.conversationModel,
		sources:          a.sources,
		force:            a.laneForceNow,
		defaults:         settingDefaults(),
		sessionModel:     a.model,
		routing:          a.routing,
		today:            a.todayReading(),
	}
	a.sheet.storageCode, a.sheet.storageState = a.storageRead.code, a.storageRead.state
	a.sheet.rows = a.sheet.registry.Rows()
	a.sheet.build()
	// WHOSE ROWS, SAID FOR THE TAB ON SHOW. Over --host the note is
	// [settingsHostNote]: this machine on every tab but Teams, and the far
	// machine on Teams when the seam can write it. It is said after the sheet
	// exists, because the sentence is a reading of that sheet. Closing the
	// panel would take the working rows away; opening it silently would let
	// somebody turn a gate off and watch it stay on (host.go).
	a.saySettingsHost()
	a.touch()
}

// saySettingsHost writes the hosted settings sentence when it is not the one
// already in the transcript. A local launch says nothing. Moving between two
// tabs that share a disk says nothing again.
func (a *app) saySettingsHost() {
	if !a.hosted() {
		return
	}
	onTeams := a.sheet.tab >= 0 && a.sheet.tab < len(settingTabs) && settingTabs[a.sheet.tab] == tabTeams
	word := settingsHostNote(onTeams, a.host, a.sheet.teamDefaultsWrite, a.sheet.farTeams != nil)
	if word == a.sheet.hostNote {
		return
	}
	a.sheet.hostNote = word
	a.note(word)
}

// closeSettings is the DOOR out of the panel, and it goes through the router.
func (a *app) closeSettings() {
	if a.at(pageSettings) {
		a.leavePlace()
	}
}

// dropSettings is [placeSettings]'s `close`. Nothing but the router calls it.
func (a *app) dropSettings() {
	a.sheet = sheet{}
	a.letGoOffHome()
	a.touch()
}

// standDownFullscreen closes every page that takes the frame at every width, so
// that the one about to open is alone in believing it owns it.
//
// THE LAW IS THAT THEY ARE MUTUALLY EXCLUSIVE: the seven places (pages.go) and
// the rewind timeline (rewindsheet.go) each take the frame WHOLE — keyboard and
// pointer with it — and view.go's [app.frame] can only draw one, so a second one
// opened underneath would take the keys of a page nobody can see. Every open
// path calls this FIRST and none of them tests for the others itself, because
// four pages each remembering to close three others is twelve places for the
// rule to be forgotten in, and the day one is is the day a person stacks home
// over the task page and finds esc goes to the wrong screen.
//
// IT USED TO NAME SEVEN PAGES AND ASK EACH ONE'S `open` FLAG. There is one flag
// now — [app.page] — so the places close through the router in one line, and
// what is left to name here is the one fullscreen page that is not a place.
//
// The phone tier's status deck and tool detail are deliberately not here: they
// take the frame only at [tierPhone] and are dismissed by their own keys, and a
// panel opened over one of them is a panel a person asked for while it was up.
func (a *app) standDownFullscreen() { a.showPage(pageNone) }

// standDownRest is every fullscreen page that is NOT one of the places, closed
// on the way into one. It is called by [app.showPage] rather than the other way
// round, which is what keeps the two out of a loop.
//
// THE REWIND TIMELINE IS ONE OF THEM, and it is not a place on purpose: it
// is a thing you do to THIS conversation rather than a room in the machine, and
// putting it in the tab bar would put a knife in the cutlery drawer (pages.go).
// It goes RESTORING the draft it is holding, because the sentence it stashed on
// the way in belongs to the person and not to the page that took it.
//
// A BACKGROUND JOB'S PAGE IS THE OTHER, and it is not a place for the same
// reason: it is one job this conversation started, reached from that
// conversation's own column, and a job that ends with the conversation would be
// a tab standing over nothing (jobpage.go). It holds no draft, so it simply
// closes.
func (a *app) standDownRest() {
	if a.rewSheet.open {
		a.closeRewindSheet(true)
	}
	a.closeJobPage()
	// AND A ROW'S PAGE STILL ON ITS WAY, which would open under the place
	// (worktab.go's [app.withdrawRailPlan]).
	a.withdrawRailPlan()
}

func (s *sheet) searching() bool { return strings.TrimSpace(s.query.String()) != "" }

// build rebuilds the item list from the tab and the query.
//
// With no query it is one tab's rows in registry order. With one it is every
// tab's matches, each group under its own faint heading, and THE TAB FOLLOWS
// THE FIRST MATCH: a person who typed three letters and found the thing has
// already been told which tab it lives on, so backing the search out leaves
// them there instead of back where they started.
// appendModelConnections keeps provider management available beside its API key
// after the category move, using the same actions as the connection picker.
func (s *sheet) appendModelConnections() {
	if s.sources.Empty() {
		return
	}
	// THE EMPTY PROFILE KEEPS THE DOOR AND DRAWS NOTHING ELSE: no services
	// head, no connection row, no switcher (the emptiness test pins the
	// absence of the section), because a row that could do nothing is
	// decoration. The add row is an action, not decoration — a profile with
	// no custom connection yet is the one that needs the door — so it stands
	// alone when no service row stands beside it (customAddRow).
	// THE EMPTY PROFILE KEEPS THE DOOR AND DRAWS NOTHING ELSE: no
	// providers head, no default row, no connection rows — a row
	// that could do nothing is decoration, and the add row stands
	// alone when no service row stands beside it (the emptiness law).
	services := modelServiceRows(s.profileDir, s.sources)
	if len(services) > 0 {
		s.items = append(s.items, sheetItem{head: "providers"})
		// THE DEFAULT PROVIDER LEADS: openrouter answers by default
		// and is the row a person reads first.
		if defaultRow := defaultServiceRow(s.profileDir, s.sources); defaultRow != nil {
			s.items = append(s.items, sheetItem{service: defaultRow})
		}
		for _, service := range services {
			s.items = append(s.items, sheetItem{service: service})
		}
		// THE SWITCHER RIDES BETWEEN THE CONNECTIONS AND THE DOOR:
		// the add row is last, because the list reads as the
		// providers you have, and the door to add another closes it.
		if switcher := s.connectionSwitcherRow(); switcher != nil {
			s.items = append(s.items, sheetItem{service: switcher})
		}
	}
	s.items = append(s.items, sheetItem{service: customAddRow()})
}

func (s *sheet) build() {
	s.items = s.items[:0]
	// THE SEARCH'S SPAN STARTS EMPTY WITH THE LIST: every kept row's label
	// hits are appended here as the build walks its rows, and the offsets the
	// items carry are offsets into THIS build's span — one buffer, one
	// keystroke, no per-row allocation.
	s.itemSpan = s.itemSpan[:0]
	// THE QUERY IS READ AS TYPED, and the matcher's smart case is the case law
	// here: a word with no uppercase in it matches anywhere, a word with any
	// uppercase in it has to be found as typed. The old search folded the
	// query and left the words it searched folded too, so an uppercase word
	// matched nothing at all.
	query := strings.TrimSpace(s.query.String())
	terms := fuzzy.Terms(query)
	// THE CONNECTIONS TAB BUILDS ITS OWN ROWS, from the engine rather than from
	// the registry (connectcaps.go). It is one branch and no second list: what
	// it appends is [sheetItem]s, so everything downstream of here — the cursor,
	// the window, the pointer, the hover — is the code that was already there.
	if s.onConnections() && query == "" {
		for _, row := range s.tabRows() {
			meta, _ := s.metaFor(row)
			s.items = append(s.items, sheetItem{row: row, meta: meta})
			if row.Key == config.KeyAPIKey {
				s.appendModelConnections()
			}
		}
		s.buildConnections()
		s.finishCategory()
		return
	}
	if query == "" {
		if s.onDevices() {
			s.buildDevices()
			return
		}
		// THE SPENDING TAB LAYS ITSELF OUT, because three of its rows are not
		// registry rows at all and the order of the rest is a reading of how
		// often a person worries about each one rather than of registry order
		// (settingspend.go).
		if settingTabs[s.tab] == tabSpending {
			s.items = append(s.items, s.spendingItems()...)
			s.finishCategory()
			s.cursor = s.clampCursor(s.cursor)
			return
		}
		door := false
		routingHeadDone := false
		for _, row := range s.tabRows() {
			// THE THREE SEATS ARE ONE ROW HERE, standing where the first of them
			// would ([sheet.crewDoorItem]).
			if crewSeatKey(row.Key) {
				if !door {
					s.items = append(s.items, s.crewDoorItem(nil))
					door = true
				}
				continue
			}
			meta, _ := s.metaFor(row)
			// THE ROUTING SECTION IS NAMED WHERE IT STARTS. host, routing and
			// speed guard are three answers to one question — where a request
			// goes — and they read as a block only when something says so.
			if !routingHeadDone && (row.Key == config.KeyRouting ||
				row.Key == config.LaneSettingKey(talkSlot) || row.Key == config.KeyLaneGuard) {
				s.items = append(s.items, sheetItem{head: "routing"})
				routingHeadDone = true
			}
			s.items = append(s.items, sheetItem{row: row, meta: meta})
			if row.Key == config.KeyAPIKey {
				s.appendModelConnections()
			}

			// THE ROLES SECTION HANGS OFF THE ROW IT WRITES. Every pin those rows
			// set lands in "pinned roles" and nowhere else, so it is drawn
			// directly under it: a person reading one is reading the other, and a
			// section further down the tab would be a second place to look for one
			// answer.
			if row.Key == config.KeyModelRoles {
				s.items = append(s.items, s.roleItems(nil)...)
			}
			// AND THE AUTONOMY ROWS HANG OFF THE LAST OF THE THREE ROWS THEY
			// STAND BESIDE. `ask before running` says what happens when the model
			// wants to run something; these say what happens to every OTHER kind
			// of question when nobody answers it, which is the same question
			// asked one step wider (settingsautonomy.go).
			if row.Key == config.KeyConsentTimeout {
				s.items = append(s.items, s.autonomyItems(nil)...)
			}
		}
		s.finishCategory()
		s.cursor = s.clampCursor(s.cursor)
		return
	}
	first := -1
	type resultGroup struct{ start, end, tab, score int }
	groups := []resultGroup{}
	for tab, title := range settingTabs {
		start := len(s.items)
		best := 0
		// THE ROWS A TAB KEEPS ARE RANKED BY HOW WELL THEY ANSWERED, best first
		// and stable within equal scores on the registry's own order — so a
		// search reads as an answer key rather than as the panel reordered. The
		// tabs keep their own order and their own headings: the ranking is
		// within a tab, never across them.
		matched := make([]settingHit, 0, len(s.rows)/len(settingTabs)+1)
		for _, row := range s.rows {
			meta, ok := s.metaFor(row)
			if !ok || meta.tab != title || crewSeatKey(row.Key) {
				continue
			}
			// THE SWITCH FOR REACHING OTHER COMPUTERS IS ABSENT WHEN THEY CANNOT BE
			// REACHED, in a search as on the tab (settings_devices.go).
			if row.Key == config.KeyRemoteControl && s.devicesUnavailable() != "" {
				continue
			}
			score, hit, at, n := s.settingMatch(row, meta, title, terms)
			if !hit {
				continue
			}
			best = max(best, score)
			matched = append(matched, settingHit{row: row, meta: meta, score: score, hitAt: at, hitLen: n})
		}
		sort.SliceStable(matched, func(a, b int) bool { return matched[a].score > matched[b].score })
		for _, one := range matched {
			if len(s.items) == start {
				s.items = append(s.items, sheetItem{head: title})
			}
			s.items = append(s.items, sheetItem{row: s.taskComputerSetting(one.row), meta: one.meta, hitAt: one.hitAt, hitLen: one.hitLen})
		}
		// A ROLE IS FOUND BY ITS OWN NAME, or by the line that says what it does.
		// Somebody searching for "planner" is not searching for a registry key —
		// the word is not in one — so the section answers the search itself, under
		// the tab it lives on.
		if title == tabProviders {
			// THE SEATS ROW ANSWERS FOR THE THREE IT STANDS FOR: a search for
			// "checker", "pin" or "cap" finds the one door to all of them.
			if door := s.crewDoorItem(terms); door.crewDoor {
				if len(s.items) == start {
					s.items = append(s.items, sheetItem{head: title})
				}
				s.items = append(s.items, door)
			}
			if matched := s.roleItems(terms); len(matched) > 0 {
				if len(s.items) == start {
					s.items = append(s.items, sheetItem{head: title})
				}
				s.items = append(s.items, matched...)
			}
		}
		// AND THE AUTONOMY ROWS ANSWER A SEARCH THEMSELVES, for the roles
		// section's reason: nobody looking for these types `consent timeout`.
		// They search for "away", or "decide", or "autonomy" — words that are on
		// the heading and in the value rather than in a registry key.
		if title == tabSafety {
			if matched := s.autonomyItems(terms); len(matched) > 0 {
				if len(s.items) == start {
					s.items = append(s.items, sheetItem{head: title})
				}
				s.items = append(s.items, matched[1:]...)
			}
		}
		if title == tabConnections {
			s.buildConnections()
		}
		if title == tabDevices {
			best = max(best, s.appendDevicesSearch(terms))
		}
		if len(s.items) > start {
			groups = append(groups, resultGroup{start, len(s.items), tab, best})
		}
		if len(s.items) > start && first < 0 {
			first, s.tab = start+1, tab
		}
	}
	// Put the category with the strongest answer first, keeping its rows together.
	// A weak match in General must not bury an exact match in Permissions.
	if len(groups) > 0 {
		sort.SliceStable(groups, func(i, j int) bool { return groups[i].score > groups[j].score })
		ordered := make([]sheetItem, 0, len(s.items))
		for _, group := range groups {
			ordered = append(ordered, s.items[group.start:group.end]...)
		}
		s.items = ordered
		s.tab = groups[0].tab
		first = 0
	}
	// Clamped rather than taken, because the first item of a group is a heading
	// and the second one can be a heading too: a search that matched only roles
	// opens on the tab's name, the section's name, and then a row.
	if first >= 0 {
		s.cursor = s.clampCursor(first)
	} else {
		s.cursor = 0
	}
	s.top = 0
}

// metaFor adds the one explanation whose answer comes from several rows. The
// sheet rebuilds after every write, so the selected search row follows keys and
// pins immediately while ordinary frame rendering stays read-only.
func (s *sheet) metaFor(row config.Setting) (settingMeta, bool) {
	if row.Key == config.KeyTaskRunsOn && !s.taskComputers {
		return settingMeta{}, false
	}
	meta, ok := settingMetaFor(row)
	if ok && row.Key == config.KeySearchProvider {
		meta.about = config.SearchProviderHintAt(s.profileDir)
	}
	// AND THE `lane` ROW IS EXPLAINED BY THE ROUTING IN FORCE, because `auto` is
	// a different promise under `simple` than under the row codeaf ships with —
	// the same one door the picker's own `auto` row reads (palette.go's
	// [laneAutoSaid]), so the panel and the list cannot say different things
	// about one routing.
	if ok && row.Key == config.LaneSettingKey(talkSlot) {
		meta.about = laneAutoSaid(s.routing).about
	}
	return meta, ok
}

// tabRows is this tab's rows in READING order: the keys [modelsSection] leads
// with, then everything else the registry has for the tab in its own order.
//
// A row named in the section order and absent from this tab is skipped, and a row
// on this tab that nobody named is still emitted — the two halves of "keep every
// existing row reachable". The lead list is short and the loop is over one tab's
// rows, so this costs nothing worth measuring on a panel rebuild.
func (s *sheet) tabRows() []config.Setting {
	title := settingTabs[s.tab]
	mine := make([]config.Setting, 0, len(s.rows))
	for _, row := range s.rows {
		if meta, ok := s.metaFor(row); ok && meta.tab == title {
			mine = append(mine, s.taskComputerSetting(row))
		}
	}
	led := map[string]bool{}
	ordered := make([]config.Setting, 0, len(mine))
	for _, key := range modelsSection {
		for _, row := range mine {
			if row.Key == key {
				ordered = append(ordered, row)
				led[key] = true
			}
		}
	}
	for _, row := range mine {
		if !led[row.Key] {
			ordered = append(ordered, row)
		}
	}
	return ordered
}

// settingHit is one registry row beside how well it answered the search, so
// the two can be sorted together — the score higher-better, the order the
// registry's own, kept by the stable sort when two rows answer equally.
type settingHit struct {
	row   config.Setting
	meta  settingMeta
	score int
	// hitAt and hitLen are where the search landed on the row's label: an
	// offset and a length into the sheet's item span, carried to the item the
	// row becomes so the row draws its own matched bytes in bold
	// ([sheetItem.hitAt]).
	hitAt, hitLen int
}

// matchHits is the search's answer over one row's fields: the score
// [fuzzy.ScoreFields] gives, and where the query landed on the row's OWN
// LABEL — field 0 of the fields it answers in, by the convention of every
// list this sheet searches (a registry row's label, a role's name, a
// question kind) — appended to the sheet's item span and carried back as an
// offset and length for the row's item. A term that won another field
// contributes nothing to the label's span: the emphasis goes exactly where
// the word landed and nowhere else, so "yolo" lights nothing on a row it
// found through its value.
func (s *sheet) matchHits(fields []string, terms []fuzzy.Term) (score int, matched bool, hitAt, hitLen int) {
	score, matched = fuzzy.ScoreFieldsHits(fields, terms, &s.hitTerms, &s.hitSpan)
	if !matched {
		return score, false, 0, 0
	}
	at := len(s.itemSpan)
	s.itemSpan = hitUnion(s.hitTerms, 0, s.itemSpan)
	return score, true, at, len(s.itemSpan) - at
}

// settingMatch is the search over one registry row: the score the fuzzy
// matcher (internal/fuzzy) answers over the five fields a settings row
// answers in — the label as shown, the registry key, the one-line
// description, the VALUE the row currently holds, and the tab's name — and
// where the terms landed on the label it is drawn with.
//
// THE KEY IS IN IT DELIBERATELY — a person who knows the registry knows
// "spendRail" and should not have to guess what it is called in the product's
// words. THE VALUE IS IN IT FOR THE OTHER PERSON — the one who knows what
// the panel does and not what it is called: "yolo" finds the row it names, "on"
// and "auto" find every row carrying them, and a search reads the panel the
// way a person who uses it does. THE TAB NAME IS IN IT because "safety" is
// the word half this sheet's rows answer to and no row carries it.
//
// The fields are scored per term, the best field winning each term, so a
// word that lands in the key and a word that lands in the value both count
// toward the row. The slice is the sheet's own reusable buffer: a rebuild
// scores every row, and a fresh slice per row is the one allocation it does
// not need.
func (s *sheet) settingMatch(row config.Setting, meta settingMeta, tab string, terms []fuzzy.Term) (int, bool, int, int) {
	if len(terms) == 0 {
		return 0, true, 0, 0
	}
	if len(s.matchFields) < 5 {
		s.matchFields = make([]string, 5)
	}
	fields := s.matchFields[:5]
	fields[0] = meta.label
	fields[1] = row.Key
	fields[2] = meta.about
	fields[3] = rowText(row)
	fields[4] = tab
	presentation := row.ChatPresentation()
	fields = append(fields, presentation.Aliases...)
	fields = append(fields, s.settingValueWord(row))
	if old, ok := settingUI[row.Key]; ok {
		fields = append(fields, old.label, old.tab)
	}
	return s.matchHits(fields, terms)
}

// itemHit is where the search landed on one row's own label: the matched
// bytes, for the row to carry in bold. Nothing outside a search, and a row
// whose match lives in a field it does not draw carries nothing either.
func (s *sheet) itemHit(item sheetItem) []int {
	if item.hitLen <= 0 || item.hitAt+item.hitLen > len(s.itemSpan) {
		return nil
	}
	return s.itemSpan[item.hitAt : item.hitAt+item.hitLen]
}

// clampCursor keeps the cursor on a row and never on a heading.
func (s *sheet) clampCursor(at int) int {
	if len(s.items) == 0 {
		return 0
	}
	if at < 0 {
		at = 0
	}
	if at >= len(s.items) {
		at = len(s.items) - 1
	}
	if s.items[at].restful() {
		return at
	}
	for i := at; i < len(s.items); i++ {
		if s.items[i].restful() {
			return i
		}
	}
	for i := at; i >= 0; i-- {
		if s.items[i].restful() {
			return i
		}
	}
	return at
}

// move walks the list by rows, stepping over the headings rather than landing
// on them: a heading is a label, and a cursor on a label is a cursor on nothing
// enter could do.
func (s *sheet) move(delta int) {
	if len(s.items) == 0 {
		return
	}
	step := 1
	if delta < 0 {
		step = -1
	}
	at := s.cursor
	for n := 0; n < abs(delta); n++ {
		next := at
		for {
			next += step
			if next < 0 || next >= len(s.items) {
				next = at
				break
			}
			if s.items[next].restful() {
				break
			}
		}
		at = next
	}
	s.cursor = at
	s.syncDeviceCursor()
}

func abs(n int) int {
	if n < 0 {
		return -n
	}
	return n
}

// current is the row under the cursor.
func (s *sheet) current() (sheetItem, bool) {
	if s.cursor < 0 || s.cursor >= len(s.items) || !s.items[s.cursor].restful() {
		return sheetItem{}, false
	}
	return s.items[s.cursor], true
}

// changed reports whether this row differs from a untouched profile's reading.
//
// Two kinds are skipped and the reason is the same for both: their reading
// comes from a LIVE SEAM rather than from the file — the model slots answer
// from the running session, the divider from the surface's own preference — so
// the pristine registry, which has no seams, would report every one of them as
// changed. A mark that is on for rows nobody touched is not a mark.
func (s *sheet) changed(item sheetItem) bool {
	switch item.row.Kind {
	case config.SettingModel, config.SettingPercent:
		return false
	}
	value := item.row.Value()
	raw, far := s.farTeamValue(item.row.Key)
	if far {
		value = raw
	}
	// A row whose blank default follows the connected providers reads
	// differently on this profile than on the untouched one, so it is changed
	// only when the profile holds a value of its own.
	if !far && config.FollowsProviders(item.row.Key) {
		return config.WrittenAt(s.profileDir, item.row.Key)
	}
	was, known := s.defaults[item.row.Key]
	return known && was != value
}

// ── the roles ───────────────────────────────────────────────────────────────

// THE ROLES SECTION: one row per auxiliary call codeaf makes on its own, and
// which model is answering it today.
//
// The four class rows above it are the setting; this is the READING of them. Before
// the section existed, "small work" and "careful work" were two model ids with
// no way of finding out what actually ran on them — the roles are declared
// across the binary from init functions (internal/roles' open registry), so
// nothing on screen could name them — and the only way to pin one was to type
// `planner:openai/gpt-5` into a text box from memory.
//
// IT IS A VIEW OF ONE REGISTRY ROW AND NOT A SECOND KNOB. Every pin these rows
// write lands in `models.roles`, the "pinned roles" row they sit under, parsed
// and re-serialized rather than appended — so the section and that row cannot
// disagree about what is pinned, and a role pinned by hand in the text box
// shows here as pinned.

// rolesHead is what the section is called on the panel. Lowercase, because the
// Capitalized words on this sheet are tab names and this is not one.
const rolesHead = "roles"

// roleRow is one registered role as the panel holds it, hung off [sheetItem]
// exactly as an account is (connectcaps.go): the cursor walk, the scroll, the
// pointer and the hover need to know nothing about it.
type roleRow struct {
	role roles.Role
	tier roles.Tier
	// tierLabel is the tier in the panel's words ([sheet.tierWord]), resolved
	// HERE and not while drawing: it costs a registry read, and a row that took
	// one per frame would be paying for a word that only changes when the sheet
	// is rebuilt anyway.
	tierLabel string
	// model is what the ladder resolves to right now, and pin is rung one of it
	// alone — the row says WHICH MODEL and, separately, whether that answer was
	// chosen for this role or inherited from its tier.
	model string
	pin   string
}

// roleItems is the section: one item per registered role, GROUPED UNDER ITS
// CLASS in [roles.Tiers] order, each carrying what it resolves to as the panel
// currently reads the settings. A query keeps only the roles it matches, and a
// class with nothing left in it contributes no heading.
//
// THE GROUPING IS THE POINT. A flat alphabetical list put `auditor` beside
// `compaction` and `designer` beside `guardian`, which is four unrelated bills in
// a row — and the four rows directly above this section are exactly the four
// classes those roles are answering under. Grouped, the section reads as the
// answer to the question the tier rows ask: this is what "careful work" bought
// you. Inside a class the order is the registry's own sorted one, because it is a
// map filled from init functions and a list that reshuffled per launch is a list
// nobody trusts.
func (s *sheet) roleItems(terms []fuzzy.Term) []sheetItem {
	source := s.rolesSource()
	var items []sheetItem
	for _, tier := range roles.Tiers {
		started := false
		for _, role := range roles.Registered() {
			if got, ok := roles.TierOf(role); !ok || got != tier {
				continue
			}
			row := &roleRow{role: role, tier: tier, tierLabel: s.tierWord(tier)}
			row.pin, _ = roles.Pinned(source, role)
			// Where the search landed on this row, for the item to carry: nothing
			// when no query is on ([sheet.matchHits]).
			var hitAt, hitLen int
			// A ROLE WITH NO MODEL ANYWHERE IS STILL A ROW. Resolve refuses when
			// the ladder runs out — no pin, no tier, no session model — and the
			// honest drawing of that is the role's name with nothing beside it,
			// not a role the panel pretends is not there.
			//
			// It resolves through [roles.ResolveCall] and prints the call, so a
			// class carrying a level says so: the row a person reads is
			// `kimi-k3:low`, which is the notation the model picker and /status
			// already spell an effort in.
			if call, err := roles.ResolveCall(source, role, s.sessionModel); err == nil {
				row.model = call.String()
			}
			if len(terms) > 0 {
				_, ok, at, n := s.roleMatch(row, terms)
				if !ok {
					continue
				}
				hitAt, hitLen = at, n
			}
			if !started {
				items = append(items, sheetItem{head: rolesHead + " · " + row.tierLabel})
				started = true
			}
			items = append(items, sheetItem{
				role:   row,
				meta:   settingMeta{tab: tabProviders, label: roleDisplayWord(role), about: s.roleAbout(row)},
				hitAt:  hitAt,
				hitLen: hitLen,
			})
		}
	}
	return items
}

// roleMatch is the search over a role row: its name, the line that says what
// it does, and the model answering it — the fuzzy matcher (internal/fuzzy)
// over the fields a role row actually has, scored per term by whichever
// field carries the word best — and where the terms landed on the name the
// row is drawn with. A role found by its description or its model carries
// nothing on its name: the emphasis goes where the word landed.
//
// THE DESCRIPTION IS IN IT DELIBERATELY. Nobody looking for the model that reads
// their images searches for "vision"; they search for "image", and the sentence
// under the row is where that word is written.
func (s *sheet) roleMatch(row *roleRow, terms []fuzzy.Term) (int, bool, int, int) {
	if len(terms) == 0 {
		return 0, true, 0, 0
	}
	if len(s.matchFields) < 3 {
		s.matchFields = make([]string, 5)
	}
	fields := s.matchFields[:3]
	fields[0] = roleDisplayWord(row.role)
	fields[1] = roles.Describe(row.role)
	fields[2] = row.model
	return s.matchHits(fields, terms)
}

// rolesSource is [roles.Source] over THE PANEL'S OWN READING of the registry —
// the four class rows and the pins in "pinned roles".
//
// The door builds one of these at boot (cmd/codeaf's v3RolesSource) and that is
// the one a running session's calls go through. This one exists because they
// answer different questions: the session's is what is running now, and a
// settings panel showing that while somebody edits the row above it would be
// showing the wrong half of its own screen.
func (s *sheet) rolesSource() roles.Source {
	values := map[string]string{}
	if s.registry == nil {
		return func(string) (string, bool) { return "", false }
	}
	// EVERY TIER, DERIVED. It reads [roles.Tiers] through [tierSettingKey] rather
	// than listing the rows again, so a class added to that package appears in
	// this reading without anybody remembering this function exists.
	for _, tier := range roles.Tiers {
		if row, ok := s.registry.Row(tierSettingKey(tier)); ok {
			values[roles.TierKey(tier)] = rowText(row)
		}
	}
	if row, ok := s.registry.Row(config.KeyModelRoles); ok {
		// A ROW MID-EDIT IS A ROW WITH NO PINS IN IT, not an error on the foot
		// line: the registry refuses a malformed value at the write, so the only
		// way one is read back here is a hand-edited config file, and the useful
		// thing to draw then is every role following its tier.
		if pins, err := config.ParseModelRoles(rowText(row)); err == nil {
			for role, model := range pins {
				values[roles.PinKey(roles.Role(role))] = model
			}
		}
	}
	return func(key string) (string, bool) {
		value, ok := values[key]
		return value, ok
	}
}

// tierWord is a tier in the panel's own words, READ OFF THE ROW THAT SETS IT
// rather than spelled again here: a role says "careful work" because that is
// what the row a person changes to move it is called, and the two cannot drift.
func (s *sheet) tierWord(tier roles.Tier) string {
	key := tierSettingKey(tier)
	if s.registry != nil {
		if row, ok := s.registry.Row(key); ok {
			if meta, found := settingMetaFor(row); found {
				return meta.label
			}
		}
	}
	return string(tier)
}

// roleAbout is the one line under a selected role row: where its answer came
// from, and the key that changes it. It is the section's whole help — the keys
// line says the same two words, and a person who stopped on a row is the one
// person who wants the sentence.
func (s *sheet) roleAbout(row *roleRow) string {
	// THE ROLE'S OWN LINE COMES FIRST, because "what is this" is the question and
	// "where did its model come from" is the follow-up. Before the descriptions
	// landed (internal/roles' Describe), the only thing this line could say about
	// `auditor` was which row above it to change — which is help for somebody who
	// already knew what an auditor was.
	said := roles.Describe(row.role)
	if said != "" {
		said += " · "
	}
	// A CREW SEAT IS NOT A ROW ABOVE ANY MORE: the three seats are the one
	// `seats` row, so a role riding one names the seat and the panel it is
	// set on rather than pointing up at a row that is not there.
	class := row.tierLabel + " above"
	if crewSeatKey(tierSettingKey(row.tier)) {
		class = "the " + row.tierLabel + " seat (/crew)"
	}
	if row.pin != "" {
		return said + "pinned, so it ignores " + class + ". del clears the pin."
	}
	return said + "follows " + class + ". enter pins it to a model of its own."
}

// crewSeatKey says whether a registry row is one of the crew's three seats.
func crewSeatKey(key string) bool {
	for _, seat := range crewroute.Seats {
		if key == config.CrewSeatKey(seat) {
			return true
		}
	}
	return false
}

// crewDoorWords are what the `seats` row is found by in a search: its name,
// the panel it opens, and the words for what that panel holds.
var crewDoorWords = []string{"seats", "crew", "worker planner checker pin", "allowed models providers daily cap"}

// crewDoorItem is the `seats` row: the crew's three seat rows as one, whose
// enter opens the crew panel. Its value is the crew in the fewest words — how
// many seats are pinned, which models are allowed, how many of the connected
// providers are on, the cap — read here, on a
// build, and never on a draw. With terms it is the row only if they match it,
// and otherwise an item that is not a door.
func (s *sheet) crewDoorItem(terms []fuzzy.Term) sheetItem {
	var hitAt, hitLen int
	if len(terms) > 0 {
		_, ok, at, n := s.matchHits(crewDoorWords, terms)
		if !ok {
			return sheetItem{}
		}
		hitAt, hitLen = at, n
	}
	seats := "auto"
	if n := len(config.CrewPinsAt(s.profileDir)); n > 0 {
		seats = "auto · " + strconv.Itoa(n) + " pinned"
	}
	value := seats + " · models " + config.CrewAllowedAt(s.profileDir).String()
	if providers := config.CrewProvidersAt(s.profileDir); len(providers) > 0 {
		on := 0
		for _, provider := range providers {
			if provider.On {
				on++
			}
		}
		value += " · " + strconv.Itoa(on) + " of " + strconv.Itoa(len(providers)) + " providers"
	}
	value += " · per task " + config.CrewTaskMoney(config.CrewTaskCapAt(s.profileDir))
	if capUSD := config.CrewCapAt(s.profileDir); capUSD > 0 {
		value += " · " + crewDailyCapWord + " " + crewroute.Money(capUSD)
	}
	return sheetItem{
		crewDoor: true, crewValue: value, hitAt: hitAt, hitLen: hitLen,
		meta: settingMeta{tab: tabProviders, label: "seats",
			about: "the worker, planner and checker, the models they may be picked from, the providers they may route through, and the per-task and daily caps · enter opens /crew"},
	}
}

// roleFilter is the question a role's picker asks. Two registered roles are not
// conversations at all — the one that looks at images and the one that draws
// them — and offering either the chat list is offering the exact complement of
// the models that could answer it ([filterFor] makes this argument for the
// media slot rows, over the same predicates).
func roleFilter(role roles.Role) modelFilter {
	switch role {
	case roles.RoleVision:
		return inspectsImages
	case roles.RoleImageGen:
		return drawsImages
	}
	return chatModel
}

// roleDisplayWord keeps the checking seat in /crew's words on the row, in
// search and in the picker. Its stored role identifier must keep its bytes.
func roleDisplayWord(role roles.Role) string {
	if role == roles.RoleAuditor {
		return string(crewroute.Checker)
	}
	return string(role)
}

// roleRowLines is one role: its name, the tier it answers under, and the model
// that answers it. It is [sheet.rowLines]'s shape and the row every list
// draws — the same two-line law at [tierPhone], the same band, the same
// hover — with the search's emphasis carried on the name ([overlayLinesHit]).
func (s *sheet) roleRowLines(row *roleRow, hit []int, selected, hovered bool, width int, pal palette) []string {
	// THE CLASS IS THE HEADING THIS ROW SITS UNDER, so it is not repeated on the
	// row. It used to lead the value — "careful work · some/model" on every one of
	// ten rows — which spent the widest column on a word the section already said
	// once, and left the id it was there to show being the first thing [fit] cut.
	//
	// THE EMPTINESS LAW. A role with no model resolved says nothing beside its
	// name; there is no id to print, and printing the class's own blank label
	// would be the panel answering "which model" with a setting.
	value := row.model
	if row.pin != "" {
		if value != "" {
			value += "  "
		}
		value += "pinned"
	}
	return overlayLinesHit(roleDisplayWord(row.role), value, hit, selected, false, hovered, width, pal)
}

// applyRolePin writes one role's pin back into the row that holds them all.
//
// IT PARSES, EDITS AND RE-SERIALIZES rather than appending, because the row is a
// SET: a role already pinned from the text box would otherwise be named twice,
// which the registry refuses in the same breath it would have taken the change.
// An empty model clears the pin, which is what del on the row does.
func (a *app) applyRolePin(row config.Setting, role roles.Role, model string) {
	pins, err := config.ParseModelRoles(rowText(row))
	if err != nil {
		// The row is not readable as pairs, so it was hand-edited into something
		// this panel cannot safely rewrite. It says so rather than dropping
		// somebody's line on the way past.
		a.sheet.msg = err.Error()
		return
	}
	// AND A PIN THIS BUILD NO LONGER ACTS ON IS SAID OUT LOUD to the person who
	// is about to lose it. The row already DRAWS only the live pins
	// (config.LivePinsAt) and this write will not put the dead one back, so
	// without the line the row would quietly get shorter under their hands. It
	// reads the raw stored text, which is the only place the dead word still is.
	if note := config.RetiredPinNote(config.ModelRolesAt(a.profileDir)); note != "" {
		a.sheet.msg = note
	}
	if model = strings.TrimSpace(model); model == "" {
		delete(pins, string(role))
	} else {
		pins[string(role)] = model
	}
	meta, _ := settingMetaFor(row)
	a.applySetting(sheetItem{row: row, meta: meta}, formatModelRoles(pins))
}

// unpinRole is del on a pinned role row. It is the one thing a role row can do
// that enter cannot: enter opens the catalog, and no row in a catalog means
// "no model".
func (a *app) unpinRole() {
	s := &a.sheet
	item, ok := s.current()
	if !ok || item.role == nil || item.role.pin == "" {
		return
	}
	row, found := s.registry.Row(config.KeyModelRoles)
	if !found {
		return
	}
	s.msg = ""
	a.applyRolePin(row, item.role.role, "")
}

// rowText is a row's value with its empty label taken back off — the reading
// [app.activate] gives a text row before it opens a box on it, which is the one
// place a label like "none" must not be mistaken for a value.
func rowText(row config.Setting) string {
	value := row.Value()
	if value == row.EmptyLabel {
		return ""
	}
	return value
}

// formatModelRoles writes the pins back as the row's own `role:model` pairs,
// SORTED, because a map has no order and a row that reshuffled itself every
// time it was saved is a row nobody can read a diff of.
func formatModelRoles(pins map[string]string) string {
	names := make([]string, 0, len(pins))
	for name := range pins {
		names = append(names, name)
	}
	sort.Strings(names)
	out := make([]string, 0, len(names))
	for _, name := range names {
		out = append(out, name+":"+pins[name])
	}
	return strings.Join(out, ", ")
}

// ── the keyboard ────────────────────────────────────────────────────────────

// sheetKey routes one keypress while the panel is up. It reports whether it
// took the key; only ctrl+c is read before it (input.go), because leaving is
// never modal.
// It hands back a COMMAND as well, for the one row on this sheet whose answer
// leaves the process: a service on the Connections tab that is not connected
// yet starts the same browser trip /connect starts, and a sign-in is a thing
// that reaches the network (connectcaps.go).
func (a *app) sheetKey(msg tea.KeyPressMsg) (cmd tea.Cmd, took bool) {
	a.sheet.savedKey = ""
	defer func() {
		if bind := a.takeSpendRailBindCmd(); bind != nil {
			cmd = tea.Batch(cmd, bind)
		}
		if devCmd := a.ensureSheetDevices(); devCmd != nil {
			cmd = tea.Batch(cmd, devCmd)
		}
	}()
	if !a.at(pageSettings) {
		return nil, false
	}
	s := &a.sheet
	defer a.touch()
	if s.dev != nil && s.dev.confirming() {
		cmd, _ := s.dev.key(a, msg.String())
		return cmd, true
	}
	// THE THREE BOXES THAT TAKE THE WHOLE KEYBOARD ARE READ BEFORE THE ROUTER AND
	// ARE NOT HERE. They are [placeSettings.owns], because a layer inside a place
	// that has claimed every key outranks even the six classes — and the router
	// reads them in that order for every place at once (place_settings.go).
	if cmd, took := (placeSettings{}).owns(a, msg); took {
		return cmd, true
	}
	// AND THE CARET'S OWN CHORDS BEFORE THE PANEL'S KEYS (editkeys.go). `home`
	// and `end` walk this sheet's LIST rather than the search box's caret, which
	// is why they are not in that vocabulary and are read below with the rest of
	// the walk — but the word jumps and `ctrl+a` mean nothing else here, and a
	// search box a person cannot move a word in is a box that is worse to type
	// in than the one on the screen behind it.
	if editorMotion(&s.query, msg.String()) {
		return nil, true
	}
	// AND ctrl+z TAKES BACK WHAT WAS TYPED, in every box on this surface and not
	// only in the message one (editundo.go).
	if editorUndo(&s.query, msg.String()) {
		s.build()
		a.saySettingsHost()
		return nil, true
	}
	if editorWordKill(&s.query, msg.String()) {
		s.build()
		a.saySettingsHost()
		return nil, true
	}

	switch msg.String() {
	case "esc":
		// A settings-started browser flow is this page's outstanding layer;
		// closing the sheet first would leave its callback listener alive.
		if a.cancelBrowserSignIns() {
			return nil, true
		}
		// esc backs out one layer at a time: the search first, then whatever the
		// tab on show has standing open — a confirmation, an expanded service —
		// and the panel after all of it. A key that closed the whole sheet from
		// inside a search would throw away the only thing on screen the person
		// typed, and one that closed it over an open account would take the page
		// away instead of the thing they were looking at.
		if s.searching() {
			s.query.reset()
			s.build()
			a.saySettingsHost()
			return nil, true
		}
		if a.connEsc() {
			return nil, true
		}
		a.closeSettings()
		return nil, true

	// ← AND → MOVE THIS PANEL'S OWN SECTIONS, and `tab` no longer does. `tab` is
	// the way to the NEXT PLACE now (pages.go), and a key that meant "next
	// section" on one place and "next place" on the other six would be the exact
	// per-place grammar the router exists to end. The two arrows were always the
	// other half of this binding and they keep it.
	case "left":
		s.tabBy(-1)
	case "right":
		s.tabBy(1)

	case "up", "ctrl+p":
		s.move(-1)
	case "down", "ctrl+n":
		s.move(1)
	case "pgup":
		s.move(-sheetRows)
	case "pgdown":
		s.move(sheetRows)
	case "home":
		s.cursor = s.clampCursor(0)
		s.syncDeviceCursor()
	case "end":
		s.cursor = s.clampCursor(len(s.items) - 1)
		s.syncDeviceCursor()

	case "enter":
		return a.activate(), true
	case "r", "n", "w", "t", "a":
		key := msg.String()
		if s.onDevices() && !s.searching() && s.devicesUnavailable() == "" {
			if s.dev != nil && s.dev.loaded {
				s.syncDeviceCursor()
				if key == "a" {
					cmd, _ := s.dev.key(a, key)
					return cmd, true
				}
				if item, ok := s.current(); ok && item.dev != nil && !item.dev.add && !item.dev.storage && !item.dev.unavailable {
					cmd, _ := s.dev.key(a, key)
					return cmd, true
				}
			}
			return nil, true
		}
		s.query.insert(key)
		s.build()
	case " ", "space":
		// A SPACE WHILE A SEARCH IS TYPED IS A WORD IN THE QUERY and not a
		// press on whatever row the cursor happens to share the screen with.
		// The search owns the panel while it holds anything at all, and space
		// was the one letter it refused: every other printable key reached the
		// box, so a phrase like "shell command" could not be typed, and the
		// space instead ACTIVATED THE ROW UNDER THE CURSOR mid-search — a
		// setting flipped by a word's separator. Out of a search the key keeps
		// activating rows exactly as it always has, because there it is the
		// panel's own gesture and not the box's.
		if s.searching() {
			s.query.insert(" ")
			s.build()
			return nil, true
		}
		return a.activate(), true
	case "ctrl+r":
		// The add and switcher rows are doors, not connections; a reconnect
		// is asked of a connected service's own row and of nothing else here.
		if item, ok := s.current(); ok && item.service != nil && !item.service.planPause &&
			!item.service.addCustom && !item.service.switcher {
			return a.reconnectModelService(item.service.id), true
		}

	case "delete":
		// The one key on this sheet that only one kind of row answers, and it
		// takes it from nothing else: del anywhere but a pinned role row does
		// nothing at all, rather than deleting whatever was under the cursor.
		a.unpinRole()

	case "backspace":
		s.query.deleteBackward()
		s.build()
	case "ctrl+u":
		s.query.killToStart()
		s.build()
	case "ctrl+k":
		s.query.killToEnd()
		s.build()
	case "ctrl+w":
		s.query.deleteWord()
		s.build()

	default:
		// The space is left out here because the case above is the only honest
		// owner of it: mid-search it types into the query, and out of one it
		// activates the row. No other printable text reaches this branch —
		// which is how every word except space always reached the box.
		if text := msg.Key().Text; text != "" && text != " " {
			s.query.insert(text)
			s.build()
		}
	}
	a.saySettingsHost()
	return nil, true
}

// tabBy switches tabs, clamping rather than wrapping — the same rule every list
// on this surface walks by (palette.go). A search is dropped by it: the tabs
// and the search are two ways of asking the same question, and answering both
// at once would show a tab's name over rows from five of them.
func (s *sheet) tabBy(delta int) {
	if s.searching() {
		s.query.reset()
	}
	s.tab = moveCursor(s.tab, delta, len(settingTabs))
	s.cursor, s.top, s.msg = 0, 0, ""
	// A confirmation does not survive the page it was asked on, and neither does
	// a half-typed key: leaving the tab is as much a way of not answering either
	// of them as moving off the row is (connectcaps.go). What stays open is the
	// SERVICE, because coming back to a tab you left half-read and finding it
	// collapsed is the tab forgetting where you were.
	s.conn.armed, s.conn.entry = false, nil
	if s.dev != nil {
		s.dev.naming = nil
	}
	s.build()
}

// activate is enter on a row: flip it, cycle it, or open the submenu that
// answers it — and on the Connections tab, open an account, walk one of its
// answers, or start a sign-in, which is the one of them that needs a command.
func (a *app) activate() tea.Cmd {
	a.sheet.savedKey = ""
	s := &a.sheet
	item, ok := s.current()
	if !ok {
		return nil
	}
	if item.memoryDoor {
		return a.showPage(pageMemory)
	}
	if item.advancedDoor {
		if s.advanced == nil {
			s.advanced = map[string]bool{}
		}
		s.advanced[settingTabs[s.tab]] = !s.advanced[settingTabs[s.tab]]
		s.build()
		return nil
	}
	if item.dev != nil {
		if item.dev.add {
			a.closeSettings()
			return a.runPair("")
		}
		if s.searching() {
			wantID := item.dev.id
			s.query.reset()
			for at, title := range settingTabs {
				if title == tabDevices {
					s.tab = at
				}
			}
			s.build()
			for at, candidate := range s.items {
				if candidate.dev != nil && !candidate.dev.add && candidate.dev.id == wantID {
					s.cursor = at
					break
				}
			}
			s.syncDeviceCursor()
		}
		if item.dev.storage {
			return a.requestRelayStorage()
		}
		return nil
	}
	if item.conn != nil {
		// Service actions run on their category so asynchronous replies and Escape
		// use the same account lifecycle as a service reached by browsing.
		if s.searching() {
			s.query.reset()
			for at, title := range settingTabs {
				if title == tabConnections {
					s.tab = at
				}
			}
			s.build()
			for at, candidate := range s.items {
				if candidate.conn != nil && candidate.conn.service == item.conn.service {
					s.cursor = at
					break
				}
			}
		}
		return a.connAct(item.conn)
	}
	if item.crewDoor {
		// THE SEATS ROW OPENS THE CREW PANEL, and the sheet steps aside for it:
		// a place cannot draw an overlay, and esc on the panel brings this row
		// back ([app.openCrew]).
		a.openCrew()
		return nil
	}
	if item.service != nil {
		if item.service.planPause {
			a.cyclePlanPause(item.service.id)
			return nil
		}
		if item.service.addCustom {
			// THE ADD ROW MINTS: the same PrepareCustomSource and
			// ConnectService path /connect runs, never a second one
			// (startCustomAdd).
			return a.startCustomAdd(true)
		}
		if item.service.switcher {
			a.switchActiveConnection()
			return nil
		}
		// ENTER ON A CONNECTED SERVICE OFFERS ITS SUPPORTED ACTIONS.
		// The menu is the row's own choice entry — the same closed-answer box
		// a region answer uses — so the available verbs are read, walked and
		// answered by the code every other entry already runs.
		if _, isModel := modelConnectionSource(modelConnectionID(item.service.id)); isModel {
			s.conn.entry = newModelChoiceEntry(modelConnectionID(item.service.id), item.service.name, "provider action", a.modelServiceMenuChoices(item.service.id))
			s.build()
			return nil
		}
		// ENTER ON A CONNECTED SERVICE IS ITS EDIT: the id is kept, the
		// answers prefill, and a changed name is a rename whose re-prefix the
		// connect result carries (modelservices.go's reprefixRenamedModel).
		source, ok := a.modelSource(item.service.id)
		if !ok {
			return nil
		}
		return a.startModelConnect(modelConnectionStatus(source, true), true)
	}
	s.msg = ""
	// OVER --host THE TEAMS DEFAULTS ARE THAT MACHINE'S. With the seam's write
	// door they are edited there, the same keys the local tab writes. Without
	// it an edit here would change this laptop's file and no team anybody is
	// running, so the row says so instead.
	if s.host != "" && item.meta.tab == tabTeams && !s.teamDefaultsWrite {
		s.msg = s.hostTeamsLockedWord()
		return nil
	}
	if item.autonomy != nil {
		return a.autonomyRowNext(item.autonomy)
	}
	if item.role != nil {
		// A ROLE IS A MODEL CHOICE, so it opens the picker the class rows open
		// and for their reason — a row that asks "which model" and offers a blank
		// line is asking a person to be the catalog. It opens ON THE PIN and not
		// on the resolved model: the picker's mark means "this is what this row
		// holds", and a role following its tier holds nothing.
		sel := &sheetSelect{
			key: config.KeyModelRoles, label: roleDisplayWord(item.role.role),
			keep: roleFilter(item.role.role), role: item.role.role,
		}
		sel.pick.startFor(a.modelsFor(sel.keep), item.role.pin, sel.keep)
		s.sel = sel
		return nil
	}
	switch item.meta.widget {
	case widgetToggle:
		next := "on"
		cur := item.row.Value()
		if raw, ok := s.farTeamValue(item.row.Key); ok {
			cur = raw
		}
		if cur == "on" {
			next = "off"
		}
		if cmd := a.writeHostTeamDefault(item, next); cmd != nil || s.hostTeamRow(item) {
			return cmd
		}
		a.applySetting(item, next)

	case widgetCycle:
		if len(item.row.Choices) == 0 {
			return nil
		}
		choice := &sheetChoice{item: item, current: item.row.Value()}
		if item.row.Key == config.KeyTaskRunsOn {
			choice.current = config.TaskRunsOnAt(s.profileDir)
			if taskComputerName(s.taskComputerRows, choice.current) == config.TaskRunsHere {
				choice.current = ""
			}
		}
		for i, value := range item.row.Choices {
			if value == choice.current {
				choice.cursor = i
				break
			}
		}
		s.choice = choice
		if item.row.Key == config.KeyTaskRunsOn {
			return a.readTaskComputers()
		}

	case widgetLane:
		// ENTER ON THIS ROW OPENS THE MACHINES. It used to walk four words —
		// auto, pinned, pinned but borrowable, openrouter — with nothing on
		// screen saying what pinning would pin or what it would cost, which is
		// asking a person to choose an endpoint they cannot see. Now it opens
		// the same fold `→` opens in the picker, on the model in use, with the
		// cursor on the lane in force. It cycles ONLY when nothing has been
		// measured, and then auto and openrouter are honestly the only two
		// answers there are ([app.openLaneList], [app.cycleLane]).
		if !a.openLaneList() {
			a.cycleLane(item)
		}

	case widgetSelect:
		// The picker opens ON the id the row currently holds, the way /model
		// opens on the model in use: enter with nothing typed confirms rather
		// than changes. A row holding its empty label ("follows the
		// conversation") matches no id and the cursor stays at the top, which is
		// the honest reading of "this slot has not been set".
		sel := &sheetSelect{
			key: item.row.Key, label: item.meta.label,
			keep: filterFor(item.row.Key),
		}
		// The list is resolved through the SLOT'S OWN question, not through the
		// chat list narrowed afterwards ([app.modelsFor]). The predicate is
		// handed to the picker as well because that is the door every slot comes
		// through, and a second application of the same filter is a no-op.
		var models []Model
		if item.row.Key == config.KeyKnowledgeModel {
			models = a.knowledgeModelChoices()
		} else {
			models = a.modelsFor(sel.keep)
		}
		sel.pick.startFor(models, item.row.Value(), sel.keep)
		// AND THIS IS THE SAME LIST /model OPENS, machines and all. A row that
		// has a lane row behind it (lanes.go's [laneSlotForRow]) folds, shows
		// the speed column, takes the lane grammar in its filter and pins on
		// enter; a row that has none — a media slot, a role — is armed with
		// nothing and folds nothing, which is the emptiness law and not a
		// second, plainer list.
		a.armLanes(&sel.pick, laneSlotForRow(item.row.Key))
		s.sel = sel

	default:
		value := item.row.Value()
		if raw, ok := s.farTeamValue(item.row.Key); ok {
			value = raw
		}
		if value == item.row.EmptyLabel {
			// The empty label is what the row SAYS when it holds nothing
			// ("none", "follows the conversation"). Putting that word in the box
			// would offer the person a value to edit that they never set.
			value = ""
		}
		box := editor{}
		box.setText(value)
		s.edit = &sheetEdit{
			key: item.row.Key, label: sheetEditNote(item.meta.label, item.row),
			secret: item.row.Secret, box: box,
		}
	}
	return nil
}

// openLaneList is enter on the `lane` row: THE SAME PICKER the model row opens,
// already unfolded on the model you are talking to, with the cursor on the lane
// in force.
//
// One list and one gesture. The alternative was a lane-shaped list of its own
// beside a model-shaped list that already draws lanes — two components that
// would have to be kept saying the same thing about the same machines — and the
// fold is where a person has already learnt to read them.
//
// IT ANSWERS FALSE ONLY WHEN THE MODEL IS NOT ON THE LIST. A fold always has
// its two answers ([picker.unfoldAt]), so a model nobody has measured opens
// onto `auto` and `openrouter` here exactly as it does under /model; what is
// left for the walk ([app.cycleLane]) is a model the catalog does not carry,
// where there is no row to unfold at all.
func (a *app) openLaneList() bool {
	slot := laneSlotFor(a.model)
	if slot == "" {
		return false
	}
	sel := &sheetSelect{
		key: config.ModelSettingKey(talkSlot), label: "host · " + a.model,
		keep: filterFor(config.ModelSettingKey(talkSlot)),
	}
	sel.pick.startFor(a.modelsFor(sel.keep), a.model, sel.keep)
	a.armLanes(&sel.pick, slot)
	// THE FOLD HAS TO BE THE ONE THIS ROW IS ABOUT. [picker.start] leaves the
	// cursor on row zero when the model in use is not in the list at all — a
	// catalog that has not loaded, a model nobody publishes — and unfolding
	// whatever happened to sort first would be this row opening somebody else's
	// machines.
	if chosen, ok := sel.pick.choice(); !ok || chosen.ID != a.model {
		return false
	}
	// Opening walks in: the cursor lands on the lane in force ([picker.unfoldHere]).
	if !sel.pick.unfoldHere() {
		return false
	}
	a.sheet.sel = sel
	return true
}

// cycleLane is enter on the lane row: auto → pinned → pinned but borrowable →
// openrouter → auto, writing the row's own words back through the registry so
// that the panel, the picker and the `settings` tool all read one spelling
// (config's [config.LaneRowWord]).
//
// IT IS THE FALLBACK, reached only when [app.openLaneList] has no row to open —
// a model the catalog does not carry.
//
// THE PINNED RUNGS ARE SKIPPED WHEN THERE IS NO MACHINE TO NAME. On a session
// that has measured nothing there is no honest lane to pin, so the walk is auto
// ↔ openrouter and the two missing rungs are simply not there — which is the
// emptiness law applied to a gesture rather than to a number, and the same two
// answers the fold offers such a model.
func (a *app) cycleLane(item sheetItem) {
	slot := laneSlotFor(a.model)
	name, pinned := config.LanePinned(a.profileDir, slot)
	if !pinned {
		if best, ok := bestLane(laneViews(a.model, a.now())); ok {
			name = best.Name
		}
	}
	current := config.LaneAt(a.profileDir, slot)
	borrow := config.LaneBorrowAt(a.profileDir, slot)
	next := config.LaneAuto
	switch {
	case strings.EqualFold(current, config.LaneOpenRouter):
		next = config.LaneAuto
	case !pinned && name != "":
		next = "pinned: " + name
	case !pinned:
		next = config.LaneOpenRouter
	case !borrow:
		next = "pinned: " + name + ", borrow when slow"
	default:
		next = config.LaneOpenRouter
	}
	a.applySetting(item, next)
}

// applySetting writes one row and keeps whatever the registry said about it.
// gateNextSessionWord is the foot line when one of the three safety rows
// reached the disk and the gate this conversation is behind could not be rebuilt
// from it — the row is saved, and this session keeps the gate it already has.
//
// IT IS /permissions' OWN SENTENCE, SUFFIX AND ALL ([nextSessionWord]): the two
// surfaces answer the same question about the same seam, and a person who has
// read "from the next session" on one of them has read it on both. Over --host
// there is no local gate to push into at all, and the same words are the honest
// ones there for the same reason — this machine's row is read by the engine on
// the other one when it next starts.
const gateNextSessionWord = "saved" + nextSessionWord

// THE SETUP SCREENS ARE DELIBERATELY NOT ON THIS SEAM. firstrun.go writes only
// the key row, and onboarding.go's review READS `ask before running` off the
// registry without ever writing it ([setupReviewKeys]) — and both run before this
// window has a conversation to push a gate into. A push from there would be a
// seam called with nothing on the other end.
func (a *app) applySetting(item sheetItem, raw string) bool {
	a.sheet.savedKey = ""
	if item.row.Key == config.KeySpendRail && !a.railRead {
		// The panel's file write must not make the status line's first lazy
		// read claim an active limit the engine has not accepted yet.
		a.readSpendRail()
	}
	if err := item.row.Apply(raw); err != nil {
		a.sheet.msg = err.Error()
		return false
	}
	a.refreshProfileUI()
	// THE TWO LANE ROWS LAND ON THE LIVE TRANSPORT, not at the next launch.
	// They are the panel's half of what the picker does when somebody pins from
	// it (lanes.go's laneRowChanged): a settings row that a person watched
	// themselves change, and that then did nothing to the very next answer,
	// would be the panel telling them something untrue.
	//
	// AND THE THREE SAFETY ROWS LAND ON THE GATE THIS CONVERSATION IS BEHIND,
	// which is the same law said about the one row where breaking it is a SAFETY
	// CLAIM rather than a slow answer. `ask before running` is what the gate was
	// built from at launch (cmd/codeaf's v3Policy), the two rows under it are its
	// exceptions, and none of the three reached the running gate from here: a
	// person who turned the asking off in this panel watched the badge come on
	// and was then asked about every call anyway, and a person who turned it back
	// ON watched the badge go out over a gate that was still wide open. That
	// second one is the false-safety claim [app.approvalPosture] exists to
	// prevent (#322, #325), because the badge reads the profile live and the gate
	// did not. [app.applyApprovals] is the seam /permissions already drops a
	// banked rule through, and it rebuilds the policy from these same three rows.
	note := ""
	switch item.row.Key {
	case config.KeyTaskRunsOn:
		if a.task != nil {
			a.task.computerPreference = config.TaskRunsOnAt(a.profileDir)
			a.markCardStale(a.task)
		}
	case config.KeyUpdateAuto:
		// THE LIVE SESSION SEES THE ROW IT JUST CHANGED. The grace re-reads
		// this flag, so turning it off in the panel must reach the running
		// window and not only the file.
		if a.updateAuto != nil {
			a.updateAuto.Enabled = config.UpdateAutoAt(a.profileDir)
		}
		a.touch()
	case config.LaneSettingKey(talkSlot), config.LaneBorrowKey(talkSlot):
		a.laneRowChanged()
	case config.KeyLaneGuard:
		provider.SetLaneGuard(config.LaneGuardAt(a.profileDir))
	case config.KeyRouting:
		a.routingRowChanged()
	case config.KeyToolApprovalMode, config.KeyToolApprovals, config.KeyBashApprovals:
		// THE BADGE MOVES ON THE SAME KEYSTROKE AS THE GATE, AND ONLY WITH IT.
		// The reading is refreshed here rather than at the next turn end, which is
		// where [app.settle] takes it: a badge that agreed with the gate only
		// after the next answer disagrees with it for exactly as long as a person
		// sits reading the panel they just changed. And it is refreshed on the
		// branch where the push LANDED, because the badge is a claim about the
		// gate and never about the file — a rebuild that failed leaves the gate
		// this conversation is behind exactly as it was, and following the row
		// there would be the same false claim by the other road.
		//
		// A SEAM THAT COULD NOT BE TOLD IS SAID OUT LOUD AND NEVER SWALLOWED
		// (applyV3Approvals states the law from the other end): the row is on the
		// disk either way, so the next session is right, and what this panel may
		// not do is let a person walk away believing the conversation in front of
		// them has already changed. It is [app.approvalsReloaded] and
		// [nextSessionWord] — the same question and the same words /permissions
		// prints on its own receipt (permissions.go).
		if a.approvalsReloaded() {
			a.approval = a.approvalPosture()
		} else {
			note = gateNextSessionWord
		}
	case config.KeySpendRail:
		a.spendRailBindCmd = a.bindSpendRail(func(err error) {
			if err != nil {
				a.sheet.msg = "saved for the next conversation · this one still has its previous limit"
			} else {
				a.sheet.msg = ""
			}
			a.sheet.storageCode, a.sheet.storageState = a.storageRead.code, a.storageRead.state
			a.sheet.rows = a.sheet.registry.Rows()
			a.sheet.build()
		})
		if a.spendRailBindCmd != nil {
			note = "applying to this conversation…"
		}
	}
	a.sheet.msg = note
	a.sheet.savedKey = item.row.Key
	a.sheet.storageCode, a.sheet.storageState = a.storageRead.code, a.storageRead.state
	a.sheet.rows = a.sheet.registry.Rows()
	a.sheet.build()
	return true
}

// sheetEditKey drives the text submenu. enter saves, an empty box clears the
// row, esc leaves it exactly as it was.
func (a *app) sheetEditKey(msg tea.KeyPressMsg) tea.Cmd {
	a.sheet.savedKey = ""
	s := &a.sheet
	edit := s.edit
	// The word and line jumps are the surface's, said once (editkeys.go).
	if editorMotion(&edit.box, msg.String()) {
		return nil
	}
	// AND ctrl+z TAKES BACK WHAT WAS TYPED, in every box on this surface and not
	// only in the message one (editundo.go).
	if editorUndo(&edit.box, msg.String()) {
		return nil
	}
	switch msg.String() {
	case "esc":
		s.edit = nil
		s.msg = ""
	case "enter":
		if edit.pending {
			return nil
		}
		s.msg = ""
		row, ok := s.registry.Row(edit.key)
		raw := edit.box.String()
		if !ok {
			return nil
		}
		meta, _ := settingMetaFor(row)
		item := sheetItem{row: row, meta: meta}
		if cmd := a.writeHostTeamDefault(item, raw); cmd != nil || s.hostTeamRow(item) {
			return cmd
		}
		if a.applySetting(item, raw) {
			s.edit = nil
		}
	case "backspace":
		edit.box.deleteBackward()
	case "delete":
		edit.box.deleteForward()
	// Under every name they send under, as in the message box and in every
	// filterable overlay (input.go, palette.go's [listNavigate]).
	case "ctrl+u", "super+backspace":
		edit.box.killToStart()
	case "ctrl+k":
		edit.box.killToEnd()
	case "ctrl+w", "alt+backspace", "ctrl+backspace":
		edit.box.deleteWord()
	case "left", "ctrl+b":
		edit.box.left()
	case "right", "ctrl+f":
		edit.box.right()
	case "home":
		// `ctrl+a` is the same jump, read above with the rest of the surface's
		// line vocabulary (editkeys.go).
		edit.box.home()
	case "end", "ctrl+e":
		edit.box.end()
	default:
		if text := msg.Key().Text; text != "" {
			edit.box.insert(text)
		}
	}
	return nil
}

// hostTeamRow reports whether this row is a Teams default edited on the far
// machine. The local registry is not the writer then.
func (s *sheet) hostTeamRow(item sheetItem) bool {
	return s.host != "" && s.teamDefaultsWrite && item.meta.tab == tabTeams
}

// hostTeamsLockedWord is the one line an older engine gets: the tab can be
// read and cannot be changed over this connection.
func (s *sheet) hostTeamsLockedWord() string {
	if s.farTeams != nil {
		return "changing them is not available over this connection"
	}
	return "the teams on " + s.host + " inherit that machine's Settings; change them there"
}

// farTeamValue is one Teams row as the registry's Value would read it from the
// far machine's defaults. The bool is false until that read has landed, and
// false for every other row.
func (s *sheet) farTeamValue(key string) (string, bool) {
	if s.farTeams == nil {
		return "", false
	}
	d := s.farTeams
	switch key {
	case config.KeyTeamsQuestionsUp:
		if d.QuestionsUp {
			return "on", true
		}
		return "off", true
	case config.KeyTeamsWake:
		if d.Wake {
			return "on", true
		}
		return "off", true
	case config.KeyTeamsCapUSDDay:
		if d.CapUSDDay == 0 {
			return "no cap", true
		}
		return "$" + strconv.FormatFloat(d.CapUSDDay, 'f', -1, 64), true
	case config.KeyTeamsDepthLimit:
		return strconv.Itoa(d.DepthLimit), true
	case config.KeyTeamsSubSharePct:
		return strconv.Itoa(int(d.SubShare*100 + 0.5)), true
	}
	return "", false
}

// hostedTeamReading is that value as the row draws it, with the unit the
// registry would add and the provenance the team card uses for a value that
// comes from these rows ([teamstore.Origin.Words], `from Settings`).
func (s *sheet) hostedTeamReading(item sheetItem) (string, bool) {
	raw, ok := s.farTeamValue(item.row.Key)
	if !ok {
		return "", false
	}
	value := raw
	switch item.row.Key {
	case config.KeyTeamsDepthLimit:
		unit := "levels"
		if raw == "1" {
			unit = "level"
		}
		value = raw + " " + unit
	case config.KeyTeamsSubSharePct:
		value = raw + "%"
	}
	if words := (teamstore.Origin{Kind: teamstore.OriginSettings}).Words(); words != "" {
		value += " · " + words
	}
	return value, true
}

// readHostTeamDefaults asks the seam for the far machine's `teams.` rows, off
// the loop. It is nil locally and against an engine that cannot answer.
func (a *app) readHostTeamDefaults() tea.Cmd {
	if !a.hosted() {
		return nil
	}
	door := a.teamsDisk.door
	if !door.present() || door.Defaults == nil {
		return nil
	}
	read := door.Defaults
	return a.besideLine(func() func(bool) tea.Cmd {
		d, err := read()
		return func(here bool) tea.Cmd {
			if !here || !a.at(pageSettings) {
				return nil
			}
			if err != nil {
				a.sheet.msg = err.Error()
				a.touch()
				return nil
			}
			a.sheet.farTeams = &d
			a.sheet.build()
			a.saySettingsHost()
			a.touch()
			return nil
		}
	})
}

// writeHostTeamDefault sends one Teams row through the seam, off the loop.
// A nil command with [sheet.hostTeamRow] false means this row is local and
// the caller writes it the usual way.
func (a *app) writeHostTeamDefault(item sheetItem, raw string) tea.Cmd {
	a.sheet.savedKey = ""
	if !a.sheet.hostTeamRow(item) {
		return nil
	}
	if a.sheet.farTeams == nil {
		a.sheet.msg = "waiting for this machine’s AI team defaults"
		return nil
	}
	door := a.teamsDisk.door.ApplyDefault
	if door == nil {
		a.sheet.msg = a.sheet.hostTeamsLockedWord()
		return nil
	}
	key := item.row.Key
	edit := a.sheet.edit
	if edit != nil {
		edit.pending = true
	}
	return a.offLoop(func() func(bool) tea.Cmd {
		d, err := door(key, raw)
		return func(here bool) tea.Cmd {
			if !here || !a.at(pageSettings) {
				return nil
			}
			if edit != nil && a.sheet.edit == edit {
				edit.pending = false
			}
			if err != nil {
				a.sheet.msg = err.Error()
			} else {
				copied := d
				a.sheet.farTeams = &copied
				a.sheet.msg = ""
				a.sheet.savedKey = key
				// Never close a replacement editor or discard text typed while the host
				// was answering this earlier draft.
				if edit != nil && a.sheet.edit == edit && edit.box.String() == raw {
					a.sheet.edit = nil
				}
			}
			a.sheet.build()
			a.touch()
			return nil
		}
	})
}

// sheetSelectKey drives the model picker while a slot row owns it. Only the two
// keys that MEAN something different here are handled: esc leaves the row as it
// was, and enter writes the chosen id through the registry rather than switching
// the conversation. Everything else — the walk, the scroll, the filter — is
// [picker.navigate], the same code /model runs.
func (a *app) sheetSelectKey(msg tea.KeyPressMsg) {
	a.sheet.savedKey = ""
	s := &a.sheet
	sel := s.sel
	switch msg.String() {
	case "esc":
		s.sel = nil
	// ENTER CONFIRMS AND CLOSES THE MODEL LIST, as it does in the conversation,
	// so the settings row immediately shows the model that was chosen.
	case "enter":
		if sel.key == config.KeyChatModelRotation {
			a.toggleRotationModel(sel)
			return
		}
		// ENTER INSIDE AN OPEN FOLD IS A LANE AND NOT A SLOT.
		if lane, onLane := sel.pick.laneUnder(); onLane {
			a.applyLaneFromSheet(sel, lane)
			return
		}
		chosen, ok := sel.choice()
		row, found := s.registry.Row(sel.key)
		role := sel.role
		if !ok || !found {
			return
		}
		s.sel = nil
		// A role writes ONE PAIR of the row it shares with every other pin;
		// everything else writes the row whole.
		if role != "" {
			a.applyRolePin(row, role, chosen)
			return
		}
		meta, _ := settingMetaFor(row)
		a.applySetting(sheetItem{row: row, meta: meta}, chosen)
	default:
		// The fold's three keys are the LIST's and not this door's
		// ([picker.foldKey]); everything else is the walk and the filter box.
		if !sel.pick.foldKey(msg.String()) {
			sel.pick.navigate(msg)
		}
	}
}

// applyLaneFromSheet is enter on a lane row inside the panel's own copy of the
// picker: the machine, and — when the fold was opened under a model this
// conversation is not on — that model too.
//
// THE MODEL IS WRITTEN THROUGH THE ROW and not through [app.switchModel]
// directly, which is the one difference from /model's half of this gesture: in
// here the slot is a registry row, and the row's own write is what carries the
// change to the session (the registry's SetModel seam, [app.registry]). Two
// answers at once for [app.pickerKey]'s reason — a lane pinned under a model
// somebody is not talking to is a setting that takes effect the next time they
// happen to switch.
func (a *app) applyLaneFromSheet(sel *sheetSelect, lane pickRow) {
	s := &a.sheet
	chosen, ok := sel.pick.choice()
	key, role := sel.key, sel.role
	if !ok || role != "" {
		return
	}
	lanes := sel.pick.lanes
	if row, found := s.registry.Row(key); found && row.Value() != chosen.ID {
		meta, _ := settingMetaFor(row)
		a.applySetting(sheetItem{row: row, meta: meta}, chosen.ID)
	}
	a.applyLaneChoice(chosen.ID, lane, lanes)
	a.restatePicker(&sel.pick, chosen.ID)
	sel.pick.showChoice(lane)
	// THE PANEL RE-READS WHAT IT JUST WROTE. The lane row and the model row's
	// own tail are two readings of this one fact ([sheet.laneWord]), and a
	// panel that kept drawing the old word over a pin the person watched
	// themselves set would be the panel lying about it.
	s.rows = s.registry.Rows()
	s.build()
}

// ── the pointer ─────────────────────────────────────────────────────────────

// sheetHitKind is what one screen row of the panel answers to a click.
type sheetHitKind uint8

const (
	sheetHitNone sheetHitKind = iota
	sheetHitTabs
	sheetHitRow
	// sheetHitOption is one row of the select submenu; index is its position in
	// that submenu's own hits.
	sheetHitOption
	sheetHitEditActions
	sheetHitChoice
	sheetHitChoiceCancel
)

type sheetHit struct {
	category int // One-based sidebar category, zero outside its rows.
	kind     sheetHitKind
	index    int
}

// sheetPress is a click inside the panel: a tab word switches tabs, a row
// selects and answers, anything else does nothing. It hands back a command for
// the reason [app.sheetKey] does — a sign-in reaches the network.
func (a *app) sheetPress(x, y int) (cmd tea.Cmd) {
	a.sheet.savedKey = ""
	defer func() {
		if bind := a.takeSpendRailBindCmd(); bind != nil {
			cmd = tea.Batch(cmd, bind)
		}
		if devCmd := a.ensureSheetDevices(); devCmd != nil {
			cmd = tea.Batch(cmd, devCmd)
		}
	}()
	if a.sheet.conn.entry != nil || a.sheet.devTyping() {
		// A BOX BEING TYPED INTO IS NOT A LIST. Every press is swallowed and none
		// of them acts — esc is the way out, which is the way out of every box on
		// this surface (connectpanel.go's [app.connectPanelPress] says it first).
		return nil
	}
	width, height := a.size()
	_, hits, _, _ := a.sheetFrame(width, height)
	if y < 0 || y >= len(hits) {
		return nil
	}
	hit := hits[y]
	if a.sheet.choice != nil {
		switch hit.kind {
		case sheetHitChoice:
			a.sheet.choice.cursor = hit.index
			cmd = a.saveSheetChoice()
		case sheetHitChoiceCancel:
			if x < 2 || x >= 12 {
				return nil
			}
			cmd = a.choiceKey(tea.KeyPressMsg{Code: tea.KeyEscape})
		}
		a.touch()
		return cmd
	}
	if a.sheet.edit != nil {
		if hit.kind != sheetHitEditActions {
			return nil
		}
		switch sheetEditActionAt(x, width, a.sheet.edit.pending) {
		case sheetEditSaveHover:
			cmd = a.sheetEditKey(tea.KeyPressMsg{Code: tea.KeyEnter})
		case sheetEditCancelHover:
			cmd = a.sheetEditKey(tea.KeyPressMsg{Code: tea.KeyEscape})
		}
		a.touch()
		return cmd
	}
	if a.sheet.sel != nil && hit.kind != sheetHitOption {
		return nil
	}
	if a.sheetSidebar(width, height) && x < settingsSidebarWidth {
		if hit.category > 0 && a.sheet.sel == nil && a.sheet.edit == nil {
			a.sheet.tabBy(hit.category - 1 - a.sheet.tab)
			a.saySettingsHost()
			a.touch()
		}
		return nil
	}
	switch hit.kind {
	case sheetHitTabs:
		if tab, ok := tabAtColumn(x, width, a.sheet.tab); ok {
			if a.sheet.searching() {
				a.sheet.query.reset()
			}
			a.sheet.tab = tab
			a.sheet.cursor, a.sheet.top, a.sheet.msg = 0, 0, ""
			a.sheet.conn.armed, a.sheet.conn.entry = false, nil
			if a.sheet.dev != nil {
				a.sheet.dev.naming = nil
			}
			a.sheet.build()
			a.saySettingsHost()
			a.touch()
		}
	case sheetHitRow:
		// A click selects, and a click on the row already selected answers it.
		// One press cannot do both: a toggle that flipped the moment a pointer
		// touched it would change a setting the person was only reading — and on
		// the Connections tab it would be an account disconnected by a pointer
		// that was passing through.
		if a.sheet.cursor != hit.index {
			a.sheet.cursor = hit.index
			a.sheet.syncDeviceCursor()
			a.touch()
			return nil
		}
		cmd := a.activate()
		a.touch()
		return cmd

	case sheetHitOption:
		if a.sheet.sel == nil {
			return nil
		}
		if a.sheet.sel.pick.cursor != hit.index {
			a.sheet.sel.pick.cursor = hit.index
			a.touch()
			return nil
		}
		a.sheetSelectKey(tea.KeyPressMsg{Code: tea.KeyEnter})
		a.touch()
	}
	return nil
}

// sheetHover records which row the pointer is over, repainting only when the
// answer changed (hover.go's rule, applied to the panel).
func (a *app) sheetHover(y int) { a.sheetHoverAt(settingsSidebarWidth, y) }

func (a *app) sheetHoverAt(x, y int) {
	width, height := a.size()
	_, hits, _, _ := a.sheetFrame(width, height)
	next := hoverAt{}
	if a.sheet.choice != nil {
		if y >= 0 && y < len(hits) && hits[y].kind == sheetHitChoice {
			next = hoverAt{kind: hoverSheet, index: hits[y].index}
		}
		if y >= 0 && y < len(hits) && hits[y].kind == sheetHitChoiceCancel && x >= 2 && x < 12 {
			next = hoverAt{kind: hoverSheet, index: sheetChoiceCancelHover}
		}
		if next != a.hot {
			a.hot = next
			a.touch()
		}
		return
	}
	if a.sheet.edit != nil {
		if y >= 0 && y < len(hits) && hits[y].kind == sheetHitEditActions {
			action := sheetEditActionAt(x, width, a.sheet.edit.pending)
			if action != 0 && !(action == sheetEditSaveHover && a.sheet.edit.pending) {
				next = hoverAt{kind: hoverSheet, index: action}
			}
		}
		if next != a.hot {
			a.hot = next
			a.touch()
		}
		return
	}
	if a.sheetSidebar(width, height) && x < settingsSidebarWidth && y >= 0 && y < len(hits) && hits[y].category > 0 {
		next = hoverAt{kind: hoverSheet, index: -1 - hits[y].category}
	}
	if (!a.sheetSidebar(width, height) || x >= settingsSidebarWidth) && y >= 0 && y < len(hits) && hits[y].kind == sheetHitRow {
		next = hoverAt{kind: hoverSheet, index: hits[y].index}
	}
	if next == a.hot {
		return
	}
	a.hot = next
	a.touch()
}

// ── the frame ───────────────────────────────────────────────────────────────

// sheetFrame is the whole screen while the panel is open: exactly height rows,
// what each of them answers to the pointer, and where the caret sits.
//
// It is ONE function for the reason [app.chrome] is: the frame draws these rows
// and the pointer resolves against them, and two answers to "where is the tab
// bar" is how a click lands on the wrong tab.
func (a *app) sheetFrame(width, height int) ([]string, []sheetHit, int, int) {
	lines, hits, caretX, caretY := placeFrame(a, width, height,
		func(width, room int) []placeRow { return (placeSettings{}).body(a, width, room) })
	return lines, placeHitsOf(hits, sheetHit{}), caretX, caretY
}

func rule(width int) string {
	if width < 1 {
		return ""
	}
	return strings.Repeat("─", width)
}

// tabSpan is where one tab's CHIP sits on the bar, so the render and the click
// agree about it. It covers the chip's padding as well as its word: the cell
// beside "Context" is part of Context, because a one-cell miss between two words
// is a miss people make and a bar that answered it with nothing would be a bar
// that has to be aimed at.
type tabSpan struct{ from, to int }

const (
	// tabGap is what is left between two chips once each carries its own air.
	tabGap = 1
	// tabPad is that air, one cell each side — the same chip the task strip
	// wears (taskstrip.go), because the two rows are the same object in two
	// places and a person should not have to learn it twice.
	tabPad     = " "
	tabPadCols = 2
	// tabLead is the bar's left margin, which every other line of this panel
	// keeps as well.
	tabLead = 1
)

// tabChipCols is one chip's cells: its word and the air each side of it.
//
// THE WORD IS MEASURED IN CELLS. It was `len(title)`, a count of bytes, while
// everything that reads this number — [tabWindow]'s fit, [tabSpans]'s
// arithmetic, the band [sheetTabBar] paints — is laid out in terminal columns.
// The two agree only while every tab title is ASCII: give one a wide rune and
// the strip hides the wrong number of chips and a click lands on its
// neighbour; give one a combining accent and it does the same in the other
// direction. [ansi.StringWidth] is the one measure this surface uses for how
// much room a string takes.
func tabChipCols(title string) int { return ansi.StringWidth(title) + tabPadCols }

// tabWindow is WHICH CHIPS THE STRIP SHOWS at this width, and it is the answer
// to a bar that used to stop telling a person where they were standing.
//
// THE BUG IT FIXES. The strip was built from index 0 and, on overflow, cut with
// a left-anchored fit — so at eighty columns, standing on Providers or
// Connections, the accent was on a chip that had been cut off the end and NO
// TAB WAS INKED ANYWHERE. Two of nine tabs, the two that hold every third-party
// account, were also unreachable by eye: nobody discovers a tab they have never
// seen.
//
// SCROLLING, NOT COLLAPSING, AND HERE IS WHY. The nav solves the same squeeze
// by folding words into `more ▾` in a stated order until only the word you are
// standing in is left (topnav.go's width ladder), and that is right
// THERE because its words are rooms — each one is a door you reach by name, the
// bar is a list of the ones worth naming, and a room with something new in it
// earns its cells over a room with nothing. These nine are not a list of doors;
// they are one ordered strip that `←` and `→` walk a step at a time. Drop the
// middle of it and the two keys start jumping between words that are not
// neighbours, which is the surface lying about its own geometry. So the strip
// SCROLLS: the cursor's chip is always drawn, its neighbours are drawn while
// they fit, and each cut end wears a [glyphMore] saying there is more that way.
//
// It anchors left while the cursor is near the start and right while it is near
// the end, so the common case — Session, or Connections — looks exactly like a
// strip that fits, and only the middle of the walk carries two marks.
func tabWindow(width, active int) (int, int) {
	n := len(settingTabs)
	if n == 0 {
		return 0, 0
	}
	if active < 0 || active >= n {
		active = 0
	}
	mark := ansi.StringWidth(glyphMore)
	// The cells one window costs: the lead margin, every chip in it, a gap
	// between each pair, and a mark plus its own gap at each cut end.
	cost := func(lo, hi int) int {
		total := tabLead
		for i := lo; i < hi; i++ {
			if i > lo {
				total += tabGap
			}
			total += tabChipCols(settingTabs[i])
		}
		if lo > 0 {
			total += mark + tabGap
		}
		if hi < n {
			total += tabGap + mark
		}
		return total
	}
	if cost(0, n) <= width {
		return 0, n
	}
	// Anchored left: as many chips from the first as fit. Anchored right: as
	// many back from the last. Either is taken whole when the cursor is inside
	// it, which is what keeps the two ends of the walk looking untouched.
	hi := 1
	for hi < n && cost(0, hi+1) <= width {
		hi++
	}
	if active < hi {
		return 0, hi
	}
	lo := n - 1
	for lo > 0 && cost(lo-1, n) <= width {
		lo--
	}
	if active >= lo {
		return lo, n
	}
	// And in the middle, the cursor's own chip with whatever fits either side of
	// it — right first, so a walk rightwards shows where it is going.
	lo, hi = active, active+1
	for {
		grew := false
		if hi < n && cost(lo, hi+1) <= width {
			hi, grew = hi+1, true
		}
		if lo > 0 && cost(lo-1, hi) <= width {
			lo, grew = lo-1, true
		}
		if !grew {
			return lo, hi
		}
	}
}

// tabSpans is where each chip landed, so the draw and the click agree. A chip
// the window left out gets a zero span, which no column can be inside — a press
// on a tab that is not drawn lands on nothing, which is this surface's rule that
// nothing acts on something a person cannot see.
func tabSpans(width, active int) []tabSpan {
	spans := make([]tabSpan, len(settingTabs))
	lo, hi := tabWindow(width, active)
	at := tabLead
	if lo > 0 {
		at += ansi.StringWidth(glyphMore) + tabGap
	}
	for i := lo; i < hi; i++ {
		if i > lo {
			at += tabGap
		}
		cols := tabChipCols(settingTabs[i])
		spans[i] = tabSpan{from: at, to: at + cols}
		at += cols
	}
	return spans
}

func tabAtColumn(x, width, active int) (int, bool) {
	for i, span := range tabSpans(width, active) {
		if span.to > span.from && x >= span.from && x < span.to {
			return i, true
		}
	}
	return 0, false
}

// sheetTabBar is this panel's sections, with the one you are on filled. Every
// other chip is dim, which is what makes the one word read as a position rather
// than as a menu of nine shouting words.
//
// THE FILLED CHIP IS INK AND BOLD, NOT THE ACCENT. The accent on a place is the
// live thing's alone (SCREEN 2a), and a section a person picked is a position,
// not something happening — so the chip says it with the ground and the weight
// the place's own tab bar uses (PLACES-AUDIT.md finding 11).
//
// THE CHIP ARRIVES ON A BAND, and the band is why the chips are padded.
// Five words in a row with one of them brighter is a sentence with an emphasis
// in it; five padded chips with one of them filled is a tab bar, and this panel
// IS a tab bar — the same object the task strip is, drawn the same way, so that
// "which page am I on" is one visual question across the app rather than two
// (taskstrip.go's [app.stripLabel]).
//
// There is one cursor here and not two. The tab a person has focused is the tab
// that is open — moving the focus switches the page — so the bar has nothing to
// say that the band does not already say, and it draws no second mark.
func sheetTabBar(width, active int, pal palette) string {
	lo, hi := tabWindow(width, active)
	line := strings.Repeat(" ", tabLead)
	if lo > 0 {
		line += pal.dim(glyphMore) + strings.Repeat(" ", tabGap)
	}
	for i := lo; i < hi; i++ {
		if i > lo {
			line += strings.Repeat(" ", tabGap)
		}
		title := settingTabs[i]
		chip := tabPad + title + tabPad
		if i == active {
			line += pal.selected(pal.bold(pal.ink(chip)), tabChipCols(title))
		} else {
			line += pal.dim(chip)
		}
	}
	if hi < len(settingTabs) {
		line += strings.Repeat(" ", tabGap) + pal.dim(glyphMore)
	}
	// A LAST FIT AND NOT A FIRST ONE. [tabWindow] already sized the strip to the
	// frame, so this cuts nothing at any width the surface actually draws; it is
	// here for the one-column frames the geometry cannot satisfy at all, where a
	// bar that ran off the row would take the rule under it with it.
	return fit(line, width)
}

// listLines is the rows, plus the ONE description this panel ever shows: the
// selected row's. omp shows a line under every row; this surface does not,
// because twenty-eight rows each carrying a sentence is a wall, and the
// sentence a person needs is the one about the row they are on.
//
// It returns the item each line belongs to (-1 for a heading or a gap), which
// is what the pointer resolves against.
func (s *sheet) listLines(width, room int, pal palette, hover int) ([]string, []int) {
	lines := make([]string, 0, len(s.items)+8)
	owner := make([]int, 0, len(s.items)+8)
	put := func(text string, at int) {
		lines = append(lines, text)
		owner = append(owner, at)
	}
	if len(s.items) == 0 {
		// The Connections tab has its own two sentences, because "nothing
		// matches" is an answer about a search and this tab is not searched
		// (connectcaps.go).
		word := "nothing matches"
		if s.onConnections() {
			word = s.connEmptyWord()
		} else if s.onDevices() && !s.searching() {
			word = s.devEmptyWord()
		}
		put(placeLead+pal.dim(word), -1)
		return lines, owner
	}
	for i, item := range s.items {
		if item.heading() {
			if len(lines) > 0 {
				put("", -1)
			}
			put(placeLead+placeHeading(item.head, pal), -1)
			continue
		}
		// AN ACCOUNT IS A BLOCK AND A BLOCK HAS AIR OVER IT (connectcaps.go).
		// The blank belongs to no row, exactly as a heading's does, so the
		// pointer over it acts on nothing and the cursor cannot land on it.
		if item.conn != nil && item.conn.air && len(lines) > 0 {
			put("", -1)
		}
		for _, line := range s.rowLinesWithin(item, i == s.cursor, i == hover, width, connBoxRows(room), pal) {
			put(line, i)
		}
	}
	return lines, owner
}

// settingAboutRows is the most lines the ONE description this panel shows may
// take, and it is three because it used to be two.
//
// A DESCRIPTION THAT STOPS MID-CLAUSE READS AS A RENDERING FAULT. The cut was
// silent — `…new work waits for midnight or` at sixty cells, `…none removes` at
// eighty — so a person reading what a limit does could not tell whether the
// sentence had been trimmed or the panel had broken, and either way the only way
// to find the rest was the source. Two fixes, and both of them: the description
// takes a third line, which is room this panel has at every tier it is drawn at,
// and whatever is still over the end is marked with the same [glyphMore] every
// other cut on this surface wears.
const settingAboutRows = 3

// settingAboutLines wraps the selected row's sentence into the lines the panel
// will draw, ellipsis and all.
func settingAboutLines(about string, width int) []string {
	room := width - 6
	if room < 1 {
		return nil
	}
	lines := wrap(about, room)
	if len(lines) <= settingAboutRows {
		return lines
	}
	lines = lines[:settingAboutRows]
	// fit adds the mark itself when the sentence plus the mark is over the
	// line, and leaves it where it fits — so the last line ends in one either
	// way and nothing has to measure the string twice.
	lines[settingAboutRows-1] = fit(lines[settingAboutRows-1]+glyphMore, room)
	return lines
}

// cursorLine is the display row the cursor's item starts on.
func (s *sheet) cursorLine(owner []int) int {
	for i, at := range owner {
		if at == s.cursor {
			return i
		}
	}
	return 0
}

// cursorLastLine is the display row the cursor's ROW ends on — the wrapped
// value's line at [tierPhone], or the end of the shared answer block while a
// service row has one open.
//
// It stops at the row and does not walk the whole item: the selected setting's
// description follows it under the same owner, and pinning that into the window
// would scroll the list by two rows the moment somebody moved the cursor.
func (s *sheet) cursorLastLine(owner []int, at, width int) int {
	if item, ok := s.current(); ok {
		entryOpen := item.conn != nil && item.conn.entry != nil
		entryOpen = entryOpen || (item.service != nil && s.conn.entry != nil &&
			s.conn.entry.id == modelConnectionID(item.service.id))
		entryOpen = entryOpen || (item.dev != nil && s.devTyping())
		if entryOpen {
			last := at
			for last+1 < len(owner) && owner[last+1] == s.cursor {
				last++
			}
			return last
		}
	}
	if phoneList(width) && at+1 < len(owner) && owner[at+1] == s.cursor {
		return at + 1
	}
	return at
}

// changedMark is the one cell that says "you chose this". A glyph and not a
// colour, because the accent is already spent on the tab and the palette's own
// rule is that a distinction drawn in colour is drawn in text too (styles.go).
const changedMark = "•"

// rowLines is one setting: its name, and the value it is at. The two share a
// line on any frame with room for both and split at [tierPhone], where a value
// like "anthropic/claude-sonnet-4.5  set by CODEAF_MODEL" is the whole of what
// the row is about and the first thing a narrow row used to cut (palette.go's
// [overlayLines]). The pair stays ONE item to the pointer and to the cursor —
// [sheet.listLines] hands both lines the same owner.
func (s *sheet) rowLines(item sheetItem, selected, hovered bool, width int, pal palette) []string {
	return s.rowLinesWithin(item, selected, hovered, width, draftRows, pal)
}

// rowLinesWithin draws a row with the space this sheet can give an open
// connection box. Ordinary rows do not spend it; the one tall row may use it
// before dropping the end of a wrapped answer list.
func (s *sheet) rowLinesWithin(item sheetItem, selected, hovered bool, width, boxRows int, pal palette) []string {
	if item.memoryDoor {
		return overlayLines(item.meta.label, "open", selected, false, hovered, width, pal)
	}
	if item.advancedDoor {
		value := "show"
		if s.advanced[settingTabs[s.tab]] {
			value = "hide"
		}
		return overlayLines(item.meta.label, value, selected, false, hovered, width, pal)
	}
	if item.conn != nil {
		return s.connRowLines(item.conn, selected, hovered, width, boxRows, pal)
	}
	if item.dev != nil {
		return s.devRowLines(item.dev, s.itemHit(item), selected, hovered, width, pal)
	}
	if item.service != nil {
		head := overlayLines(item.service.name, item.service.value, selected, false, hovered, width, pal)
		entry := s.conn.entry
		if entry != nil && entry.id == modelConnectionID(item.service.id) {
			return keyEntryRowLines(head, entry, pal, width, boxRows)
		}
		return head
	}
	if item.role != nil {
		return s.roleRowLines(item.role, s.itemHit(item), selected, hovered, width, pal)
	}
	if item.crewDoor {
		return overlayLinesHit(item.meta.label, item.crewValue, s.itemHit(item), selected, false, hovered, width, pal)
	}
	if item.autonomy != nil {
		return s.autonomyRowLines(item.autonomy, s.itemHit(item), selected, hovered, width, pal)
	}
	// A READING IS A ROW WITH NOTHING TO EDIT — `today`, and the two rails this
	// build enforces somewhere a settings row cannot reach (settingspend.go). It
	// draws like every other row and the cursor steps over it, which is the whole
	// of "not selectable".
	if item.read != nil {
		return overlayLines(item.read.name, s.readingNote(item, width), false, false, hovered, width, pal)
	}
	// AND A MONEY ROW RANKS ITS OWN FACTS. The value, the pin that froze it and
	// the receipt are three facts in priority order, fitted by rowfit into the
	// cells the label leaves — so a narrow frame drops the receipt whole rather
	// than cutting a figure in half (settingspend.go's [sheet.spendNote]).
	if item.row.Category == config.CategorySpending && item.row.Kind == config.SettingDollars {
		return overlayLinesHit(item.meta.label, s.spendNote(item, width, pal.ascii), s.itemHit(item), selected, false, hovered, width, pal)
	}
	// THE ROW DRAWS ITS READING AND THE BOX OPENS ON ITS VALUE. `300` is three
	// hundred WHAT — seconds, connections, kilobytes? — and the answer used to
	// live only in the one sentence under the row a person happened to be
	// standing on, which made a whole tab of numbers undecidable at a glance.
	// The unit is the registry's ([config.Setting.Unit]), so it is stated once,
	// beside the default, rather than spelled again by every surface that draws
	// a number ([config.Setting.Reading]).
	value := s.settingValueWord(item.row)

	if hosted, ok := s.hostedTeamReading(item); ok {
		value = hosted
	}
	if value == "" {
		value = "—"
	}
	if s.changed(item) {
		mark := changedMark
		if pal.ascii {
			mark = "*"
		}
		value = mark + " " + value
	}
	if name, pinned := item.row.PinnedBy(); pinned {
		value += "  set by " + name
	}
	// THE MODEL ROW SAYS WHICH MACHINE IS ANSWERING IT. The id alone names a
	// decision this session did not make — one id is a dozen endpoints — and the
	// row that a person opens to change their model is exactly where the rest of
	// that fact belongs. Nothing is added when nothing is known (lanes.go).
	if word := s.laneWord(item); word != "" {
		value += " · " + word
	}
	// AND EVERY OTHER ROW THAT CARRIES A RECEIPT SAYS IT HERE. A receipt is a
	// live fact standing beside a value and never a second value
	// ([config.Setting.Receipt]); the money rows have their own ranked layout
	// above, and this is every other row that has something true to add.
	if receipt := item.row.Receipt(); receipt != "" {
		value += " · " + receipt
	}
	return overlayLinesHit(item.meta.label, value, s.itemHit(item), selected, false, hovered, width, pal)
}

// laneWord is the tail on the conversation's model row: `auto (cloudflare now)`
// when the lane is being chosen for you, `pinned: cloudflare` when it is not.
//
// It is only ever on THAT row. The other model rows are slots codeaf fills on
// your behalf, and a lane pinned for the conversation is not a claim about them.
func (s *sheet) laneWord(item sheetItem) string {
	if item.row.Key != config.ModelSettingKey(talkSlot) {
		return ""
	}
	// THE ANSWER IS READ OFF THE LANE ROW ITSELF and not out of the profile a
	// second time: the two rows are two readings of one fact, and a panel where
	// they could disagree would be a panel that is wrong about one of them.
	if row, ok := s.registry.Row(config.LaneSettingKey(talkSlot)); ok {
		if tail := laneRowTail(row.Value(), s.laneForce()); tail != "" {
			return tail
		}
	}
	// AND NAMING THE MACHINE `auto` WOULD USE IS A CLAIM ONLY A CHOOSER CAN
	// MAKE. Under `simple` routing an unpinned request carries no preference of
	// ours at all and OpenRouter's own routing answers it, so the best lane this
	// process believes in is a machine nothing asked for — the same reading the
	// picker's `auto` row makes (palette.go's [laneAutoSaid]), and the emptiness
	// law closes the rest: no prediction, no word.
	if !laneAutoSaid(s.routing).chooses {
		return ""
	}
	if best, ok := bestLane(laneViews(s.sessionModel, timeNow())); ok {
		return "auto (" + strings.ToLower(best.Name) + " now)"
	}
	return ""
}

// laneForce is what the wire will do with the lane row, and the empty answer for
// a panel nobody handed the door to — a test's bare sheet, which has no surface
// behind it to ask.
func (s *sheet) laneForce() laneForce {
	if s.force == nil {
		return laneForce{}
	}
	return s.force()
}

// laneRowTail is the model row's machine tail composed from the two facts that
// decide it: the `lane` row as a person wrote it, and what the wire will do with
// it ([laneInForce]). Empty means the row names no machine, and the caller falls
// through to what `auto` may claim.
//
// IT IS A FUNCTION OF ITS ARGUMENTS so that every state it has can be read back
// in one place, and because the three of them are one decision: whether this row
// may name a machine at all.
//
// THE ROW SAYS SO WHEN THE CHOICE IS NOT REACHING THE WIRE (issue #433). A base
// that has answered that it will not carry a routing preference — a proxy, a
// mirror, a plain endpoint — leaves `pinned: cloudflare` standing on the screen
// as a claim about a request that did not carry it, which is the silent
// substitution this build forbids. The conversation is told once
// ([provider.UncarriedPinLine]); this row keeps saying it, because it is the row
// somebody comes back to look at.
//
// AND A PAIRING THE WIRE HAS RETIRED IS THE SAME SUBSTITUTION ONE STEP LATER
// (issue #1022). The row on disk still names morph, every request since the
// refusal has gone out on auto, and a tail reading `pinned: morph` over three
// such turns is this row claiming a machine nothing asked for. So it says where
// the requests really go and names whose pin came off, in the sentence's own
// spelling ([provider.RetiredPinTail]) — while the `provider` row itself is left
// exactly as the person wrote it, because pinning again puts it straight back.
func laneRowTail(row string, force laneForce) string {
	word := strings.ToLower(strings.TrimSpace(row))
	if word == "" || word == config.LaneAuto {
		return ""
	}
	if stood := force.standDown; stood != "" {
		return config.LaneAuto + " " + provider.RetiredPinTail(strings.ToLower(stood))
	}
	if !provider.BaseTakesLaneChoice() {
		return word + " (not taken on this base)"
	}
	return word
}

// connBoxRows is the most an open box may take from the list window. Its row
// heading and the line of air below it are spoken for first; a short window
// keeps the six-row ceiling that preserves the beginning of the question.
func connBoxRows(room int) int {
	return max(draftRows, room-2)
}

// selectLines draws the model picker in the list's place — LITERALLY the picker's
// own rows ([picker.rows]), so a slot row offers the window, the price and the
// arena score the /model overlay offers, and the row in use is marked the same
// way. It returns each line's position in the picker's hits, or -1, so the
// pointer reaches it too.
//
// level is [app.reasoningFor], threaded through for the same reason the overlay
// threads it: the effort a model has been dialled to lives on the agent, and a
// list is not a thing that holds a session.
func (s *sheet) selectLines(width, room int, pal palette, level func(string) string) ([]string, []int) {
	sel := s.sel
	// The picker hands back the hit each LINE belongs to rather than a count to
	// add to its top: a row at [tierPhone] is two lines, and "line i is hit
	// top+i" would put every click one row further down the list than the one
	// that was pressed (palette.go's [picker.rowsOwned]).
	var prefix []string
	if sel.key == config.KeyChatModelRotation {
		row, _ := s.registry.Row(sel.key)
		prefix = append(prefix, pal.dim(fit("Click order: "+row.Value(), width)))
		if len(config.ParseModelFallbacks(rowText(row))) < 2 {
			prefix = append(prefix, pal.dim(fit("Choose at least two models to enable quick switch.", width)))
		}
	}
	out, owner := sel.pick.rowsOwned(width, max(0, room-len(prefix)), pal, -1, level)
	if len(prefix) > 0 {
		out = append(prefix, out...)
		prefixOwners := make([]int, len(prefix))
		for i := range prefixOwners {
			prefixOwners[i] = -1
		}
		owner = append(prefixOwners, owner...)
	}
	for len(out) < room {
		out = append(out, "")
		owner = append(owner, -1)
	}
	return out, owner
}

// editLine is the text submenu's box, and the column its caret sits in.
func (s *sheet) editLine(width int, pal palette) (string, int) {
	edit := s.edit
	shown := edit.box.String()
	if edit.secret {
		shown = strings.Repeat("•", len([]rune(shown)))
		if pal.ascii {
			shown = strings.Repeat("*", len([]rune(shown)))
		}
	}
	lead := " " + edit.label + " "
	line := " " + pal.dim(edit.label) + " " + pal.accent(prompt) + pal.ink(fit(shown, width-len(lead)-3))
	return line, ansi.StringWidth(lead+prompt) + ansi.StringWidth(shown)
}

// footNote is what the panel says when it has nothing to complain about: where
// the writes land. It is one sentence and it is the truth people most often
// want from a settings panel they share between machines.
func (s *sheet) footNote() string {
	// The Connections tab writes somewhere else and answers a different
	// question, so it says its own line (connectcaps.go).
	if s.onConnections() {
		return s.connFootNote()
	}
	if s.onDevices() {
		return ""
	}
	// THE TEAMS TAB IS DEFAULTS, and says where the exceptions live: a team's
	// own overrides are on its card on the teams page (teamsheet.go). Over
	// --host it says whose defaults the teams there really read.
	if settingTabs[s.tab] == tabTeams {
		if s.host != "" && !s.teamDefaultsWrite {
			if s.farTeams != nil {
				return "on " + s.host + " the teams inherit that machine's Settings · changing them is not available over this connection"
			}
			return "on " + s.host + " the teams inherit that machine's Settings · these are this one's, shown and not edited"
		}
		if s.host != "" {
			return "a team can override any of these on its card · saved on " + s.host
		}
		return "a team can override any of these on its card · saved to your profile"
	}
	if item, ok := s.current(); ok {
		if name, pinned := item.row.PinnedBy(); pinned {
			return "held by " + name + " — unset it to change this here"
		}
	}
	// The path is READ from internal/config rather than spelled here, so the one
	// late rename moves the sentence a person
	// reads along with the directory it names.
	return "saved to your profile · a project's own " + config.ProjectConfigDir + "/" + config.ProjectConfigFile + " is a hand edit"
}

func (s *sheet) keysLine() string {
	switch {
	case s.edit != nil && s.edit.pending:
		return "esc close · saving…"
	case s.choice != nil:
		return "↑↓ options · enter save · esc cancel"
	case s.edit != nil:
		return "enter save · esc cancel"
	case s.sel != nil:
		if s.sel.key == config.KeyChatModelRotation {
			return "↑↓ move · enter add/remove · esc done · type to filter"
		}
		// THE LEGEND SAYS `→ providers` ONLY WHERE `→` OPENS THEM — on a row that
		// has a provider row behind it. Offering the key on the drawing slot would
		// be the foot of the screen promising a gesture that does nothing.
		// And INSIDE the fold it says the way back out, for the reason /model's
		// hint slot does ([picker.keysHint]): the keys are the row's.
		//
		// AND THE SORT IS NAMED ON ALL THREE, because it is the LIST's key and
		// not the row's: wherever this slot draws the headed table the chord
		// moves it, so leaving it out made an arrow nobody could turn.
		if s.sel.pick.laneSlot == "" {
			return "↑↓ move · " + sortKeyWord + " · enter choose · esc cancel · type to filter"
		}
		if _, inside := s.sel.pick.laneUnder(); inside {
			return "↑↓ move · ← or tab back · " + sortKeyWord + " · enter choose · esc cancel · type to filter"
		}
		return "↑↓ move · → or tab hosts · " + sortKeyWord + " · enter choose · esc cancel · type to filter"
	case s.conn.entry != nil:
		return s.connKeysLine()
	case s.onConnections():
		return s.connKeysLine()
	case s.onDevices() && !s.searching():
		return s.devicesKeysLine()
	default:
		// A PINNED ROLE HAS A KEY THE REST OF THE SHEET DOES NOT, so the legend
		// says so on the row it works on and nowhere else — a line that offered
		// del everywhere would be offering it on rows where it does nothing.
		if item, ok := s.current(); ok && item.role != nil && item.role.pin != "" {
			back := "esc close"
			if s.searching() {
				back = "esc clear search"
			}
			return "↑↓ move · enter pin · del unpin · type to search all · " + back
		}
		action := "change"
		if item, ok := s.current(); ok {
			switch {
			case item.memoryDoor, item.crewDoor:
				action = "open"
			case item.dev != nil && item.dev.storage:
				if s.storageState != "off" {
					return "↑↓ results · esc clear search"
				}
				action = "request access"
			case item.dev != nil && item.dev.add:
				action = "add"
			case item.dev != nil:
				action = "open"
			case item.advancedDoor:
				action = "expand"
				if s.advanced[settingTabs[s.tab]] {
					action = "collapse"
				}
			case item.role != nil:
				action = "choose model"
			}
		}
		if s.searching() {
			return "↑↓ results · enter " + action + " · esc clear search"
		}
		return "↑↓ settings · ←→ categories · enter " + action + " · type to search all · esc close"
	}
}

// sheetLayerOwnsKeys is whether one of the layers inside this panel has taken
// the WHOLE keyboard ([placeSettings.owns]). The foot asks, because a hint line
// that named the router's `tab` while a layer had it would be naming a key
// nothing on screen answers (pages.go's [app.placeHintSaid]).
func (a *app) sheetLayerOwnsKeys() bool {
	if !a.at(pageSettings) {
		return false
	}
	s := &a.sheet
	return s.edit != nil || s.sel != nil || s.choice != nil || s.conn.entry != nil || s.devTyping()
}

// hoveredSheetRow is the item the pointer is over, or -1.
func (a *app) hoveredSheetRow() int {
	if a.hot.kind == hoverSheet {
		return a.hot.index
	}
	return -1
}
