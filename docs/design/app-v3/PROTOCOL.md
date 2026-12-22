# codeaf app protocol

`codeaf app` serves the desktop engine over stdin and stdout. Contract 1 is
additive: clients ignore unknown fields and event names. This is the tracked
index of the current wire, including optional engine capabilities.

## Framing and lifetime

Each line is one UTF-8 JSON object. Requests carry an unsigned integer `id`,
a `method` and optional `params`. Each answer carries that `id` and either
`result` or `error: {code, message, detail?}`. Concurrent answers may arrive
in any order. Events carry `event`, a process-wide increasing `seq`, and `data`.
Logs go to stderr.

The first output is `hello` with sequence 1, contract, version, process id,
home and features. Clients check `hello.features` before using optional
capabilities; an unavailable method answers `unknown_method`. End of input
or `shutdown` closes the engine. `codeaf app --home <dir>` chooses its state root. It moves codeaf's own state and
its own `.codeaf/skills`, and not the person's login home, so other programs'
skills are still read from that home; the engine records it in
`CODEAF_LOGIN_HOME` for the processes it starts.

An `uncertain` mutation may already have happened. Read its receipt or current
state before taking further action; never blindly repeat an uncertain write.
Use the operation's client/request id where it supports replay.

An `unreadable` error refuses a read of a store this engine cannot read: one a
newer build wrote, or a file that is not the store. `crews.overview` answers it
for the crews store. Trying again does not help, so the app says so instead of
offering a retry. It is additive: an app that does not know the code treats it
as any other failure.

## Schema and method index

`codeaf app --schema` prints the complete JSON Schema directly from the Go
dispatch table, event shapes and struct tags in `internal/appwire`. The tables
below are a checked snapshot of that index. `in.*` references describe input
definitions under `$defs`; other references describe result and event types.
For anonymous objects the index names their fields; the schema provides their
full types, optional fields, enums and bounds. Method-specific validation still
decides which combinations are accepted.

## afi brain methods

Hello `afi.topics` advertises these when the engine hosts the brain. The brain
can serve these methods while Afi mail triage is off, its default. An explicit
off value for `CODEAF_AFI_BRAIN` (`0`, `off`, `false`, `no`) disables the whole
host and omits `afi.topics`. An engine without the feature answers each with
`unknown_method`. Every method runs in the person's own (`personal`) scope.
The UI says channel and thread; the brain says collection and case Topic.

| method | params | result |
|---|---|---|
| `afi.channels.list` | `{unreadOnly?}` | `{channels: ChannelRow[], quiet, archived, emptyLine?}` |
| `afi.channel.get` | `{id}` | `{channel, agent?: AgentHeader, threads: ThreadRow[], folded}` |
| `afi.channel.act` | `{id, rev, act: rename\|mute\|unmute\|seen\|archive, name?, seq?}` | `{channel}` |
| `afi.channel.draft` | `{sentence}` | `{draft}` (quoted before any model spend) |
| `afi.channel.create` | `{draft}` | `{channel, automationId}` |
| `afi.channel.steer` | `{id, text}` | `{channel, change}` |
| `afi.channel.approve` | `{id, pendingId, approve}` | `{channel, change}` (`approve: false` posts nothing; `change` is empty) |
| `afi.threads.list` | `{channel?, states?, includeDone?}` | `{threads: ThreadRow[]}` |
| `afi.thread.get` | `{id}` | `{thread, row, now, posts, asks, history, body}` |
| `afi.thread.act` | `{id, rev, act: resolve\|dismiss\|move\|seen\|mute\|unmute, channel?, seq?}` | `{thread}` |
| `afi.thread.reply` | `{id, text}` | `{posts}` |
| `afi.ask.answer` | `{askId, answer, always?}` | `{thread, receipt?}` |
| `afi.home.items` | `{afterSeq?, beforeSeq?, limit?}` | `{chatId, items, rows, needsYou}` |
| `afi.home.send` | `{text, quotedThreadId?}` | `{items}` |
| `afi.home.whats_new` | `{}` | `{items}` (marks them seen) |
| `afi.today.threads` | `{}` | `{needsYou, moving, fyi, stillOpen, foldedToday}` |
| `afi.brain.memory.list` | `{}` | `MemoryView` |
| `afi.brain.memory.edit` | `{id, value}` | `{fact}` |
| `afi.brain.memory.forget` | `{id}` | `Empty` |
| `afi.brain.status` | `{}` | `{model, spendTodayUSD, capUSD, pingsToday, idle?, backfill?, replayAt?, setup?: SetupStep[]}` |

`idle` is a sentence the desk can show: the brain is not reading Gmail or
Calendar because the `afi` role's model is not on OpenRouter or the person's own
computer. It is present only while Afi mail triage is on, and absent otherwise.

In shadow mode (`CODEAF_AFI_SHADOW=1`, never in a replay) `setup` lists each
step the shadow week still needs, in the order to ask it, and is absent once
nothing is missing. A `SetupStep` is `{kind: model_pin|google, recommended?,
candidates?}`. `model_pin` means the `afi` role has no pin of its own:
`recommended` is `{id, provider?, name, inPerM, outPerM}`, the model the role
resolves to unpinned (the one model, a small-work row the person wrote, then
their model), named and priced as the task models list it, when it is priced,
reachable and allowed; otherwise `candidates` lists up to five such models,
cheapest first, unless one model answers every rung (one-model mode, or a
profile whose task models nobody chose, which a pin write sets down to the
default's one model): a pin would not move the brain then, so the step carries
neither and the person changes the model in Models. The answer is `settings.models.set` with `pins.afi`, which
refuses a model with no published price (`bad_params`) because every brain
call is priced before it is sent. `google` means no Google account is
connected; the answer is the app's Google connect.

A `rev` is the revision the person read; an older one is refused `stale` and
nothing changes. An unknown id, or one outside the caller's scope, is
`not_found`. `limit` defaults to 50 and is at most 200. Methods that may run
a model (`draft`, `steer`, `reply`, `home.send`, `whats_new`) price the call
before it is sent and count it against the daily limit.

A steer that would loosen an agent channel's job (a higher budget, or an
action it may take alone) is not applied. It is refused `needs_approval` with
`detail: {pendingId, why, proposed: AgentJob, change}`, where `change` is the
question to ask. `afi.channel.approve` is the person's answer: yes applies the
proposal over the automation's revision, posts the change and records one
approval of `agent_steer`; no settles it and the same proposal is not asked
again. A budget is never past the $10 a month cap. An answered or outdated
`pendingId` is `stale`. A channel name already in use is refused `name_taken`
with `detail: {taken, suggestions}` by `afi.channel.draft` and
`afi.channel.create`.

## afi messages

Hello `afi.messages` advertises replies, threads and emoji reactions on Afi's
conversations. It is served by the same brain as `afi.topics` and is
advertised exactly with it. Every method runs in the `personal` scope.

A conversation is `conv`: `"home"` is Afi's home chat, whose top-level
messages are the desk's (an entry id, `client:<clientId>` before the entry
lands, or `order:<orderId>:<runId>` for a brief); the engine holds only what
hangs off them. `"channel:<channelId>"` is a channel, whose top-level
messages the engine holds.

Shapes: `Message {id ("m_…"), conv, parentId?, author, text, quote?,
alsoSent?, at, editedAt?, deletedAt?}`, where `author` is `me`, `afi` or an
`@handle`, and a deleted message keeps its place with text `""` and
`deletedAt` set. `Quote {messageId, text, start?, end?, author?}`.
`MessageMeta {reactions: ReactionGroup[], thread?: ThreadLine, quote?}`, with
`ReactionGroup {emoji, by: Author[] (first-reacted order), mine}` and
`ThreadLine {replies, lastAt, people (distinct repliers, newest first, at most
5)}`. A meta map is keyed by message id; an id with nothing is absent.

| method | params | result |
|---|---|---|
| `afi.messages.meta` | `{conv, ids}` (at most 500 ids) | `{meta}` |
| `afi.channel.messages` | `{id, beforeAt?, limit?}` | `{messages, meta}` (top-level only, oldest first) |
| `afi.channel.post` | `{id, text, quote?}` | `{messages}` (yours, then Afi's answer) |
| `afi.thread.messages` | `{conv, parentId}` | `{replies, meta, root?: {author, text}}` (`root` when the engine holds it) |
| `afi.message.reply` | `{conv, parentId, text, quote?, alsoSend?, parentAuthor?, parentText?}` | `{messages}` (yours, then Afi's when it answers) |
| `afi.message.quote` | `{conv, messageId, quote}` | `Empty` (the quote a desk-held home message carried) |
| `afi.message.react` | `{conv, messageId, emoji, on, messageAuthor?, messageText?}` | `{meta}` |
| `afi.message.edit` | `{conv, id, text}` | `{message}` (your own engine-held messages only) |
| `afi.message.delete` | `{conv, id}` | `Empty` (your own only) |
| `afi.reactions.meanings` | `{}` | `{meanings: {emoji, meaning}[]}` |
| `afi.reactions.meanings.set` | `{emoji, meaning: confirm\|less\|none}` | `{meanings}` |

Afi answers a thread reply when the text mentions `@afi`, or the thread's root
is Afi's (`parentAuthor: "afi"` for a desk-held root, or an engine-held root
by Afi), with the root, the earlier replies and the quote as context. It
answers every channel post: channels are single-person today, so `author` is
`me` or `afi`. A post with a quote is answered about exactly the quoted text.
Both answers price the model call and count it against the daily limit, like
`afi.home.send`. `alsoSend` on a channel thread reply also posts the reply as
a top-level channel message quoting the root; on `home` the desk sends the
words to Afi's chat itself. A reply to a missing channel message is
`not_found`; changing someone else's message is `forbidden`.

`afi.message.react` is per person: `on: true` adds your emoji, `false` takes
it back, and adding it again changes nothing. A new reaction of yours on an
Afi message (`messageAuthor: "afi"`, or an engine-held message by Afi) is the
typed act `react {emoji, message_id}`, always kept. Its meaning comes from the
reaction-meanings table, seeded `👍 confirm`, `✅ confirm` and `👎 less` and
editable with `afi.reactions.meanings.set`: `confirm` records an
`afi_message` policy for the conversation the way an answer does, `less` the
way a dismissal does, and `none` (any unlisted emoji) teaches nothing. Taking
a reaction back undoes nothing already learned.

A steer of an agent channel, and an approval that changed its job, also join
the channel's messages: your words, then Afi's change line.

Events `afi.messages.changed` `{conv, messageId?, parentId?}` after every
post, reply, quote, reaction, edit and delete, and after a steer joins a
channel. The desk reads the conversation again.

## agents methods

An engine with hello's `archive_preflight` accepts
`agents.archive_preflight {id}` for one local conversation. The result names
`running_work` (turn number when known, task IDs, quick task IDs and process IDs), `owned_tasks` still needing the
conversation, and `dependent_orders` that name it as their origin. Their
outstanding runs are split into `running_runs` and `queued_runs`, with
`asking` distinguished by phase. These orders keep their own schedule and
history when the originating conversation is archived. The write
`agents.archive {ids}` checks the live task ownership again and returns
`conflict` for any outstanding task in that conversation's graph.


| method | params | result |
|---|---|---|
| `agents.archive` | `in.tidyIDs` | `Empty` |
| `agents.archive_preflight` | `in.IDParams` | `ArchivePreflight` |
| `agents.budget.get` | `in.IDParams` | `AgentBudgetResult` |
| `agents.budget.reset` | `in.IDParams` | `AgentBudgetResult` |
| `agents.budget.set` | `in.AgentBudgetSetWire` | `AgentBudgetResult` |
| `agents.close` | `in.IDParams` | `Empty` |
| `agents.compact` | `in.crewID` | `Empty` |
| `agents.continue` | `in.IDParams` | `agentResult` |
| `agents.create` | `in.CreateAsk` | `agentResult` |
| `agents.debug` | `in.IDParams` | `ConversationDebug` |
| `agents.delete` | `{confirm, id}` | `Empty` |
| `agents.entries` | `in.EntriesParams` | `EntriesResult` |
| `agents.errand` | `in.ErrandParams` | `Errand` |
| `agents.errand.models` | `in.ErrandModelsParams` | `ErrandModels` |
| `agents.hosted_files` | `{id, action, path?, local_path?}` | `HostedFileResult` |
| `agents.hosted_list` | `{org}` | `HostedListResult` |
| `agents.idle` | `{days}` | `IDsResult` |
| `agents.labels` | `{ids}` | `AgentLabels` |
| `agents.list` | `in.AgentsListParams` | `AgentsResult` |
| `agents.manual` | `{client_id, id, question}` | `TurnResult` |
| `agents.mark_seen` | `in.IDParams` | `Empty` |
| `agents.move_to_closed` | `in.tidyIDs` | `Empty` |
| `agents.move_to_task` | `{id, turn}` | `MoveResult` |
| `agents.take` | `in.TakeParams` | `TakeResult` |
| `agents.take_cancel` | `in.TakeCancelParams` | `TakeCancelResult` |
| `agents.open` | `{id, warm}` | `agentResult` |
| `agents.queue` | `in.sayTo` | `queueResult` |
| `agents.rename` | `{id, title}` | `agentResult` |
| `agents.reopen` | `in.crewID` | `agentResult` |
| `agents.retry` | `in.IDParams` | `TurnResult` |
| `agents.rewind` | `{id, point}` | `RewindToken` |
| `agents.rewind.points` | `in.IDParams` | `ConversationPoints` |
| `agents.rewind.undo` | `{id, token}` | `Empty` |
| `agents.run_harness` | `in.RunHarnessParams` | `TurnResult` |
| `agents.send` | `{attachments, client_id, from, id, project_task_context?, reads, said, submission, text}` | `TurnResult` |
| `agents.set_approval_posture` | `{id, posture}` | `agentResult` |
| `agents.set_effort` | `{effort, id}` | `agentResult` |
| `agents.set_model` | `{automatic, id, model}` | `agentResult` |
| `agents.set_models` | `{fallback, id, main}` | `agentResult` |
| `agents.set_app_tools_only` | `{agent_id}` | `AppToolsOnlySet` |
| `agents.set_off_computer` | `{agent_id}` | `OffComputerSet` |
| `agents.set_scope` | `{id, scope}` | `AgentScope` |
| `agents.set_workstream` | `{id, workstream}` | `AgentWorkstream` |
| `agents.since` | `{after, id}` | `Since` |
| `agents.steer` | `in.sayTo` | `Empty` |
| `agents.stop` | `in.IDParams` | `Empty` |
| `agents.suggest_reply` | `in.ReplySuggestionParams` | `ReplySuggestion` |

Under hello `agents.create.reads`, `agents.create` takes `reads`, the same
`MessageRead` list `agents.send` takes, for the first message: they are checked
whole before anything is made (a read that says it is whole while cut is
`bad_params` and nothing is created), need a first message (text or an
attachment), and are kept on the first `user` entry and its record exactly as
a later message's are, so `agents.entries` reads them back. A hosted create
(`org`) refuses them, as hosted `agents.send` does.
Hello `agents.create.reads` adds `reads` to `agents.create`. It has the same
shape and limits as `agents.send`'s `reads` and is kept on the first entry, so
a new chat reports what the app read for its first references, as an existing
chat does. The field applies only to chats on this computer. It is refused with
`org`. Invalid reads refuse the create before anything is made.

Hello `agents.create.app_tools_only` adds `app_tools_only` to `agents.create`.
`true` keeps the new agent off this computer at its first open and every later
one: its tools are the app's own (`agents.tools_set`) and none of the engine's,
so it has no shell, no file or folder tool and nothing that runs here, and its
system prompt says so without naming a folder. The engine keeps the mark by
agent id. A private task chat (titled `Afi: private task chat`, or kept as one)
opens this way without the mark. The field is refused with `org`. The desktop
sets it on its Afi conversations.

What the mark keeps out: a marked conversation never starts a task, a quick
task or a hand-over (no route judge, no move of a reply into a task, which
answers `engine` with the reason), every agent it makes inherits the mark,
and a member its crew manager starts is created marked. No other door starts
work here for it either, whichever mark it carries: `session.actions` shows
`task.start` and `program.start` unavailable with the words `this conversation
is kept off this computer, so it starts no work here: start the work as a task
in the project that holds its files`, and `session.act` refuses both with
`bad_params` and those words before anything is claimed (`memory.remember`
stays). The same words refuse a task started any other way (`/task`, with an
effort, on a paired computer, over a workspace set), a program, a planner run,
a saved harness or sub-harness, and a task, run, part or waiting task carried
on, done again, released, recovered or brought here; `processes.actions` shows
a command's `rerun` unavailable with `unsupported` and `processes.rerun`
refuses it. Its saved harnesses, sub-harnesses and programs are taken away
when it opens, so no offer card is raised for a harness's cues and `/harness`
finds none. Stopping, holding, dismissing and landing what already ran stay
open. Its system prompt
names no folder, shell or state folder, it is told of no attached place, and
its memory shows only the person's own lines. A file attached to one of its
messages is sent as words, never as a path: a text file's first 200,000
characters (one paste's bound, within the message's 400,000), with a line
saying when it was cut, under its plain file name; a picture rides as the
picture it is; anything else (not text, a folder, gone) is a short note that it
cannot be read here. When the engine cannot read the mark it opens nothing and
answers `engine`, rather than open the agent with its whole belt.

Hello `agents.set_app_tools_only` serves `agents.set_app_tools_only
{agent_id}`, which marks an agent made before the word existed, so the desktop
can keep an older Afi conversation off this computer before it reuses it. It
answers `{agent_id, app_tools_only: true}`; marking a marked agent again gives
the same answer and changes nothing. It keeps the mark first, so every later
open is off the computer; a conversation held open with its whole belt is then
closed and opened again with the app's tools alone. One answering right now
answers `busy` with the mark kept: ask again when its reply ends. It is
refused with `bad_params` for an organization's chat (as `agents.create`
refuses `app_tools_only` with `org`) and for a chat another computer holds,
and `not_found` for an unknown id. Agent rows and opens (`Agent`) carry
`app_tools_only: true` for a marked agent; it is omitted for an ordinary agent
and when the mark could not be read.

Hello `agents.off_computer` is the wider mark the desktop's home Afi (the Afi
tab) is made with (owner, 2026-12-20). One word covers four halves:
`agents.create` and `crews.root.start` take `off_computer: true` (the root
start applies it to a manager it makes; a manager already there is returned as
it is); `agents.set_off_computer {agent_id}` marks an agent made before, with
`agents.set_app_tools_only`'s answers (`{agent_id, off_computer: true}`, the
same answer again changes nothing, `busy` with the mark kept, `bad_params` for
an organization's chat or a chat another computer holds, `not_found`); and
agent rows and opens carry `off_computer: true` for an agent kept off this
computer by either mark (an `app_tools_only` agent says both). `agents.create`
refuses `off_computer` with `org` (`bad_params`). The engine keeps the mark in
the app's state file and reads it at every open. The belt is the app's tools,
`ask`, memory (`search_memories`, `remember`, `forget`, `search_conversations`
and the person's knowledge), the web (`web_search`, `web_fetch`, through the
search and reader services), the person's accounts (`services`, `use_service`
and each connected account's own tools) and the team verbs a crew manager is
given; never a shell, a file or folder tool, a task, a quick task, a skill or
anything that runs a program here. A custom MCP server started from a command
on this computer is left out of `services` and refused by `use_service`,
because asking it what it serves starts it. Its page names no folder, shell
or data folder and says what it can reach. Every agent it starts carries the
mark: a crew member its manager starts, a route worker, a moved turn. Attached
files reach it as their words, as for `app_tools_only`. An agent marked both
ways is app-tools-only, the narrower. Its words reach a crew member that can
use this computer only after the person approves each delivery on a permission
ask carrying `crew_reach` (asks methods).

An agent kept off this computer by either mark is opened in the engine's own
process or not at all: it is never joined in another codeaf window that holds
its conversation, because a join keeps that window's belt. While another window
holds it, an open answers `conflict` ("this conversation is open in another
codeaf window, and the app keeps it off this computer, so it opens it only
here; close it there, then open it again"). The marks a held conversation was
opened under count only for an open the engine built itself, so
`agents.set_app_tools_only` and `agents.set_off_computer` open a joined
conversation again here, and answer `conflict` while the other window still
holds it. They answer `conflict` too, with the mark kept, for an agent the
engine does not hold while another codeaf window or a host does ("this
conversation is open in another codeaf window, which can still use this
computer; it is kept off this computer once that window lets it go"). Until
that window lets it go, its rows and opens omit the mark and a kept agent's
crew asks before its words reach it, since the engine cannot read the belt
that window gave it; the same holds when the engine let it go to open it
again and that open was refused.

A conversation the engine holds with a wider belt than its marks now say (the
`busy` answer of `agents.set_app_tools_only` or `agents.set_off_computer` keeps
the mark while the reply runs) is said as the belt it has: its rows, opens and
`agent.changed` omit the mark it does not have yet, so a desk that asks again
until a row says the mark keeps asking, and a kept agent's crew asks before
its words reach it. The engine opens it again with its marks when its reply
ends, and before any turn the app starts on it (a send, a retry, a queued
message). It is not opened again while a turn, a compaction or an adopted
steer runs, or a task, quick task or process it waits on still runs: the mark
answers `busy` then (for the work: "this conversation has work running; it is
kept off this computer from now on, and opened again that way when that work
ends"), a send answers `busy`, a queued message stays queued, and it is opened again
when that work or compaction ends. Only work that moves without the person holds it:
a task running, one queued behind a slot, the machine or work that moves, and
a quick task or process running. A task paused, interrupted, proposed, held,
on your call or waiting on one of those does not. A crew's wake never opens a kept agent
outside the app: when nothing holds it, the engine's door refuses an agent the
app's state file keeps off this computer, one whose session is titled as a
private task chat, one outside this codeaf home when this home keeps no app
state file, or one whose marks it cannot read, and the traffic waits until
the app opens it.

The `agents.hosted` feature enables `agents.hosted_list` and the optional
`org` connection ID on `agents.create`. The hosted list returns the caller's
own and shared chats, newest first. Its `available` field is true when the
organization's server serves hosted chats. A server with hosted chats off
returns an empty `agents` array and `available: false`. The server's
`hosting` policy object is included when supplied. Authentication failures
answer `signed_out` and transport failures answer `unreachable`.

Hosted rows carry `hosted` facts and use a self-describing
`<session>_<connection>` ID. `hosted.verbs` is what the organization's server
says the person may do in that chat, taken from the `verbs` of the server's
list row as it stood when the list was read; the app works nothing out from a
role name, and a row the server sent no verbs for reads `["view"]`. The
server's wire enforces the verbs whatever a window shows. `agents.open` attaches that session's wire and
`agents.close` releases it. Use `agents.stop` to interrupt its current turn.
`agents.list` stays scoped to chats on this computer.

A hosted chat's user entry carries `from`: the handle of the organization member who
sent the message, as the organization's server verified it (`<handle>'s bot` for a
bot), never a display name. A client shows the person from the handle, as it does
elsewhere. A message recorded before senders were kept carries no `from`. The `error`
entry `queue-error:<client_id>` that reports a waiting message as failed carries the same
`from` when the chat's computer told it live, because every window on the chat receives it,
not only the sender's.

`agents.hosted_files` (hello `agents.hosted_files`) lists the hosted session’s files
or transfers a file selected on this computer. The action is `list`, `upload`,
`preview`, `save`, or `archive`. The session server authorizes each operation. The
`list` result carries `entries: [{name, dir}]` and an optional `truncated` flag;
`preview` answers a picture as `image` and `image_type`; `save` and `archive` write
the file, or a ZIP of the folder, to `local_path`.

Five more hello words name what a hosted chat takes beyond a message, each said only
by an engine that has that door:

| Hello word | What it adds on a hosted chat |
| --- | --- |
| `agents.hosted.attachments` | `attachments.add` and `attachments.remove` stage files, and `agents.create` with `org` and `agents.send` carry them with the message (16 MB a message in total). |
| `agents.hosted.queue` | `agents.send` with a `client_id` goes through the chat's queue door: while the chat's turn runs it is kept and sent when the turn ends; `queue.changed` lists what waits, and the entry that follows carries the same `client_id`. Such a send answers `turn: 0` always, also when the chat is idle: the turn's number arrives with `turn.started`, so bind the reply to the entry's `client_id`, not to the answered turn. A waiting message that fails is told to every window on the chat as an `error` entry `queue-error:<client_id>` carrying its words, and leaves `queue.changed`. A window that comes back to a chat it lost (sleep, a dropped connection) has its list reconciled on the attach: a message that ran meanwhile leaves it, and one that was stopped before it ran leaves it with the same `error` entry. `agents.queue` and its edits stay refused on a hosted chat. |
| `agents.hosted.models` | `hosting.models` and `hosting.default_model` in `agents.hosted_list`, `model` on `agents.create` with `org`, and `agents.set_model`, which takes a model in `hosting.models` from the chat's owner while they hold `run`. |
| `agents.hosted.delete` | `agents.delete` deletes the chat on its server, for whoever the server lets. |
| `agents.hosted.project` | `workstream` on `agents.create` with `org` starts the chat already filed in that project, and `hosted.workstream` on a row of `agents.hosted_list` is the project the chat is filed in, when the reader can see it. It is the record `factory.org_hosted_project` reads (hello `org_coding_chat_project`). The engine reads the organization's `GET /v1/features` first and answers `unknown_method`, making nothing, unless it lists `org_coding_chat_project`; a create answered with another project than the one asked for (none included) is `conflict` with nothing attached or sent. A create that made the chat and then failed carries `detail {reason: "chat_made", agent, misplaced?, workstream?, unconfirmed?}`: `misplaced` names a chat not filed where asked (`workstream` is where it is, absent for none); `unconfirmed` is a first message that may have arrived on a session host that keeps no message ids. `agents.create {org, chat, client_id, workstream}` sends the first message to that chat and makes none: `workstream` is the project the first try asked for (absent for none) and must match the chat's filing on the server's list now, or the answer is `misplaced` with nothing attached or sent; a message the chat holds or waits on under `client_id` is not sent again. On a host without message ids the chat is read first: words it already shows are not sent again, a chat showing nothing from the person after a refused send is sent them, and anything else is `uncertain` with `unconfirmed` and nothing sent, until `resend: true`, which only a person's deliberate choice sets. |

These words say what this engine can ask. The organization's server and the computer
a chat runs on may be older: `hosting` then carries no `models`, and an attachment or
a delete answers with that computer's own refusal (`unknown_method` for a session host
that takes no files with a message).

`agents.stop` is a bounded stop. It interrupts the running turn and answers at
once; a turn that has still not let go ten seconds later (one parked on a wait
that never reads its cancelled context) is abandoned by the engine: its stream
closes, the turn ends `turn.done` with `error_kind: stopped` and the "Stopped by
you" footer as any stopped turn does, and the next `agents.send` opens an
ordinary turn. The conversation's journal records the turn as let go of, with
what it had spent. A running factory stage lent to the app, and a turn the
factory's runner gives a job manager the app holds open, are interrupted but
never abandoned from here: the runner reads those turns to their end. The job's
own Stop ends them. A person's own turn in a job manager's chat keeps the bound.

A chat the app's quit or unexpected close stopped mid-turn is never carried on
by the engine's next start. Its `Agent` reads `interrupted: true`, an
`interrupted` footer (words "Interrupted") sits where the turn stopped, and an
open of it holds its recovered task work back. `agents.continue {id}` consumes
the mark once: held tasks carry on and, when a reply was cut, one turn carries
on behind a `resumed_after_quit` or `resumed_after_close` footer. A second call
answers the agent and does nothing. A person's send, queue, steer, answer or
retry in that chat also clears the mark.

`agents.budget.reset {id}` removes the chat's saved amount, explicit unlimited
choice and temporary raise. It returns `{budget}` with `source: "inherited"`. A
live local chat returns to the limit it inherited when it opened. A closed chat
inherits on its next open.

## Conversation work scope

`agents.set_scope {id, scope}` answers `{id, scope}` with the stored word.
`project` is the default: the conversation is told about other conversations'
landed and running work in its folder, as today. `conversation` means it is told
only about its own work: its turns receive no other-conversation `<elsewhere>`
block, and its `tasks` tool lists and addresses only its own tasks. Neither the
other-window running section nor the wider `scope: "everywhere"` section is
added. Its instructions and the `tasks` tool description say that other
conversations' work is hidden from it, instead of promising that work. Task
nodes keep their existing scope.

The choice is stored with the conversation and survives restarts. It takes
effect from the conversation's next turn, instructions and tool description
included; a live tasks call also reads the stored choice. Setting it never opens, warms or interrupts the conversation,
never moves its folder, and never changes its transcript, title, model or tasks.
The write-safety checks still warn before its own work writes over files other
conversations are writing. The person's task list is unchanged.

Engines that serve this method announce `agents.scope` in `hello.features`.
A missing id or a scope other than `project` or `conversation` is `bad_params`;
an engine without the door answers `unknown_method`. An unknown conversation is
`not_found`; a lent conversation or one without a local folder is `conflict`.
No `agent.changed` event is emitted, because the Agent view carries no scope.

## Conversation workstream mark

`agents.set_workstream {id, workstream}` answers `{id, workstream}` with the
stored mark. `workstream` is the id of the workstream the conversation belongs
to (an Afi or one of a workstream's chats), at most 128 characters; `""` clears
it. Any client that owns workstreams may set it: a desk for a Personal
workstream, an organization server for its own. A conversation an organization
server runs with its own workstream door counts as marked without the call.

A marked conversation:

- is never captured into the knowledge Library: its sources are passed over and
  never become the compiler's sources, whatever the Library's own setting;
- has no `automation` tool, so standing work for a workstream is set up in the
  workstream itself;
- is told on its instructions page that what it makes goes to the workstream's
  Files, that the Library is reached only when a person adds something there,
  and where a person sets up work on a clock.

The mark is stored with the conversation and survives restarts. A held
conversation follows it from its next turn's start, when the `automation` tool
is withdrawn and the page re-rendered; clearing the mark returns the tool at the
next open. Setting it never opens, warms or interrupts the conversation, and
never changes its transcript, title, model or tasks.

Engines that serve this method announce `agents.workstream` in `hello.features`.
A missing id or a workstream over 128 characters is `bad_params`; an engine
without the door answers `unknown_method`. An unknown conversation is
`not_found`; a lent conversation or one without a local folder is `conflict`.
No `agent.changed` event is emitted.

## Client tools

The optional features `agents.client_tools` and `agents.client_tools.source`
appear together in `hello.features` exactly when the engine implements the
client-tools interface. The latter guarantees message identity on calls whenever
the running turn answers a message. `agents.client_tools.remote` additionally
advertises forwarding through a joined conversation's remote connection when
its holder supports it. Sets belong to this
stdio connection and one conversation. They are memory-only: register again
after reconnecting. Attachment does not open the conversation or start a turn.
Children, workers and clarification conversations inherit neither tools nor
instructions. Within the same app connection, every join or re-join pushes the
conversation's current sets to its holder; a roaming link resends them after
redial only when the welcome identifies the same conversation. A changed
conversation forgets the old snapshot and ends its calls. When another window
starts a new conversation or opens another one in the holder, every
connection's sets for the old conversation are dropped and its calls end, so
none reach the replacement. A returning owner's
random token moves its sets to the replacement connection even while the old
connection remains attached; other owners still face collision checks. A
conversation returning to this engine uses the registry directly.
If another computer holds the chat (`Location.Here == false`), attachment still
validates and stores the sets without opening the conversation. They apply
when this engine runs it again after "Continue here" or take, without a second
`agents.tools_set`.

| method | params | result |
|---|---|---|
| `agents.tools_set` | `{agent, set, instructions?, deadline_ms?, tools?: [{name, description, input_schema, category}]}` | `{agent, set, tools: [name, ...]}` |
| `agents.tool_result` | `{call, result: <any JSON>}` or `{call, error: <text>}` | `{accepted: true}` or `{accepted: false}` |

`agents.tools_set` replaces that `agent` + `set` whole; other sets remain.
Omitted `tools` or `tools: []` removes only that set and returns `tools: []`.
An agent holds at most 4 sets, 32 tools per set and 64 tools total. All validation
is atomic: a refusal leaves every set unchanged.

- `set` matches `^[a-z][a-z0-9_.-]{0,63}$`.
- `name` matches `^[a-z][a-z0-9_]{0,63}$`, unique within and across the agent's sets.
- `description` is 1–2048 bytes. `input_schema` is a JSON object whose `type`
  is `"object"`, at most 16 KiB. Schema validation of call arguments is the app's job.
- `category` is `read`, `edit` or `create` and supplies this conversation's tool
  category. Reading-only contexts refuse edits and creations. Ordinary tool
  approval rules apply; attachment is not approval.
- `instructions` is at most 4096 bytes per set and may be empty. It appears in a
  section headed `Tools from the app: <set>`. A caller-supplied system page is
  preserved and receives no section. Ordinary conversations gain no text.
- `deadline_ms` is 0 (the default 30000) or 1000–120000.

Invalid fields, aggregate limits, duplicates and built-in tool names answer
`bad_params`; a collision message names the tool. Collision checks include the
live belt and all classified engine tools. A built-in arriving later wins and
the colliding client tool leaves the belt. No model request has duplicate names.
Unknown agents answer `not_found`. A joined holder without forwarding support
answers `bad_scope`: `client tools need a conversation this engine runs`.
Holder refusals answer `bad_params` with the holder's message; a failed or timed
out link answers `unreachable`, leaving the app registry unchanged for retry.
Different remote connections keep separate sets. The aggregate limits count
all of them, tool-name collisions are refused atomically, and only the
connection that owns a set can receive or answer its calls.
Tools and instructions update at the next step boundary, with client tools at
the tail after all built-ins.

| event | data |
|---|---|
| `agents.tool_call` | `{agent, turn, call, turn_call, source_message_id?, set, name, args: <JSON object>, deadline_ms}` |

`source_message_id` names the message the running turn answers: the same string
as `Entry.message_id` on that message's chat entry in `agents.read` (and in
`entry.added` when present). It is captured when the turn starts, never changed
by a mid-turn steer or note, and survives journal restarts and call replays.
It is absent when no message can be named exactly. A stopped answer reuses its
recorded message id. Turns the engine starts itself, including ordinary session
wakes, mixed batches and a carry-on after a quit or close, carry none.
With `agents.client_tools.source` advertised,
an absent field means no such message, rather than an older engine.

One model call emits exactly one `agents.tool_call`. `turn` is the engine's
process-local conversation counter, which resets after restart;
`turn_call` matches `turn.tool.call`. `call` is `ct_` followed by 64 lowercase
hex digits. It is a hash of the whole call: the agent, the provider call id, the
set, the tool name and the exact argument bytes. The same call dispatched again
keeps its `call`, including after an engine restart. A provider call id alone
can repeat: Kimi-family models write their own `name:index` ids, which repeat
after `agents.rewind` or compaction, and a faulty server can repeat any id. So a
reused provider id with another tool or other arguments is a new call with its
own `call` and its own event. Without a provider id the engine mints a random
`call`, which no later launch repeats. A concurrent redispatch joins the
pending wait and emits no second event. A settled redispatch returns the saved
answer without an event for 10 minutes, subject to a maximum of 1024 saved
answers per connection. Non-object model arguments become an invalid-arguments
error result without an event.

`agents.tool_result` requires exactly one of `result` and `error`. `result`
accepts any JSON, including `null`, and reaches the model as compact JSON text,
cut at 64 KiB with a plain dropped-byte marker. `error` must be a nonempty string
of at most 4096 bytes and becomes an error tool result:
`<set> could not do <name>: <text>`. Invalid answers are `bad_params`.
A pending answer returns `accepted: true`; unknown, late or duplicate ids return
`accepted: false` without an error or any other effect.

Connection end (EOF, shutdown or context cancellation) disconnects the registry
before conversations close: all sets are dropped and all pending calls settle
immediately. These failures reach the model as error tool results, with no
engine retry.

For forwarded calls, a disconnect observed by the holder immediately removes
that connection's sets and settles its waits. A link loss the holder cannot
observe ends at the set's `deadline_ms`. The app drops the pending entry when
its link ends or the holder reports that the call ended; later results return
`accepted: false`. Failure text is:

- A stale call after removal or disconnection:
  `client_unavailable: the app that provides <name> is not connected; nothing was done.`
- Disconnection during a call:
  `client_unavailable: the app that provides <name> disconnected before answering; the outcome is unknown, so check before trying again.`
- Deadline:
  `client_timeout: the app that provides <name> did not answer within <n>s; the outcome is unknown, so check before trying again.`
- Turn cancellation: the turn ended before the app answered. The pending entry
  is dropped immediately and later answers return `accepted: false`.

## asks methods

| method | params | result |
|---|---|---|
| `asks.answer` | `{agent, answers, batch_item, id, later, option, scope, text, why, you_decide}` | `Empty` |
| `asks.answer_batch` | `{agent, id, rev, client_id, rows, why?}` | `ApprovalBatchResult` |
| `asks.answer_secret` | `{agent, id, secret}` | `Empty` |
| `asks.context` | `{agent?, askId, text?}` | `factory.AfiAskContext` |
| `asks.defer` | `in.askAt` | `AskResult` |
| `asks.hold` | `{agent, id}` | `Empty` |
| `asks.list` | `in.AgentParams` | `AsksResult` |
| `asks.shown` | `in.askAt` | `AskResult` |

An ask with several separate questions carries `questions: [{id, question,
options?: [{id, label, recommended?, detail?}], allow_other, optional?}]`, one
row each. `asks.answer {agent, id, answers: {<question id>: <option id or
words>}}` answers them together: words go only to a question with
`allow_other: true`, and only an `optional` question may be left out (it is
left to the agent). `you_decide` takes each recommended answer and leaves the
rest to the agent; `later` is unchanged.

`asks.context {agent?, askId, text?}` (hello feature `asks-context`) is Catch
me up for one ask: `{askId, line, happened, why, outcomes: [{answer, effects}],
sources: [{kind: "message", id, label, at}], since, sinceKnown, model, costUSD,
cached, generatedAt}`, written by one `deepseek/deepseek-v4.1-flash` call
through the person's OpenRouter connection under a small price ceiling and
recorded in spend. `outcomes` covers every option, then `Later` and, on a
question, `Let agent decide`. `askId` is an `asks.list` id, or a stable id the
app made for a card with none (`inline:<hash>`), summarized from `text` alone:
the card's visible words, at most 4096 bytes, read as untrusted data. The
summary is kept per ask id, so a second call answers `cached: true` and
`costUSD: 0`. A refusal is `ask_context` with `detail.reason` `no_key`,
`no_ask`, `answered`, `too_costly` or `failed`; the ask itself is never
touched.

An ask whose answer is a credential carries `secret: {placeholder?, keeps_for_s?}`.
The app draws one masked box, never shows the value back, and sends it with
`asks.answer_secret`, a method of its own so a wire trace drops `secret` by name.
`bad_params` refuses an ask without `secret` and an empty value; to say no, answer
the ask's Decline option with `asks.answer`, which refuses any `text` on a
secret ask (`bad_params`) and so never carries the value. `keeps_for_s` is how long the engine
keeps the value in a private file the agent's commands read (the model's own
`request_secret`); absent, the value goes to its lane (a connection's key).

A permission ask can carry `crew_reach: {kind, to: [{handle?, crew?}],
text?}` (owner, 2026-12-21). An agent kept off this computer
(`app_tools_only` or `off_computer`) raises it before a crew verb hands words
to a crew member the person started themselves, which has neither mark and
can use this computer: `team_send` (`kind` `note` or `directive`),
`team_post` (`post`), `team_decide` (`answer`), `team_escalate`
(`escalation`) and `team_raise` (`conflict`), and before `team_read` reads
such a member's conversation (`read`, with no `text`). `to` names each such
member with the crew it manages or is in; `text` is the exact words, whole.
Members a kept agent starts carry its mark and are never asked about. The
ask's `title` says what and to whom (`Send this to @web in harbor?`, `Read
@web's conversation in harbor?`) and `detail` why. Its options are
`allow_once` and `deny` alone, with no `scopes`, `always_ask` or `outside`:
nothing is saved and the next delivery asks again. `allow_once` delivers it
once; `deny` delivers nothing and tells the agent plainly that the person
said no. If, after the yes, the delivery would reach a member that can use
this computer and was not on the ask (one that joined while the person
decided), nothing is delivered and the agent is told to try again, which asks
again. With nobody to ask, nothing is delivered. The engine reads each
member's marks from the app's state file when it asks; a mark it cannot read
counts as a member that can use this computer. A question such an agent asks
with `ask` goes to the person rather than up to a crew manager that can use
this computer.

The waiting event a crew manager that can use this computer reads of such an
agent says only that it is waiting on the person, never the question's words.
A kept manager's `team_start` of `kind` `team` that moves in a member that can
use this computer raises the ask first (`kind` `note`, `text` the note the
moved members read, which carries the new team's name and the brief's first
line); `deny` makes no team. The team the members left reads only that each
moved to a new team, never the name a kept manager chose. `team_start` refuses
a team name over 60 characters for every manager, and move lines cut a longer
name. An ask carrying `crew_reach` is answered only through a surface that
shows it: no line left in the session folder's answers file settles it,
whatever kind, ref or sender the line names. `use_service` with an id nobody has lists only the accounts such an agent
may reach.

A crew manager that can use this computer reads a kept member's question in
neither its digest nor `team_status`: they say the member is asking the person
in the app. A member whose mark cannot be read counts as kept there, and with
no app in the engine's process the app's state file speaks for the marks. The
name of a team a kept agent made is not drawn for such a manager either: a
member of its crew that reports to that team reads `reports to another team`.
A member moved into a crew (`members.move`) joins it then, with no
start line, and reads nothing sent there before. A line to one member reaches
the member it was sent to, under whatever handle it has when the line is read.

Review round 6 put every word of team text that reaches a conversation that
can use this computer through one door, whoever manages the crew: delivered
lines, the digest and `team_status` (members, traffic, what waits on it, a
packet's question, options, context, recommendation and trail), the role
note's roster, refusals that name where a member reports, team names, start
briefs, escalations and wake text. Words a conversation kept off this computer
wrote, or one whose mark cannot be read, read as not shown unless the person
approved those exact words on a `crew_reach` card, and nothing sent before the
reader joined is shown; a conversation the person makes manager of a kept crew
reads its traffic and open questions only so. The engine keeps a digest of
each approved text in the profile's `teams/carded.txt`. A `team_escalate`
card's `text` is the packet's whole words (its question, each party's context,
its options, its recommendation and earlier hops) with the reason, and a packet
changed while the person decided is not sent. A traffic line to several
members carries `to_keys`, one conversation key per handle, and reaches each
member it was written to by key; a codeaf line quoting a member's words
carries `words_by`, that member's key. A start reaches only the member started
for it. A start line its writer no longer manages when the app reads it is not
carried out, and the writer is told. The maker of a team that is in no team now
is read by its own marks. `team_read` of a kept member's conversation by a
manager that can use this computer is an open owner decision and unchanged.

## attachments methods

| method | params | result |
|---|---|---|
| `attachments.add` | `{agent, kind, path, text, url}` | `AttachmentResult` |
| `attachments.remove` | `{agent, id}` | `Empty` |

## autonomy methods

| method | params | result |
|---|---|---|
| `autonomy.get` | `in.AgentParams` | `AutonomyResult` |
| `autonomy.set` | `in.AutonomySetParams` | `AutonomyResult` |

## branches methods

| method | params | result |
|---|---|---|
| `branches.land` | `in.BranchLandQuery` | `BranchLanded` |
| `branches.land.plan` | `in.BranchLandPlanQuery` | `BranchLandPlan` |
| `branches.list` | `in.BranchesQuery` | `BranchesResult` |

## cache methods

| method | params | result |
|---|---|---|
| `cache.clean` | `in.CacheCleanParams` | `CacheCleanResult` |
| `cache.status` | `{}` | `CacheStatus` |

## caps methods

| method | params | result |
|---|---|---|
| `caps.raise` | `in.CapRaise` | `Empty` |

## checkout methods

| method | params | result |
|---|---|---|
| `checkout.diff` | `in.CheckoutPathQuery` | `CheckoutDiffResult` |
| `checkout.locate` | `in.CheckoutPathQuery` | `CheckoutLocation` |
| `checkout.read` | `in.CheckoutReadQuery` | `CheckoutReadResult` |
| `checkout.status` | `in.CheckoutQuery` | `CheckoutStatus` |

With hello feature `checkout.read`, the method `checkout.read {agent, repo, revision, path}` reads the whole UTF-8 working
file for one displayed status row, within the checkout read limits (up to
1 MiB). It returns `{repo, revision, path, text}` and uses the same checkout
authorization and row lookup as `checkout.diff`. Take the canonical
`repo` from the diff or locate answer. A moved status or mismatched repo
returns `conflict` with reason `stale_revision`. Deleted, unsupported and
unsafe rows, configured filters, binary files and oversized files are refused.
As with the diff, a status revision identifies the displayed status, including
the index and HEAD facts. Edits to an already modified working file can retain
the same status revision. The read confirms current status and file stability
before returning text.

## collections methods

| method | params | result |
|---|---|---|
| `collections.add` | `{id, refs}` | `CollectionAddResult` |
| `collections.create` | `{name}` | `CollectionResult` |
| `collections.delete` | `in.IDParams` | `Empty` |
| `collections.duplicate` | `in.collectionNameParams` | `CollectionResult` |
| `collections.expand` | `in.collectionBoundParams` | `CollectionExpandResult` |
| `collections.list` | `{after, holds, limit}` | `CollectionsResult` |
| `collections.open` | `in.collectionOpenParams` | `CollectionOpenResult` |
| `collections.relink` | `{from, id, to}` | `CollectionRelinkResult` |
| `collections.remove` | `{id, refs}` | `CollectionRemoveResult` |
| `collections.rename` | `in.collectionNameParams` | `CollectionResult` |

## competence methods

| method | params | result |
|---|---|---|
| `competence.evidence` | `in.CompetenceEvidenceParams` | `CompetenceEvidence` |
| `competence.grid` | `in.CompetenceGridParams` | `CompetenceGrid` |
| `competence.map` | `in.CompetenceMapParams` | `CompetenceMap` |

Hello `competence.grid` adds `competence.grid {models, scope?}`. It reads one to
eight distinct exact model ids under one scope, each exactly as `competence.map`
reads it, and returns `{maps}` in the order asked. One call replaces the good-at
grid's per-model reads.

`counts.unchecked` counts new recorded completed results without conclusive
checks for the requested model and scope, independent of pagination and outcome
filters. It leaves the checked counts, evidence rows and competence classes
alone. An unchecked-only cell can answer with no checked rows.

## crews methods

| method | params | result |
|---|---|---|
| `crews.archive` | `in.crewID` | `crewResult` |
| `crews.archived` | `{}` | `CrewsResult` |
| `crews.close` | `in.crewID` | `Empty` |
| `crews.create` | `in.CrewCreate` | `crewResult` |
| `crews.decide` | `{option, packet, reason, text}` | `DecisionResult` |
| `crews.decisions` | `{all, id}` | `DecisionsResult` |
| `crews.defaults` | `{}` | `DefaultsResult` |
| `crews.delete` | `in.crewID` | `IDsResult` |
| `crews.get` | `in.crewID` | `crewResult` |
| `crews.items` | `in.crewID` | `ItemsResult` |
| `crews.link` | `{id, kind, ref, title}` | `ItemResult` |
| `crews.list` | `{closed}` | `CrewsResult` |
| `crews.log` | `{after, id, limit}` | `LinesCursorResult` |
| `crews.log.at` | `in.LogAnchorAsk` | `{anchor}` |
| `crews.manager` | `{agent, id}` | `crewResult` |
| `crews.message` | `in.CrewMessage` | `EntryResult` |
| `crews.move` | `{ids, parent}` | `Empty` |
| `crews.organize` | `in.OrganizeAsk` | `OrganizeReply` |
| `crews.organize.apply` | `in.OrgOrganizeApplyParams` | `api.OrgOrganizeApplied` |
| `crews.organize` (files pass) | `{pass:"files", connection, source, source_rev, files, revisions, to?, destination_rev?, folder?}` | `{file_moves: {source, to, source_rev, destination_rev, folder, usd: 0, files}}` |
| `crews.organize_apply` | Same file selection and revisions, with `confirmed:true` | `{files:[destination rows], receipts:[{source_file, file, rev, action}]}` |
| `crews.organize_suggest_quote` | `in.organizeSuggestParams` | `api.OrganizeSuggestQuote` |
| `crews.organize_suggest` | `in.organizeSuggestParams` | `api.OrganizeSuggestions` |
| `crews.organize_output_get` | `{connection, id, file}` | `{ws, file}` source address, when readable |
| `crews.overview` | `in.OverviewAsk` | `Overview` |
| `crews.people` | `in.crewID` | `CrewPeople` |
| `crews.share` | `in.CrewShareParams` | `CrewShared` |
| `crews.propose` | `{agent}` | `Empty` |
| `crews.reopen` | `in.crewID` | `crewResult` |
| `crews.root.start` | `in.RootStartAsk` | `RootStartResult` |
| `crews.set_default` | `{key, value}` | `DefaultsResult` |
| `crews.unlink` | `{id, item}` | `Empty` |
| `crews.update` | `in.CrewUpdate` | `crewResult` |
| `crews.wrap_up` | `{id, text}` | `Empty` |

Hello feature `crews.people`: `crews.people {id}` answers `{people: [{you?, handle?,
agent?, connection?, share?, at?}]}`, the owner (`you: true`) first, then each copy
shared from one of the crew's conversations (present or former), newest first,
from the engine's own record of `factory.org_local_conversation_share` calls. A
crew lives on this computer, so nobody else sees it live; a revoked copy stays
listed until `factory.org_conversation_share_list` says `revoked_at`.
`crews.share {connection, id, recipient}` shares a copy of each present
conversation with one person, answering `{shares: [ConversationShare]}`; it stops
at the first refusal, and the shares made before it stand.

`crews.organize {pass: "folders"}` stays free. A model request
`{pass: "model"}` returns `estimate?: {model, usd, approval, expires_at}`
before contacting the naming model. If the person approves, send
`{pass: "model", approval}` to run on the quoted model and get suggestions
and the recorded charge when available. The approval can be used once within
two minutes and is bound to the offered inputs. A price change or unknown price
requires a fresh estimate. A hosted engine must support priced proposals.

The organization files pass is free and validates a selected batch against both
workstream revisions and every file revision. With no destination supplied, it
can suggest one whose full name appears in every selected file name. Apply
requires the reviewed destination explicitly and repeats those checks in the
same transaction that moves the files. Chat-origin files stay at their source
and receive an opaque shortcut at the destination. The shortcut resolves only
for a reader of both workstreams. Canvas placement and imported source records
move in the same transaction as their selected file rows. Canvas moves require
permission to manage the canvas. An imported chat reference receives the same
protected shortcut as a chat output.

## deliverables methods

| method | params | result |
|---|---|---|
| `deliverables.count` | `in.DeliverablesQuery` | `DeliverablesCount` |
| `deliverables.get` | `{agent, id}` | `Deliverable` |
| `deliverables.keep` | `{agent, dir, expect_version, id, name}` | `Deliverable` |
| `deliverables.list` | `in.DeliverablesQuery` | `DeliverablesPage` |
| `deliverables.read` | `{agent, id, max_bytes, version}` | `DeliverableText` |
| `deliverables.remove` | `{agent, id}` | `Empty` |
| `deliverables.snapshot` | `{agent, path, process, url}` | `Deliverable` |

## chats methods

| method | params | result |
|---|---|---|
| `chats.list` | `{}` | `ChatsResult` |
| `chats.live_keyboard` | `ChatLiveKeyboardParams` | `ChatLiveKeyboardResult` |
| `chats.start` | `ChatStartParams` | `ChatStartResult` |
| `chats.create` | `ChatStartParams` | `ChatStartResult` |
| `chats.open_live` | `ChatOpenLiveParams` | `ChatOpenLiveResult` |
| `chats.read` | `ChatReadParams` | `ChatReadResult` |
| `chats.preview` | `{cell}` | `{last_user?: string, last_assistant?: string}` |
| `chats.send` | `ChatSendParams` | `ChatSendResult` |

## pair methods

| method | params | result |
|---|---|---|
| `pair.start` | `in.PairStartParams` | `PairResult` |
| `pair.get` | `in.PairGetParams` | `PairGetResult` |
| `pair.answer` | `in.PairAnswerParams` | `PairResult` |
| `pair.cancel` | `in.IDParams` | `PairResult` |

## devices methods

| method | params | result |
|---|---|---|
| `devices.list` | `in.DeviceListParams` | `DevicesResult` |
| `devices.permit` | `in.DevicePermitParams` | `DevicePermitResult` |
| `devices.remove` | `in.DeviceRemoveParams` | `DeviceRemoveResult` |
| `devices.rename` | `in.DeviceRenameParams` | `DeviceRenameResult` |
| `devices.chat_share` | `in.DeviceChatShareParams` | `DeviceChatSharesResult` with the updated chat shares |
| `devices.chat_shares` | `in.DeviceChatSharesParams` | `DeviceChatSharesResult` for one chat |

## invites methods

| method | params | result |
|---|---|---|
| `invites.inbox` | `{}` | `InviteInboxResult` with current invite states and the open count |
| `invites.inbox_add` | `{link}` | `InviteInboxRow` for a link saved on this computer |
| `invites.inbox_remove` | `{link}` | `Empty` after forgetting the link on this computer |

## clients methods

A computer that serves paired phones announces `clients.manage` in `hello.features`; one that does not refuses these methods as unknown. A phone is listed by its device id, its name, the methods and reads it was enrolled for and whether it is paused, never with a key or a secret. Pairing a phone is not a method here: it goes through the pairing link a person approves.

| method | params | result |
|---|---|---|
| `clients.list` | `{}` | `{clients: PairedClient[]}` |
| `clients.pause` | `{id, paused}` | `{}` |
| `clients.unpair` | `{id}` | `{}` |

## factory methods

| method | params | result |
|---|---|---|
| `factory.access_cancel` | `in.FactoryAccessParams` | `FactoryAccess` |
| `factory.access_decline` | `in.FactoryAccessParams` | `FactoryAccess` after declining an invite |
| `factory.access_check` | `in.FactoryAccessParams` | `FactoryAccess` |
| `factory.access_sign_in` | `in.FactoryAccessParams` | `FactoryAccess` |
| `factory.access_sign_up` | `in.FactoryAccessSignUpParams` | `FactoryAccess` |
| `factory.access_reset` | `in.FactoryAccessResetParams` | `FactoryAccess` |
| `factory.password_sign_in` | `in.FactoryPasswordSignInParams` | `FactoryPasswordSignedIn` |
| `factory.password_change` | `in.FactoryPasswordChangeParams` | `Empty` |
| `factory.passkey_start` | `in.FactoryPasskeyStartParams` | `FactoryPasskeyStarted` |
| `factory.passkey_poll` | `in.FactoryPasskeyPollParams` | `FactoryPasskeyPolled` |
| `factory.passkey_cancel` | `in.FactoryPasskeyPollParams` | `Empty` |
| `factory.passkey_list` | `in.FactoryPasskeyListParams` | `FactoryPasskeyList` |
| `factory.passkey_remove` | `in.FactoryPasskeyRemoveParams` | `Empty` |
| `factory.password_confirm` | `in.FactoryPasswordConfirmParams` | `Empty` |
| `factory.activity` | `in.FactoryActivityParams` | `FactoryActivity` |
| `factory.attach` | `in.FactoryAttachParams` | `FactoryConnection` |
| `factory.capabilities` | `in.FactoryCapabilitiesParams` | `FactoryCapabilities` |
| `factory.intake_add` | `in.FactoryIntakeParams` | `inbox.Result` |
| `factory.features` | `in.FactoryRef` | `FactoryFeatures` |
| `factory.teams` | `in.OrgConn` | `OrgTeams` |
| `org.teams.teammates` | `{connection, team}` | `{people: [{handle, name?, evidence?: {shared_threads, shared_tickets, last_at}}]}` |
| `org.teams.suggest` | `in.OrgConn` | `{suggestions: [{name, people, projects, evidence: [{project, person, role}], collaboration?: [{people, shared_threads, shared_tickets, last_at}]}]}` |
| `org.references.summary` | `{connection, kind, id, workstream?, task?, chat?}` | `{kind, id, title, workstream?, task?, state?, step?, due?, owner?, doer?, updated_at?, updated_by?, local_time?, open_asks?, options?, progress?, repo?, author?, excerpt?}` |
| `org.people.ask_summary` | `{connection, person, workstream?}` | `{asks: [{id, title, target: {workstream, task}, asked_at?}]}` |
| `afi.brief.quote` | `{connection, space, rev, timezone, daily_cap_usd, morning?, wrap?, write_through_day, notes_per_day}` | `AfiBriefQuote` |
| `afi.brief.configure` | Same settings and revision, with `quote_id` for active schedules | `AfiBriefQuote` with new revision |
| `afi.brief.get` | `{connection, space}` | `AfiBriefQuote` and current day's `entries` |
| `afi.brief.preview_quote` | `{connection, space, timezone, tone, brief_length}` | `AfiBriefPreviewQuote` (no spend) |
| `afi.brief.preview` | `{connection, space, timezone, tone, brief_length, quote_id}` | `AfiBriefPreview` |
| `afi.brief.preview_last` | `{connection, space}` | `AfiBriefPreview` (404 before the first) |
| `afi.today.quote` | `{connection, space, timezone, date, rev}` | `AfiCaptureQuote` |
| `afi.today.capture` | `{connection, space, timezone, date, rev, quote_id}` | `AfiToday` with the new revision and Factory job references |
| `afi.today.list` | `{connection, space, timezone, date?}` | `{days: AfiToday[]}` |
| `afi.today.get` | `{connection, space, timezone, date}` | `AfiToday` |
| `afi.glance` | `{connection, timezone}` | `AfiGlance` |
| `afi.sources.connect` | `{connection, space, source, rev}` | `{url, expires_at}` |
| `afi.sources.connect_finish` | `{connection, space, source, rev, receipt}` | `AfiConnection` |
| `afi.sources.revoke` | `{connection, space, source, rev, connection_id}` | `AfiConnection` tombstone |
| `afi.sources.list` | `{connection, space}` | `{sources: AfiSource[]}` |
| `afi.sources.configure` | `{connection, space, source, rev, watch, repositories?, mention_filters?, connection_id?, slack_filters?, timezone?}` | `AfiSource` |
| `afi.sources.snapshot` | `{connection, space}` | `{sources: AfiSource[]}` |
| `org.messages.start`, `org.messages.send` | `{connection, recipient, text, revision, mentions?}` | `{revision, message}` |
| `org.messages.read` | `{connection, recipient, cursor?}` | `{peer, revision, messages, next_cursor?}` |
| `org.messages.mentions` | `{connection, cursor?}` | `{notifications: [{cursor, message_id, sender}], next_cursor?}` |
| `org.agents.reachable` | `{connection}` | `{agents: OrgAgent[]}`: the organization's agents the caller may chat with from their space (hello `org.agents.ask`) |
| `org.agents.ask` | `{connection, agent, text, place: {kind: "canvas", id, name, frame?, node?}, tz?}` | `{workstream, chat, turn, agent: {id, name}}` (hello `org.agents.ask`) |
| `links.policy` | `{connection}` | `{external_link_previews, external_link_previews_rev}` |
| `links.policy.set` | `{connection, external_link_previews, external_link_previews_rev}` | `{external_link_previews, external_link_previews_rev}` (operator only) |
| `links.unfurl` | `{connection, url, consent_site}` | `{resolved_url, provider_key, title, description, metadata: {site}}` |
| `links.unfurl_local` | `{url, consent_site}` | `factory.OrgLinkPreview` for a Personal chat link |
| `links.unfurl.dismiss` | `{connection, recipient, message, revision}` | Updated direct message with `unfurl_dismissed: true` |
| `links.unfurl.dismiss_agent` | `{connection, workstream, chat?, turn, revision}` | `{turn, revision, unfurl_dismissed}` |
| `org.people.mention_candidates` | `{connection, query?, recipient?}` | `{people: [{handle, name?}]}` |
| `org.people.search` | `{connection, query, workstream?}` | `{people: [{handle, name, presence, time_zone, local_time, related}], truncated?}` |
| `org.people.time_zone_get` | `{connection}` | `{time_zone, rev}` |
| `org.people.time_zone_set` | `{connection, time_zone, rev}` | `{time_zone, rev}` for the signed-in member |
| `org.identity_links.list` | `{connection, person}` | `{links: IdentityLink[]}`; the person or the operator (hello `org.identity_links`) |
| `org.identity_links.start` | `{connection, person, provider}` | `{link: IdentityLink, code}`; the person only, `provider` is `slack` |
| `org.identity_links.confirm` | `{connection, person, id}` | `IdentityLink` with `state: "linked"`; the person only, after the code arrived |
| `org.identity_links.revoke` | `{connection, person, id}` | `Empty`; the person or the operator |
| `factory.team_create` | `in.OrgTeamCreateParams` | `OrgTeam` |
| `factory.team_rename` | `in.OrgTeamRenameParams` | `OrgTeam` |
| `factory.team_delete` | `in.OrgTeamParams` | `Empty` |
| `factory.team_member_add` | `in.OrgTeamMemberParams` | `OrgTeam` |
| `factory.team_member_remove` | `in.OrgTeamMemberParams` | `OrgTeam` |
| `factory.team_set_lead` | `in.OrgTeamLeadParams` | `OrgTeam` |
| `factory.team_lead_set` | `in.OrgTeamLeadParams` | `OrgTeam` |
| `factory.team_intake_set` | `in.OrgTeamIntakeParams` | `OrgTeam` |
| `factory.team_request` | `in.OrgTeamRequestParams` | `OrgRequestSent` |
| `factory.team_order_runs` | `in.OrgTeamOrderRunsParams` | `OrgTeamOrderRuns` |
| `factory.org_setup_feed` | `in.OrgSetupFeedParams` | `OrgSetupFeed` |
| `factory.org_activity` | `{connection, before?, before_id?}` | `ActivityFeed` |
| `factory.org_activity_update` | `{connection, notices?, read?}` | `Empty` |
| `factory.org_inbox_marks` | `{connection, since?}` | `InboxMarks` |
| `factory.org_inbox_marks_set` | `{connection, marks}` | `InboxMarks` |
| `factory.inbox_marks` | `{since?}` | `InboxMarks` |
| `factory.inbox_marks_set` | `{marks}` | `InboxMarks` |
| `factory.org_workstreams` | `in.OrgWorkstreamsParams` | `OrgWorkstreams` |
| `factory.org_workstream` | `in.OrgWorkstreamParams` | `OrgWorkstream` |
| `factory.org_workstream_create` | `in.OrgWorkstreamCreateParams` | `OrgWorkstream` |
| `factory.org_workstream_update` | `in.OrgWorkstreamUpdateParams` | `OrgWorkstream` |
| `project.move` | `in.orgProjectMoveParams` | `OrgWorkstream` |
| `project.templates.list` | `in.projectTemplatesListParams` | `api.ProjectTemplates` |
| `project.templates.save` | `in.projectTemplateSaveParams` | `factory.ProjectTemplate` |
| `project.templates.apply` | `in.projectTemplateApplyParams` | `api.ProjectTemplateResult` |
| `project.settings_get` | `in.OrgWorkstreamParams` | `OrgWorkstream` |
| `project.agent_read_scope` | `in.projectAgentScopeParams` | `ProjectAgentReadScope` |
| `project.task_context` | `in.OrgWorkstreamParams` | `api.ProjectTaskContext` |
| `project.factory_policy` | `in.projectFactoryPolicyParams` | `ProjectFactoryPolicy` |
| `project.factory_proofs` | `in.OrgWorkstreamParams` | `ProjectFactoryProofs` |
| `limits.scope_get` | `in.scopeLimitParams` | `ScopeLimit` |
| `limits.scope_set` | `in.scopeLimitSetParams` | `ScopeLimit` |
| `workstream.appearance.set` | `in.WorkstreamAppearanceSetParams` | `OrgWorkstream` |
| `factory.org_workstream_delete` | `in.OrgWorkstreamParams` | `Empty` |
| `factory.org_workstream_owner` | `in.OrgWorkstreamOwnerParams` | `OrgWorkstream` |
| `factory.org_workstream_shares` | `in.OrgWorkstreamSharesParams` | `OrgWorkstreamShared` |
| `factory.org_workstream_share_preview` | `in.OrgWorkstreamSharePreviewParams` | `OrgSharePreview` |
| `factory.org_workstream_import` | `in.OrgWorkstreamImportParams` | `OrgWorkstream` |
| `factory.org_workstream_archive_keep` | `in.OrgWorkstreamParams` | `OrgArchiveKeep` |
| `factory.org_workstream_fold` | `in.OrgWorkstreamParams` | `OrgWorkstreamFolded` |
| `factory.org_presence` | `in.OrgPresenceParams` | `OrgPresence` |
| `factory.org_workstream_activity` | `in.OrgActivityParams` | `OrgActivity` |
| `factory.org_doc_read` | `in.OrgDocParams` | `OrgDocState` |
| `factory.org_doc_send` | `in.OrgDocSendParams` | `OrgDocUpdated` |
| `factory.org_doc_snapshot` | `in.OrgDocSnapshotParams` | `OrgDocSnapshotKept` |
| `factory.org_doc_aware` | `in.OrgDocAwareParams` | `Empty` |
| `factory.org_doc_follow` | `in.OrgDocParams` | `Empty` |
| `factory.org_doc_unfollow` | `in.OrgDocParams` | `Empty` |
| `factory.org_workstream_page_create` | `in.OrgPageCreateParams` | `OrgWorkstream` |
| `factory.org_workstream_page_update` | `in.OrgPageUpdateParams` | `OrgWorkstream` |
| `factory.org_workstream_page_delete` | `in.OrgPageParams` | `OrgWorkstream` |
| `factory.org_workstream_page_versions` | `in.OrgPageParams` | `OrgPageVersions` |
| `factory.org_workstream_page_version` | `in.OrgPageVersionParams` | `OrgPageVersion` |
| `factory.org_workstream_page_snapshot` | `in.OrgPageSnapshotParams` | `OrgPageVersion` |
| `factory.org_workstream_page_restore` | `in.OrgPageRestoreParams` | `OrgPageVersion` |
| `factory.org_workstream_page_format` | `in.OrgPageFormatParams` | `OrgPageFormat` |
| `factory.org_workstream_plan_get` | `in.OrgWorkstreamParams` | `OrgWorkstreamPlan` |
| `factory.org_workstream_plan_set` | `in.OrgPlanSetParams` | `OrgWorkstreamPlan` |
| `factory.org_workstream_wakes` | `in.OrgWorkstreamParams` | `OrgWorkstreamWakes` |
| `factory.org_workstream_wake_add` | `in.OrgWakeAddParams` | `json.RawMessage` |
| `factory.org_workstream_wake_update` | `in.OrgWakeUpdateParams` | `json.RawMessage` |
| `factory.org_workstream_suggestions` | `in.OrgSuggestionsParams` | `OrgWorkstreamSuggestions` |
| `factory.org_workstream_suggestion_add` | `in.OrgSuggestionAddParams` | `json.RawMessage` |
| `factory.org_workstream_page_suggest` | `in.OrgPageSuggestParams` | `json.RawMessage` |
| `factory.org_workstream_suggestion_update` | `in.OrgSuggestionUpdateParams` | `json.RawMessage` |
| `factory.org_workstream_job_add` | `in.OrgWorkstreamJobParams` | `OrgWorkstream` |
| `factory.org_workstream_job_remove` | `in.OrgWorkstreamJobParams` | `OrgWorkstream` |
| `factory.org_workstream_unarchive` | `in.OrgWorkstreamParams` | `OrgWorkstream` |
| `factory.org_workstream_reopen` | `in.OrgWorkstreamParams` | `OrgWorkstream` |
| `factory.org_workstream_files` | `in.OrgFilesParams` | `OrgWorkstreamFiles` |
| `factory.org_workstream_file_create` | `in.OrgFileCreateParams` | `OrgWorkstreamFile` |
| `factory.org_workstream_file_update` | `in.OrgFileUpdateParams` | `OrgWorkstreamFile` |
| `factory.org_workstream_file_move` | `in.OrgFileMoveParams` | `OrgWorkstreamFiles` |
| `factory.org_workstream_file_delete` | `in.OrgFileParams` | `OrgWorkstreamFile` |
| `factory.org_workstream_file_restore` | `in.OrgFileParams` | `OrgWorkstreamFile` |
| `factory.org_workstream_file_content` | `in.OrgFileParams` | `OrgFileContent` |
| `factory.org_agent_runner` | `in.OrgConn` | `OrgAgentRunner` |
| `factory.org_agent_runner_set` | `in.OrgAgentRunnerSetParams` | `OrgAgentRunner` |
| `factory.org_workstream_drive` | `in.OrgWorkstreamParams` | `OrgWorkstreamDriver` |
| `factory.org_workstream_let_go` | `in.OrgWorkstreamParams` | `Empty` |
| `factory.org_workstream_spend` | `in.OrgWorkstreamSpendParams` | `OrgWorkstreamSpend` |
| `factory.org_keys` | `in.OrgConn` | `OrgKeys` |
| `factory.org_readiness` | `in.OrgConn` | `OrgReadiness` |
| `factory.org_key_set` | `in.OrgKeySetParams` | `OrgKey` |
| `factory.org_key_delete` | `in.OrgKeyParams` | `Empty` |
| `factory.org_scope` | `in.OrgConn` | `OrgScope` |
| `factory.org_models` | `in.OrgConn` | `OrgModels` |
| `factory.my_keys` | `in.OrgConn` | `MyKeys` |
| `factory.my_key_set` | `in.MyKeySetParams` | `Empty` |
| `factory.my_key_delete` | `in.MyKeyParams` | `Empty` |
| `factory.org_workstream_agent` | `in.OrgWorkstreamAgentParams` | `OrgWorkstreamAgent` |
| `factory.org_workstream_agent_send` | `in.OrgWorkstreamAgentSendParams` | `OrgWorkstreamAgent` |
| `factory.org_workstream_agent_send_estimate` | `in.OrgWorkstreamAgentEstimateParams` | `AgentMessageEstimate` |
| `factory.org_workstream_agent_cards_add` | `in.OrgAgentCardsAddParams` | `OrgWorkstreamAgent` |
| `factory.org_workstream_agent_stop` | `in.OrgWorkstreamAgentStopParams` | `OrgWorkstreamAgent` |
| `factory.org_create_local` | `in.OrgCreateLocalParams` | `OrgCreateLocalResult` |
| `factory.org_recover_owner` | `{factory}` | `Empty` |
| `factory.org_profile` | `in.OrgConn` | `OrgProfile` |
| `factory.org_factory_attach` | `in.OrgFactoryAttachParams` | `OrgProfile` |
| `factory.org_profile_set` | `in.OrgProfileSetParams` | `OrgProfile` |
| `factory.org_profile_appearance` | `in.OrgConn` | `json.RawMessage` |
| `factory.org_profile_appearance_set` | `{connection, screen_name, badge_hue}` | `json.RawMessage` |
| `factory.org_setup` | `in.OrgSetupParams` | `OrgSetupView` |
| `factory.org_setup_send` | `in.OrgSetupSendParams` | `OrgSetupView` |
| `factory.org_setup_stop` | `in.OrgConn` | `OrgSetupView` |
| `factory.org_setup_apply` | `in.OrgSetupApplyParams` | `OrgSetupApplied` |
| `factory.org_setup_by_hand` | `in.OrgConn` | `OrgProfile` |
| `factory.org_work_home_get` | `in.OrgConn` | `json.RawMessage` |
| `factory.org_workstream_overview_get` | `in.OrgTasksParams` | `json.RawMessage` |
| `factory.org_workstream_task_work` | `in.OrgTaskWorkParams` | `OrgTaskWork` |
| `factory.org_workstream_task_steer` | `in.OrgTaskSteerParams` | `OrgTaskWork` |
| `factory.org_work_chat_counts` | `in.OrgConn` | `{total, running}` |
| `factory.org_workstream_task_activity` | `in.OrgTasksParams` | `{tasks, activity?}` |
| `factory.org_workstream_chats` | `in.OrgWorkstreamParams` | `{chats, others, actions?, coding?}` |
| `factory.org_hosted_project` | `in.OrgHostedChatParams` | `{id, project}` |
| `factory.org_hosted_file` | `in.OrgHostedFileParams` | `{id, project}` |
| `factory.org_workstream_chat_new` | `in.OrgWorkstreamChatNew` | `{id, title, state, created_at, updated_at}` |
| `factory.org_chat_local_send` | `in.OrgChatLocalSendParams` | `OrgChatLocalResult` with a quote or the local agent for an approved message |
| `factory.org_chat_state_set` | `in.OrgChatStateParams` | `OrgChatState` after reporting a runner chat as working or idle |
| `org.chat_people` | `{connection, chat}` | `api.ResourcePeople` with the chat owner and people named by shares or live grants |
| `org.chat_mention` | `{connection, chat, message, mentions}` | `api.ChatMentionResult` listing who was told, already told or skipped |
| `org.chats.search` | `{connection, workstream, query}` | `api.OrgChatSearch` with hits in the caller’s own and explicitly shared project chats |
| `factory.org_workstream_chat_project` | `{connection, id, chat, name}` | `OrgWorkstream` |
| `factory.org_workstream_chat_always_off` | `{connection, id, chat, rev}` | `AgentChatAlwaysOff` |
| `factory.org_workstream_chat_delete` | `{connection, id, chat, confirm}` | `{deleted: true}` (hello `org_chat_delete`): deletes the caller's own chat for good, offered where its row in `factory.org_workstream_chats` says `actions.delete` (the caller's own, idle, not always on or linked to a runner, task or automation, and none of its tasks running, up next or waiting); `confirm` must be true (`bad_params`). The server answers `not_found` for a chat that is not the caller's there, `forbidden` when the caller may not manage it or the project is archived, and `conflict` while its tasks still need it, while it is linked or while it runs |
| `factory.org_workstream_chat_always_on` | `{connection, id, chat, name, instructions}` | `OrgAgent` |
| `factory.org_workstream_chat_crew` | `{connection, id, chat, name, instructions, helper}` | `OrgAgent` |
| `factory.org_myspace` | `in.OrgConn` | `{workstream, limit_usd, spent_usd, at_limit?}` |
| `factory.org_myspace_totals` | `in.OrgConn` | `{month, limit_usd, people}` |
| `factory.org_chat_payer` | `in.OrgChatPayerParams` | `ChatPayer` |
| `factory.org_spend_ledger` | `in.orgSpendLedgerParams` | `OrgSpendLedger` |
| `factory.org_factory_spend` | `in.orgFactorySpendParams` | `api.FactorySpend` |
| `factory.org_factory_spend_job` | `in.orgFactorySpendJobParams` | `api.FactoryJobSpend` |
| `factory.org_factory_spend_top` | `in.orgFactorySpendTopParams` | `api.FactoryTopSpend` |
| `factory.org_myspace_limit_set` | `in.OrgMySpaceLimitParams` | `{month, limit_usd, people}` |
| `factory.org_monthly_cap` | `in.OrgConn` | `OrgMonthlyCap` |
| `factory.org_monthly_cap_set` | `in.OrgMonthlyCapParams` | `OrgMonthlyCap` |
| `factory.org_policy` | `in.OrgConn` | the policy |
| `factory.org_policy_set` | `in.OrgPolicySetParams` | the saved policy |
| `factory.org_resource` | `in.OrgResourceParams` | one resource with the caller's `my_role` and `my_verbs` |
| `factory.org_grants` | `in.OrgResourceParams` | `{resource, grants}` |
| `factory.org_grant_add` | `in.OrgGrantParams` | the grant |
| `factory.org_grant_preview` | `in.OrgGrantParams` | `{gains, loses, audience_before, audience_after}` |
| `factory.org_grant_remove` | `in.OrgGrantRemoveParams` | `{}` |
| `factory.org_access_batch` | `in.OrgAccessBatchParams` | `{added, removed}` (hello `org_access_batch`) |
| `org.access.ask` | `{connection, kind, id, note?}` | `api.AccessAskSent` after asking for access from a reference |
| `org.access.asks` | `{connection}` | `api.AccessAskList` with the caller’s own asks and asks they can answer |
| `org.access.ask_close` | `{connection, ask}` | `Empty` after closing or withdrawing an ask |
| `factory.org_chat_move_preview` | `{connection, id, to}` | `ChatMovePreview` |
| `factory.org_chat_move_undo` | `{connection, token}` | `ChatMoveLocations` |
| `factory.org_move` | `in.OrgMoveParams` | `ResourceMoved` or `ChatMoveResult` for a guarded chat move |
| `factory.org_transcript` | `in.OrgTranscriptParams` | `{kind, id, state, seq, entries}` |
| `factory.org_conversation_share` | `in.OrgConversationShareParams` | `ConversationShare` |
| `factory.org_local_conversation_share` | `in.OrgLocalConversationShareParams` | `ConversationShare` |
| `factory.org_conversation_share_list` | `{connection, limit?, cursor?}` | `ConversationShareList` |
| `factory.org_conversation_share_read` | `in.OrgConversationShareID` | `ConversationShareView` |
| `factory.org_conversation_share_revoke` | `in.OrgConversationShareID` | `Empty` |
| `factory.org_agents` | `in.OrgConn` | `{agents}` |
| `factory.org_agent_new` | `in.OrgAgentNewParams` | the agent |
| `factory.org_agent_set` | `in.OrgAgentSetParams` | the agent |
| `factory.org_agent_delete` | `in.OrgAgentParams` | `{}` |
| `factory.org_agent_roster` | `in.OrgAgentRosterParams` | the agent |
| `factory.org_workstream_agent_list` | `in.OrgWorkstreamParams` | `{agents}` |
| `factory.org_workstream_agent_add` | `in.OrgWorkstreamAgentLink` | `{agents}` |
| `factory.org_workstream_agent_drop` | `in.OrgWorkstreamAgentLink` | `{agents}` |
| `factory.org_crews` | `in.OrgConn` | `{crews}` |
| `factory.org_crew` | `in.OrgCrewParams` | the crew |
| `factory.team_about_set` | `{connection, team, description, lead}` | the team (operator only) |
| `factory.org_team_activity` | `{connection, team, since?}` | `{events}` |
| `factory.org_workstream_order_run` | `{connection, ws, id, rev}` | `{order, task}` (steward only) |
| `skills.personal_read` | `{name}` | `{name, source, skill_md, files, more?}` |
| `factory.org_library` | `in.OrgConn` | `{pages}` |
| `org.library.questions` | `{connection, query?, timezone?, before?, limit?}` | `{questions: [{id, question, by, by_name?, asked_at}], truncated?, total, today, earlier, next?}` |
| `org.library.questions.publish` | `{connection, question}` | The published question |
| `org.library.questions.close` | `{connection, id}` | `Empty` (author or operator) |
| `factory.org_library_page` | `in.OrgLibraryPageParams` | the page |
| `factory.org_library_add` | `in.OrgLibraryAddParams` | the page |
| `factory.org_library_set` | `in.OrgLibrarySetParams` | the page |
| `factory.org_library_delete` | `in.OrgLibraryPageParams` | `{}` |
| `factory.org_workstream_tasks` | `in.OrgTasksParams` | `OrgTasks` |
| `factory.org_workstream_task` | `in.OrgTaskParams` | `json.RawMessage` |
| `factory.org_workstream_task_create` | `in.OrgTaskCreateParams` | `json.RawMessage` |
| `factory.org_workstream_task_update` | `in.OrgTaskUpdateParams` | `json.RawMessage` |
| `workstream.tasks.follow` | `in.orgTaskFollowParams` | `api.TaskFollowState` |
| `workstream.tasks.transfer` | `in.orgTaskTransferParams` | `json.RawMessage` |
| `workstream.tasks.transition` | `in.orgTaskTransitionParams` | `json.RawMessage` |
| `factory.job_retry_estimate` | `in.orgJobRetryParams` | `api.TaskRetryEstimate` |
| `factory.job_retry` | `in.orgJobRetryParams` | `json.RawMessage` |
| `workstream.tasks.retry_on_files` | `in.orgTaskRetryOnFilesParams` | `api.TaskRetryTriggerState` |
| `workstream.tasks.retry_estimate` | `in.orgTaskRetryParams` | `api.TaskRetryEstimate` |
| `workstream.tasks.retry` | `in.orgTaskRetryParams` | `api.TaskRetryResult` |
| `factory.org_workstream_task_answer` | `in.OrgTaskAnswerParams` | `json.RawMessage` |
| `factory.org_workstream_task_comment` | `in.OrgTaskCommentParams` | `json.RawMessage` |
| `factory.org_workstream_task_comment_estimate` | `in.OrgTaskCommentParams` | `TaskCommentEstimate` |
| `factory.org_task_place_transfer` | `in.orgTaskPlaceTransferParams` | `json.RawMessage` |
| `factory.org_workstream_task_events` | `in.OrgTaskParams` | `OrgTaskEvents` |
| `factory.org_workstream_tasks_start_all` | `in.OrgTasksStartAllParams` | `OrgTasks` |
| `factory.org_work` | `in.OrgConn` | `json.RawMessage` |
| `factory.org_work_set` | `in.OrgWorkSetParams` | `json.RawMessage` |
| `factory.org_workstreams_requestable` | `in.OrgConn` | `json.RawMessage` |
| `factory.org_workstream_request` | `in.OrgTaskRequestParams` | `json.RawMessage` |
| `factory.org_workstream_task_view` | `in.OrgTaskViewParams` | `json.RawMessage` |
| `factory.org_workstream_orders` | `in.OrgOrdersParams` | `json.RawMessage` |
| `factory.org_workstream_order_create` | `in.OrgOrderCreateParams` | `json.RawMessage` |
| `factory.org_workstream_order_update` | `in.OrgOrderUpdateParams` | `json.RawMessage` |
| `factory.org_orders.change` | `in.OrgOrderTrustParams` | `json.RawMessage` |
| `orders.events` | `in.OrgOrderParams` | `api.WorkstreamOrderEvents` |
| `orders.run_draft` | `in.OrgOrderRunDraftParams` | `api.OrderRunDraft` |
| `factory.org_workstream_order_delete` | `in.OrgOrderParams` | `Empty` |
| `factory.org_workstream_order_run` | `in.OrgOrderRunParams` | `json.RawMessage` |
| `factory.org_workstream_order_send_to_team` | `in.OrgOrderTeamSendParams` | `api.TeamStatusSent` |
| `factory.org_orders_said` | `in.OrgConn` | `api.OrdersSaid` |
| `factory.org_order_said_dismiss` | `in.OrgOrderSaidDismiss` | `api.OrderSaidLine` |
| `project.agent_pause` | `in.projectAgentPauseParams` | `api.ProjectAgentPause` |
| `factory.org_workstream_decision_withdraw` | `in.OrgDecisionParams` | `json.RawMessage` |
| `factory.org_workstream_decision_replace` | `in.OrgDecisionParams` | `json.RawMessage` |
| `factory.org_invites` | `in.OrgConn` | `json.RawMessage` |
| `org.invites.suggestions` | `{connection}` | `{connected, suggestions}` from the operator’s Slack member list |
| `factory.org_sessions` | `in.OrgConn` | `Sessions` |
| `factory.org_sessions_end_others` | `in.OrgConn` | `SignedOut` |
| `factory.org_invite_create` | `in.OrgInviteNewParams` | `json.RawMessage` |
| `factory.org_invite_resend` | `in.OrgInviteParams` | `json.RawMessage` |
| `org.teams.collections.list` | `in.OrgTeamParams` | `factory.OrgTeamCollections` |
| `org.teams.collections.read` | `in.OrgTeamCollectionRef` | `factory.OrgTeamCollection` |
| `org.teams.collections.create` | `in.OrgTeamCollectionWrite` | `factory.OrgTeamCollection` |
| `org.teams.collections.update` | `in.OrgTeamCollectionWrite` | `factory.OrgTeamCollection` |
| `org.teams.collections.delete` | `in.OrgTeamCollectionWrite` | `Empty` |
| `org.teams.resources_get` | `in.OrgTeamParams` | `factory.OrgTeamResources` |
| `org.teams.resources_set` | `in.OrgTeamResourcesSetParams` | `factory.OrgTeamResources` |
| `org.teams.spend` | `in.OrgTeamSpendParams` | `factory.OrgTeamSpend` |
| `org.teams.follow` | `in.OrgTeamFollowParams` | `factory.OrgTeamFollow` |
| `org.teams.limit` | `in.OrgTeamLimitParams` | `factory.OrgTeamLimit` when reading or setting the weekly limit |
| `org.teams.rules_get` | `in.OrgTeamParams` | `{team, monthly_limit_usd?, library_collection?, revision, set_by?, set_at?, month_spent_usd, can_edit}` with the team’s current rules |
| `org.teams.rules_set` | `in.OrgTeamRulesSetParams` | The same rules reply after saving the monthly limit and Library collection |
| `skills.org_catalog` | `in.OrgSkillsCatalogParams` | `api.OrgSkillCatalog` |
| `skills.read` | `in.OrgSkillReadParams` | `api.OrgSkill` |
| `skills.usage` | `in.OrgSkillUsageParams` | `api.OrgSkillUsage` |
| `skills.scope_set` | `in.OrgSkillScopeParams` | `factory.OrgSkillScope` |
| `factory.org_invite_copy` | `in.OrgInviteParams` | `api.InviteCopy` |
| `factory.org_person_sessions` | `in.OrgPersonSessionsParams` | `api.PersonSessions` |
| `factory.org_person_session_revoke` | `in.OrgPersonSessionRevokeParams` | `api.PersonSessionRevoked` |
| `factory.org_invite_withdraw` | `in.OrgInviteParams` | `json.RawMessage` |
| `factory.org_welcome` | `in.OrgConn` | `json.RawMessage` |
| `factory.org_welcome_seen` | `in.OrgConn` | `json.RawMessage` |
| `factory.org_person_remove` | `in.OrgPersonParams` | `json.RawMessage` |
| `factory.org_person_role` | `in.OrgPersonRoleParams` | `OrgPersonRole` |
| `factory.org_workstream_page_comments` | `in.OrgPageCommentsParams` | `OrgPageComments` |
| `factory.org_workstream_page_comment` | `in.OrgPageCommentParams` | `json.RawMessage` |
| `factory.org_workstream_page_comment_reply` | `in.OrgPageCommentReplyParams` | `json.RawMessage` |
| `factory.org_workstream_page_comment_resolve` | `in.OrgPageCommentResolveParams` | `json.RawMessage` |
| `factory.org_workstream_page_comment_seen` | `in.OrgPageCommentSeenParams` | `json.RawMessage` |
| `factory.org_workstream_page_comments_for_you` | `in.OrgTasksParams` | `OrgPageComments` |
| `factory.org_canvases` | `in.OrgConn` | `OrgCanvasList` |
| `factory.org_canvas_get` | `in.OrgCanvasParams` | `json.RawMessage` |
| `org.canvas.writer` | `in.OrgCanvasParams` | `{canvas, editable, writer?, draft}` for a canvas the caller may edit |
| `factory.org_canvas_create` | `in.OrgCanvasCreateParams` | `json.RawMessage` |
| `factory.org_canvas_update` | `in.OrgCanvasUpdateParams` | `json.RawMessage` |
| `factory.org_canvas_delete` | `in.OrgCanvasParams` | `Empty` |
| `factory.org_canvas_snapshot` | `in.OrgCanvasParams` | `json.RawMessage` |
| `factory.org_canvas_ops` | `in.OrgCanvasOpsParams` | `OrgCanvasOps` |
| `factory.org_canvas_apply` | `in.OrgCanvasApplyParams` | `OrgCanvasOps` |
| `factory.org_canvas_apply_checked` | `in.OrgCanvasApplyParams` | `OrgCanvasOps` |
| `factory.org_canvas_versions` | `in.OrgCanvasParams` | `OrgCanvasVersions` |
| `factory.org_canvas_version_create` | `in.OrgCanvasVersionParams` | `json.RawMessage` |
| `factory.org_canvas_restore` | `in.OrgCanvasRestoreParams` | `OrgCanvasOps` |
| `factory.org_canvas_marks` | `in.OrgCanvasParams` | `OrgCanvasMarks` |
| `factory.org_canvas_mark_create` | `in.OrgCanvasMarkParams` | `json.RawMessage` |
| `factory.org_canvas_shares` | `in.OrgCanvasSharesParams` | `json.RawMessage` |
| `factory.org_canvas_import` | `in.OrgCanvasImportParams` | `json.RawMessage` |
| `factory.org_canvas_command` | `in.OrgCanvasCommandParams` | `json.RawMessage` |
| `factory.org_canvas_asset_get` | `in.OrgCanvasAssetParams` | `OrgCanvasAssetData` |
| `factory.org_canvas_asset_put` | `in.OrgCanvasAssetPutParams` | `json.RawMessage` |
| `factory.detach` | `in.FactoryRef` | `Empty` |
| `factory.job` | `in.FactoryJobParams` | `Job` |
| `factory.job_approve` | `in.FactoryJobApproveParams` | `FactoryJobActed` |
| `factory.job_assign_to_me` | `in.FactoryJobActionParams` | `FactoryJobActed` |
| `factory.job_brief_seen` | `in.FactoryJobBriefSeenParams` | `FactoryJobActed` |
| `factory.job_change_assignee` | `in.FactoryJobAssigneeParams` | `FactoryJobActed` |
| `factory.job_brief` | `in.FactoryJobBriefParams` | `FactoryJobBrief` |
| `factory.job_brief_spot` | `in.FactoryJobBriefSpotParams` | `FactoryJobBriefSpot` |
| `factory.job_brief_write` | `in.FactoryJobBriefWriteParams` | `FactoryJobBriefWritten` |
| `factory.job_chats` | `in.FactoryJobChatsParams` | `FactoryJobChats` |
| `factory.job_step_conversation` | `in.FactoryJobStepConversationParams` | `FactoryJobStepConversation` |
| `factory.job_step_message` | `in.FactoryJobStepMessageParams` | `FactoryJobStepMessageSent` |
| `factory.claim_file` | `in.FactoryClaimFileParams` | `FactoryClaimFile` |
| `factory.agentfield_run` | `in.FactoryAgentFieldRunParams` | `FactoryAgentFieldRun` |
| `factory.agentfield_reasoners` | `in.FactoryAgentFieldReasonersParams` | `FactoryAgentFieldReasoners` |
| `factory.foreman_open` | `in.FactoryRef` | `FactoryForeman` |
| `factory.foreman_fresh` | `in.FactoryRef` | `FactoryForeman` |
| `factory.job_send` | `in.FactoryJobSendParams` | `FactoryJobSent` |
| `factory.job_close` | `in.FactoryJobActionParams` | `FactoryJobActed` |
| `factory.job_control` | `in.FactoryJobControlParams` | `FactoryJobActed` |
| `factory.job_context_set` | `in.FactoryJobContextSetParams` | `FactoryJobActed` |
| `factory.job_create_status` | `{factory, client_id}` | `JobCreateStatus` |
| `factory.job_create` | `in.FactoryJobCreateParams` | `FactoryJobActed` |
| `factory.chat_handoff` | `in.FactoryChatHandoffParams` | `FactoryJobActed` |
| `factory.chat_handoff_quote` | `in.FactoryChatHandoffParams` | `{quote_id, cap_usd, expires_at}` |
| `factory.job_dismiss` | `in.FactoryJobActionParams` | `FactoryJobActed` |
| `factory.job_drop` | `in.FactoryJobDropParams` | `FactoryJobActed` |
| `factory.job_follow` | `in.FactoryJobFollowParams` | `FactoryJobActed` |
| `factory.job_hold` | `in.FactoryJobActionParams` | `FactoryJobActed` |
| `factory.job_pr_ready` | `in.FactoryJobActionParams` | `FactoryJobActed` |
| `factory.job_open_pr` | `in.FactoryJobActionParams` | `FactoryJobActed` |
| `factory.job_merge` | `in.FactoryJobMergeParams` | `FactoryJobActed` |
| `factory.job_reject` | `in.FactoryJobRejectParams` | `FactoryJobActed` |
| `factory.job_reject_plan` | `in.FactoryJobRejectPlanParams` | `FactoryJobActed` |
| `factory.job_reopen` | `in.FactoryJobActionParams` | `FactoryJobActed` |
| `factory.job_request_changes` | `in.FactoryJobChangesParams` | `FactoryJobActed` |
| `factory.proof_send_back_estimate` | `in.FactoryProofSendBackParams` | `TaskRetryEstimate` |
| `factory.proof_send_back` | `in.FactoryProofSendBackParams` | `ActionResult` |
| `factory.job_answer` | `in.FactoryJobAnswerParams` | `FactoryJobActed` |
| `factory.job_restore` | `in.FactoryJobActionParams` | `FactoryJobActed` |
| `factory.job_resume` | `in.FactoryJobActionParams` | `FactoryJobActed` |
| `factory.job_publish_anyway` | `in.FactoryJobActionParams` | `FactoryJobActed` |
| `factory.job_accept_step` | `in.FactoryJobActionParams` | `FactoryJobActed` |
| `factory.job_reapprove` | `in.FactoryJobReapproveParams` | `FactoryJobActed` |
| `factory.job_schedule_start` | `in.FactoryJobScheduleStartParams` | `FactoryJobActed` |
| `factory.job_retry_publish` | `in.FactoryJobActionParams` | `FactoryJobActed` |
| `factory.job_run_as_new` | `in.FactoryJobRunAsNewParams` | `FactoryJobActed` |
| `factory.job_run_again` | `in.FactoryJobActionParams` | `FactoryJobActed` |
| `factory.job_stop_after_step` | `in.FactoryJobStopAfterStepParams` | `FactoryJobActed` |
| `factory.job_spend_answer` | `in.FactoryJobSpendAnswerParams` | `FactoryJobActed` |
| `factory.job_set_budget` | `in.FactoryJobBudgetParams` | `FactoryJobActed` |
| `factory.job_set_model` | `in.FactoryJobSetModelParams` | `FactoryJobActed` |
| `factory.step_model_estimates` | `in.FactoryStepModelEstimatesParams` | `api.StepModelEstimates` with historical per-model estimates for a step |
| `factory.job_set_priority` | `in.FactoryJobPriorityParams` | `FactoryJobActed` |
| `factory.job_set_repo` | `in.FactoryJobSetRepoParams` | `FactoryJobActed` |
| `factory.job_start` | `in.FactoryJobStartParams` | `FactoryJobActed` |
| `factory.job_step_edit` | `in.FactoryJobStepEditParams` | `FactoryJobStepEdited` |
| `factory.job_step_edits_read` | `in.FactoryJobStepEditsParams` | `FactoryJobStepEdits` |
| `factory.job_step_rerun` | `in.FactoryJobStepParams` | `FactoryJobActed` |
| `factory.job_step_stop` | `in.FactoryJobStepParams` | `FactoryJobActed` |
| `factory.job_stop` | `in.FactoryJobActionParams` | `FactoryJobActed` |
| `factory.jobs_pause_all` | `in.OrgConn` | `JobsPaused` |
| `factory.jobs_resume_all` | `in.OrgConn` | `JobsResumed` |
| `factory.job_unassign` | `in.FactoryJobActionParams` | `FactoryJobActed` |
| `factory.issue_comment` | `in.FactoryIssueCommentParams` | `FactoryIssueCommented` |
| `factory.job_undo` | `in.FactoryJobActionParams` | `FactoryJobActed` |
| `factory.link_copy` | `in.FactoryLinkCopyParams` | `FactoryLinkMade` |
| `factory.link_create` | `in.FactoryLinkCreateParams` | `FactoryLinkMade` |
| `factory.link_revoke` | `in.FactoryLinkRevokeParams` | `FactoryLinkRevoked` |
| `factory.links` | `in.FactoryLinkParams` | `FactoryLinkList` |
| `factory.list` | `in.Empty` | `FactoryList` |
| `factory.local_adopt` | `in.FactoryLocalParams` | `FactoryLocalStatus` |
| `factory.local_run` | `in.FactoryLocalParams` | `FactoryLocalStatus` |
| `factory.local_start` | `in.FactoryLocalParams` | `FactoryLocalStatus` |
| `factory.local_status` | `in.FactoryLocalParams` | `FactoryLocalStatus` |
| `factory.agentfield_add_trigger` | `in.FactoryAgentFieldAddTriggerParams` | `FactoryAgentFieldAddedTrigger` |
| `factory.agentfield_change_trigger` | `in.FactoryAgentFieldChangeTriggerParams` | `FactoryRef` |
| `factory.agentfield_connect` | `in.FactoryAgentFieldConnectParams` | `FactoryAgentFieldStatus` |
| `factory.agentfield_disconnect` | `in.FactoryRef` | `FactoryAgentFieldStatus` |
| `factory.agentfield_sources` | `in.FactoryRef` | `FactoryAgentFieldSources` |
| `factory.agentfield_status` | `in.FactoryRef` | `FactoryAgentFieldStatus` |
| `factory.agentfield_trigger_add` | `in.FactoryAgentFieldTriggerAddParams` | `FactoryAgentFieldTrigger` |
| `factory.agentfield_triggers` | `in.FactoryRef` | `FactoryAgentFieldTriggers` |
| `factory.ai_search` | `in.FactoryAISearchParams` | `FactoryAISearchStarted` |
| `factory.ai_search_estimate` | `in.FactoryAISearchParams` | `FactoryAISearchEstimate` |
| `factory.ai_search_status` | `in.FactoryAISearchRunRef` | `FactoryAISearchRun` |
| `factory.ai_search_stop` | `in.FactoryAISearchRunRef` | `FactoryAISearchRun` |
| `factory.jira_connect` | `in.FactoryJiraConnectParams` | `FactoryJiraStatus` |
| `factory.jira_disconnect` | `in.FactoryRef` | `FactoryJiraStatus` |
| `factory.jira_status` | `in.FactoryRef` | `FactoryJiraStatus` |
| `factory.jira_replies_set` | `in.FactoryJiraRepliesSetParams` | `FactoryJiraStatus` |
| `factory.jira_moves_set` | `in.FactoryJiraMovesSetParams` | `FactoryJiraStatus` |
| `factory.jira_write_back` | `in.FactoryJiraWriteBackParams` | `FactoryJiraStatus` |
| `factory.library` | `in.FactoryRef` | `FactoryLibrary` |
| `factory.library_preview` | `in.FactoryLibraryPreviewParams` | `FactoryLibraryPreview` |
| `factory.library_set` | `in.FactoryLibrarySetParams` | `FactoryLibrary` |
| `factory.library_step_rename` | `in.FactoryLibraryStepRenameParams` | `FactoryLibrary` |
| `factory.me` | `in.FactoryRef` | `FactoryMe` |
| `factory.org_team_suggested_projects` | `in.OrgTeamParams` | `factory.OrgTeamSuggestedProjects` |
| `factory.pipeline_starters` | `in.FactoryRef` | `FactoryPipelineStarters` |
| `factory.people` | `in.FactoryRef` | `People` |
| `factory.policy_get` | `in.FactoryPolicyGetParams` | `Policy` |
| `factory.policy_set` | `in.FactoryPolicySetParams` | `Policy` |
| `factory.pipeline` | `in.FactoryRepoParams` | `FactoryPipeline` |
| `factory.pipeline_copy_clear` | `in.FactoryPipelineCopyClearParams` | `FactoryPipelineCopyDone` |
| `factory.pipeline_copy_set` | `in.FactoryPipelineCopySetParams` | `FactoryPipelineCopyDone` |
| `factory.pipeline_last_change` | `in.FactoryPipelineLastChangeParams` | `FactoryPipelineLastChange` |
| `factory.pipeline_pr` | `in.FactoryPipelinePRParams` | `FactoryPipelinePRDone` |
| `factory.pipeline_prs` | `in.FactoryPipelinePRsParams` | `FactoryPipelinePRs` |
| `factory.pipeline_preview` | `in.FactoryPipelinePreviewParams` | `FactoryPipelinePreview` |
| `factory.pipeline_source` | `in.FactoryPipelineSourceParams` | `FactoryPipelineSource` |
| `factory.queue` | `in.FactoryRef` | `Queue` |
| `factory.refresh` | `in.FactoryRefreshParams` | `Empty` |
| `factory.estimate_new` | `in.FactoryEstimateNewParams` | `NewEstimate` |
| `factory.read` | `in.FactoryReadParams` | `ReadResult` |
| `factory.read_on_arrival` | `in.FactoryReadOnArrivalParams` | `FactoryReadOnArrival` |
| `factory.runner_prices` | `in.FactoryRunnerPricesParams` | `FactoryRunnerPrices` |
| `factory.rename` | `in.FactoryRenameParams` | `Empty` |
| `factory.repo_facts` | `in.FactoryRepoFactsParams` | `FactoryRepoFacts` |
| `factory.repo_issues` | `in.FactoryRepoIssuesParams` | `FactoryRepoIssues` |
| `factory.repo_read` | `in.FactoryRepoReadParams` | `FactoryRepoRead` |
| `factory.runner_join_command` | `in.FactoryRef` | `FactoryRunnerJoinCommand` |
| `factory.repo_remove` | `in.FactoryRepoRemoveParams` | `RepoRemoved` |
| `factory.repo_set` | `in.FactoryRepoSetParams` | `FactoryRepoSetDone` |
| `factory.repo_branch_prefix_set` | `in.FactoryRepoBranchPrefixParams` | `api.RepoBranchPrefixSet` with the saved prefix for new job branches |
| `factory.repos` | `in.FactoryRef` | `FactoryRepos` |
| `factory.repos_refresh` | `in.FactoryRef` | `FactoryRepos` |
| `factory.revoke_sessions` | `in.FactoryAdminParams` | `FactoryAdminDone` |
| `factory.publishing_account` | `in.OrgConn` | `PublishingAccount` checks this runner profile. It returns a verified login or missing, expired, denied or unavailable. |
| `factory.github_reader` | `{connection, enabled}` | `Empty` after the operator connects or disconnects the organization's repository reader when `can_change_reader` is true. Both methods require `factory.github_accounts`. |
| `factory.github_status` | `in.FactoryRef` | `FactoryGitHubStatus`: the factory's `GET /v1/github` for the caller, with `app` (account, selection, manage_url, problem) when its server reads GitHub through a GitHub App (hello `factory.github_status`). Optional `can_change_reader` is true only for an operator who can restore this reader. While the organization runner is online, `server_publishing` reports the signed-in member's access (`available`, `missing`, `expired` or `unavailable`). |
| `factory.rules` | `in.FactoryRef` | `FactoryRules` |
| `factory.rules_set` | `in.FactoryRulesSetParams` | `FactoryRules` |
| `factory.routes` | `in.FactoryRef` | `FactoryRoutes` |
| `factory.routes_set` | `in.FactoryRoutesSetParams` | `FactoryRoutes` |
| `factory.routes_test` | `in.FactoryRoutesTestParams` | `FactoryRoutesTried` |
| `factory.runner_slots` | `in.FactoryRunnerSlotsParams` | `FactoryRunnerSlotsDone` |
| `factory.runner_org` | `in.FactoryRunnerOrgParams` | `FactoryRunnerOrgDone` |
| `factory.runners` | `in.FactoryRef` | `Runners` |
| `factory.runner_fallback` | `in.FactoryRunnerFallbackParams` | `FactoryRunnerFallback` |
| `factory.runner_register` | `in.FactoryRef` | `FactoryRunnerRegistration` |
| `factory.scout` | `in.FactoryScoutParams` | `ScoutLook` |
| `factory.session_restore` | `in.FactorySessionRestoreParams` | `FactorySessionRestored` |
| `factory.sessions_store` | `in.FactorySessionsStoreParams` | `Empty` |
| `factory.sessions_take` | `in.Empty` | `FactorySessionsTaken` |
| `factory.setup` | `in.FactoryRef` | `FactorySetup` |
| `factory.setup_readiness` | `in.FactoryRef` | `FactorySetupReadiness` |
| `factory.setup_back` | `in.FactoryLocalParams` | `FactorySetupView` |
| `factory.setup_clone` | `in.FactorySetupFolderParams` | `FactorySetupView` |
| `factory.setup_connect` | `in.FactorySetupConnectParams` | `FactorySetupView` |
| `factory.setup_continue` | `in.FactoryLocalParams` | `FactorySetupView` |
| `factory.setup_discover` | `in.FactoryLocalParams` | `FactorySetupView` |
| `factory.setup_done` | `in.FactoryLocalParams` | `FactorySetupView` |
| `factory.setup_github_cancel` | `in.FactorySignInFlowParams` | `Empty` |
| `factory.setup_github_poll` | `in.FactorySignInFlowParams` | `FactorySetupGitHubState` |
| `factory.setup_github_start` | `in.FactoryLocalParams` | `FactorySignIn` |
| `factory.setup_folder_check` | `in.FactorySetupFolderCheckParams` | `FactorySetupFolder` |
| `factory.setup_read` | `in.FactoryLocalParams` | `FactorySetupView` |
| `factory.setup_retry_read` | `in.FactorySetupRepoParams` | `FactorySetupView` |
| `factory.setup_select` | `in.FactorySetupSelectParams` | `FactorySetupView` |
| `factory.setup_skip` | `in.FactorySetupRepoParams` | `FactorySetupView` |
| `factory.setup_use_folder` | `in.FactorySetupFolderParams` | `FactorySetupView` |
| `factory.sign_in_cancel` | `in.FactorySignInFlowParams` | `Empty` |
| `factory.sign_in_poll` | `in.FactorySignInFlowParams` | `FactorySignInState` |
| `factory.sign_in_start` | `in.FactorySignInStartParams` | `FactorySignIn` |
| `factory.sign_out` | `in.FactoryAdminParams` | `FactoryAdminDone` |
| `factory.spend_by_model` | `in.FactorySpendByModelParams` | `FactorySpendByModel` |
| `factory.events_since` | `in.FactoryEventsSinceParams` | `FactoryEvents` |
| `factory.usage_by_model` | `in.FactoryUsageParams` | `FactoryUsage` |
| `factory.spend_by_repo` | `in.FactorySpendByRepoParams` | `FactorySpendByRepo` |
| `factory.pipeline_performance` | `in.FactoryPipelinePerformanceParams` | `FactoryPipelinePerformance` |
| `factory.spending` | `in.FactoryRef` | `FactorySpending` |
| `factory.spending_set` | `in.FactorySpendingSetParams` | `FactorySpending` |
| `factory.waits_set` | `in.FactoryWaitsSetParams` | `FactoryWaitsSetResult` |

`org.identity_links` (hello word): a member links their own outside account
(a Slack user today) to their handle, proven from that account. `start` answers
`{link, code}`: `code` (`codeaf-link-` and ten letters) is shown once, kept only
as a hash, and lasts 30 minutes. The person posts it in a Slack channel the
factory's Slack trigger hears; that message files no job, and the sender id
Slack verified becomes the link's `account`. Only the control plane's own Slack
dispatch proves a link; a direct execute never does. `IdentityLink` is
`{id, handle, provider, account?, state, proof, created_at, expires_at?,
proven_at?, linked_at?}`: `state` is `pending` (waiting for the code),
`proven` (`account` arrived, as `<Slack workspace id>:<user id>`) or `linked`
(the person confirmed it); `proof` is `posted_code`; `expires_at` is present
until it is linked, and an expired link is not listed. `confirm` answers 409
until the code arrived, after it expired, or when the account is already
linked to someone else; an account is linked to at most one member, and a
member has one linked account per provider (start answers 409 until it is
revoked). Only the person starts or confirms; the person or the operator lists
and revokes (204); an agent reads nobody's links. Any other `provider` answers
422.

`factory.local_machine` (hello word): `factory.local_status` (and the other
`factory.local_*` replies) carry `machine: {cores, slots}`, this machine as its
runner would offer it. `cores` is the logical CPU count the engine sees;
`slots` is how many jobs at once the runner asks for when it attaches. A
factory that already saved a number for this computer keeps its own, which
`factory.runners` shows. On `factory.local_status` only, an `available` or
`adopted` attachment also carries `engine: "codeaf"` and `version`, read from
that factory's public `/v1/about` with no bearer. Both are absent when it did
not answer as a codeaf factory; a client then names it by `name` or `url`.

`factory.jira_reads` (hello word): `factory.jira_status` (and the connect and
disconnect replies) carry `reads`, the factory's earlier reads of Jira, newest
first, at most 20: `[{at, ok, fetched?, filed?, error?}]`. `ok` says the read
itself worked; `fetched` is how many tickets it handed over and `filed` how
many new jobs those made; `error` is what went wrong, redacted, and a read
that worked but refused a ticket is `ok` with an `error`. Absent before the
first read. Connecting again or disconnecting clears it with the rest of the
read health.

`factory.jira_refused` (hello word): `factory.jira_status` (and the connect and
disconnect replies) carry `refused`, the tickets the factory refused before
they became jobs, newest first, at most 20: `[{at, id?, title?, why}]`. `id`
is the ticket's key and `title` its summary, made one line and cut to what a
job may carry; `why` is the refusal in one sentence, redacted (such as a
priority the factory does not read). A ticket refused again for the same
reason is listed once, at its latest refusal. A ticket that could not be
filed because the factory's own store failed is not a refusal and is not
listed. Absent when none was refused; connecting again or disconnecting
clears it with the read health.

`factory.jira_read_every` (hello word): while the factory's own poll reads
Jira, `factory.jira_status` (and the connect and disconnect replies) carry
`read_every_seconds`, how long the poll waits between reads (60 unless the
engine was set otherwise). A read that fails doubles the wait, up to ten
minutes, until a read works. Absent while no poll runs: not connected,
disconnected, or a factory whose read loops are off.

`factory.jira_replies` (hello word): while connected, `factory.jira_status`
carries `replies: {pr_opened, merged, needs_person}`, which moments the
factory comments on a ticket a job came from (the pull request's link, its
merge, and the job's words when it stops for a person). All are true for a
new connection. `factory.jira_replies_set {factory, pr_opened, merged,
needs_person}` keeps all three at once; each is required (`bad_params`
otherwise). It answers the status. A factory not connected is `conflict`;
one that is not this machine's is `not_found`. Connecting again keeps the
setting, disconnecting forgets it. A moment turned off writes nothing on the
ticket and never changes the job. The factory does not comment on a refusal,
and moves a ticket's status only as `factory.jira_moves` below sets.

`factory.jira_moves` (hello word): while connected, `factory.jira_status`
carries `moves: {pr_opened, merged, needs_person}`, the Jira status the
factory moves a job's ticket to at each moment, `""` for none. Absent, or all
empty, for a connection that never set one: moving is off by default.
`factory.jira_moves_set {factory, pr_opened, merged, needs_person}` keeps all
three at once; each is required, `""` for none (`bad_params` otherwise, and
for a status longer than 255 bytes or not one line). It answers the status. A
factory not connected is `conflict`; one that is not this machine's is
`not_found`. Connecting again keeps the setting, disconnecting forgets it. A
ticket moves only through a transition Jira offers the connection's
credential to a status of that name (matched without case); when none is
offered the ticket stays where it is, and a move never changes the job. A
move happens after the moment's comment, whether or not that comment is
turned on.

`factory.connection_trouble` (hello word): a connection in `factory.list`
that this engine could not reach carries `trouble: {since, attempts, last_at,
last_error}`. `since` is the first failed attempt since the factory last
answered, `attempts` how many have failed since then (reads, writes and the
list's own check alike), and `last_at` and `last_error` the newest one, in
the engine's words ("the factory is not answering"). Any answer, a refusal
included, ends it, so it is absent for a reachable factory. It is the engine's
own record of its own requests, kept in memory: a relaunch starts clean. The
engine retries nothing by itself, so there is no next-attempt time: the
client's next read is the next attempt.
Hello feature `org_agents.model` adds optional `model` to each
`factory.org_agents` item (and the agent returned by new, set and roster): the
model that agent's chats run on, which is the organization's one model on its
server, the same for every role. Absent when the server cannot run agents (no
runner, or the operator has not added a model key).

Reference summaries read existing caller-visible facts for `task`, `decision`,
`person`, `workstream`, `page`, `file`, `library_page`, `agent`, `chat`,
`job`, `message` and `team`. Job ids are decimal Factory document ids.
Message ids are decimal entry sequences in the caller-visible project
conversation and may include its `chat` id. A chat card uses the metadata
visible in the project's chat list. Progress is `{done, total}` for a
stored task checklist or job step count. For an open decision pass its
Ask id and the parent task. One-click options are offered to
the named decider with edit rights in a live workstream. Execute a chosen
option through `factory.org_workstream_task_answer` with `{connection, ws,
id: task, ask: decisionId, option: optionId}`. That path rechecks current
permissions and the current Ask.

Empty teams have up to 50 suggested teammates from the visible organization
directory, ordered by handle and excluding the caller. The suggestions add
no members. Add a candidate through `factory.team_member_add`.

Mention candidates are visible organization directory members other than the
caller, ranked by query match and capped at 50. In a direct conversation pass
`recipient` to return only its peer. Send the chosen handle in `mentions`
with `org.messages.send` (or `org.messages.start` for the first message).
A committed direct message produces one mention notification for its
recipient, including when the handle occurs multiple times.

A canvas on the person's own computer reaches one of the organization's
agents with `org.agents.ask` (`POST /v1/agents/{id}/ask`), as the signed-in
person. The message goes into the person's own chat with that agent in their
space, one chat per agent and place, made on the first ask and titled with the
place's name; the agent reads a first line naming the canvas, frame and node
before the person's words. The answer arrives in that chat
(`factory.org_workstream_agent` events and reads with the returned
`workstream` and `chat`). Every rule of a chat in the space applies: only a
signed-in member asks, never an agent or a bot; the agent must be the
caller's own or on the organization's list, as the space's team policy
allows, and any other is answered 404 like one that does not exist; spend
is posted to the space under the person and stops at its monthly limit, the
chat's daily cap, a crew's cap and the organization's monthly cap (409 with
the pane's sentence, or 402). An ask while the chat still answers the last
one is 409 `busy`. The ask is an ordinary message; a priced message is
quoted with `factory.org_workstream_agent_send_estimate` and sent with
`factory.org_workstream_agent_send` on the returned workstream and chat.
`org.agents.reachable` (`GET /v1/agents/reachable`) lists exactly the agents
an ask would accept.

An organization starts with external link previews disabled. An operator can
enable them for the organization in `links.policy.set`. Send the revision returned by the last read. A stale revision returns a conflict, and each accepted policy write advances it. Every `links.unfurl`
still requires the requesting member's matching `consent_site`. The host
fetches public HTTPS HTML with a size limit and a six-second timeout, without
forwarding session credentials or leaving the consented host.

A task comment can name an existing private chat with a named agent using
`agent_chat` and select a model for the reply with `model`.
`factory.org_workstream_task_comment_estimate {factory, ws, id, text,
agent_chat, model}` returns `{usd, approval, expires_at}` without writing or
running a model. Send the same fields and `approval` to
`factory.org_workstream_task_comment`. The resulting task event carries
`agent` and `model`. The reply runs in the commenter's named-agent chat.
The server checks the usual comment, agent, model and spending rules.
Existing comments and the chat's configured model keep their behavior.

`factory.repos_refresh` in `hello.features` says the engine serves
`factory.repos_refresh {factory}`. It reads `GET /v1/repos?refresh=1` with the
same caller and returns the same `FactoryRepos` shape as `factory.repos`.
The factory waits for an active discovery or starts one if at least 30 seconds
have passed since the last discovery started. During the cooldown it returns
the saved list. Older factories ignore the query and return their ordinary list.
Clients can use `factory.repos` when the engine omits the feature.

An engine whose hello carries the features `factory.default_budget`,
`factory.auto_start_cap` and `factory.default_model` serves
`factory.spending {factory}` and `factory.spending_set {factory,
default_budget_usd?, auto_start_max_usd?, default_model?, expect?}`. Both answer
`{factory, default_budget_usd, auto_start_max_usd, default_model}`, the values the
factory keeps for every repository it watches (`GET` and `PATCH /v1/spending`).
`default_budget_usd` is the budget a job gets when it has none and its
repository's file names no `default_budget`: a positive amount, or `null` for the
built-in $5. `auto_start_max_usd` is the most a job may be budgeted and still
start on its own: zero or more, or `null` for the built-in $5; a repository's
stricter `start.max_cost` still holds, and zero makes every such job ask first.
`default_model` is the model a step runs on when neither the step nor its job
names one: a `models.list` id, or `""` for the runner's own default; a runner on
one model for every task keeps that model. Each figure is at most $10,000. A set
changes only the fields it sends (at least one); `null` clears a figure and `""`
the model. Only the factory's operator may set them (`forbidden` otherwise).
`expect` is the three values as last read; a factory that keeps others answers
`stale` and changes nothing. A refused value is `bad_params` before anything is
sent; an unconfirmed write is `uncertain`.

Hello feature `org.people.ask_summary` lists readable open Asks raised by
the named person that the signed-in viewer decides. It reads the caller's
own Work feed and supports narrowing to a workstream. Viewer identity
comes from the connection's authenticated session.

Hello feature `org.teams.suggest` offers up to ten read-only drafts from
accessible workstreams. Each draft uses the project name and the current
organization members who own it or have direct edit or full access. A draft
requires at least two people. The call uses the existing workstream and
people reads with the caller's session and has no model charge. Team
creation still requires the ordinary authorized create call.

Hello feature `org.teams.collaboration`: each draft may carry
`collaboration: [{people: [a, b], shared_threads, shared_tickets, last_at}]`
for two of its people, and each `org.teams.teammates` candidate may carry
`evidence: {shared_threads, shared_tickets, last_at}` with the caller. The
factory counts it (`GET /v1/collaboration?people=…[&with_me=1]`, also under
`/v1/searchref`, answering `{me?, pairs}`; at most 100 people, else 422) over
only the jobs the caller's own queue would show, between members whose
`org.identity_links` link is confirmed. Two members share a thread when each
authored a Slack-filed job from the same Slack thread, and a ticket when one
authored a Slack-filed job and the other is its person; `last_at` is the
newest counted job. A pair with no evidence, an older factory or a failed read
leaves the field absent, never zero. Jobs filed before the factory recorded
the Slack account and thread count for nobody.

An engine whose hello carries `org_teams` and `org_workstreams` reads and changes an
organization's teams and workstreams, which live only on its `codeaf factory serve`
server; the engine keeps no copy. Each method takes `connection` (the factory
connection id; `factory` is read when it is absent) and is one request with the
caller's session: `factory.teams` `GET /v1/teams`, `factory.team_create {name}`
`POST /v1/teams`, `factory.team_rename {team, name}` `PATCH /v1/teams/{id}`,
`factory.team_delete {team}` `DELETE /v1/teams/{id}`, `factory.team_member_add` and
`factory.team_member_remove {team, handle}` `PUT`/`DELETE /v1/teams/{id}/members/{handle}`,
`factory.team_set_lead {team, lead}` `PUT /v1/teams/{id}/lead {lead}` (hello
`factory.team_lead`, server feature `team_lead`: a team then carries `lead`, the
member the operator named, and `created_by`, the handle that made it, each
absent when none or not known; only the operator names a lead, only one of the
team's members, `""` names none, and a lead who leaves the team stops leading it);
`factory.team_member_remove {team, handle}` `PUT`/`DELETE /v1/teams/{id}/members/{handle}`;
`factory.team_intake_set {team, workstream, receiver?}` `PUT /v1/teams/{id}/intake`
(hello word `org_team_intake`; operator only; `workstream` is an open workstream the
team owns, else 422, and `""` ends the intake; `receiver` is a member, else 422, and
absent means the workstream's own owner of incoming work; removing the receiver from
the team clears it; each team carries `intake: {workstream, receiver?}` when set);
`factory.team_request {team, title, request?, from_ws?, from_task?, words_by?}` `POST
/v1/teams/{id}/requests` sends a request to the team: it is a
`factory.org_workstream_request` into the intake workstream with the same answer and
rules (404 when the sender may not request into it), owned by the receiver; 409 when
the team takes no requests (no intake, or its workstream was archived or moved to
another owner);
`factory.team_intake_set` also takes `review` (hello word `org_team_intake_review`; the
intake carries `review: true` when set): every request sent to the team is then held
in `needs` on one Ask (`ask_team_review_…`, "Take this request?") decided by the
team's lead, else its receiver, else the workstream's person owner of incoming work;
`take` puts it back where it was and `decline` makes it `wont_do`. A team that reviews
with nobody to review answers `factory.team_request` 409, never letting one through;
`factory.team_lead_set {team, lead}` `PUT /v1/teams/{id}/lead` (hello word `org_team_lead`; the lead is one of the team's members, `""` is none, operator only, a non-member is 422; removing the lead from the team clears it, and each team carries `lead` when set);
`factory.org_workstreams {archived?}` `GET /v1/workstreams` (`?archived=1` when
archived is true, which adds the archived rows; hello word `org_workstreams_archived`), `factory.org_workstream {id}`,
`factory.org_workstream_create` `POST /v1/workstreams`, `factory.org_workstream_update
{id, rev, ...patch}` `PATCH` with `If-Match: rev` (where hello and the server's features
both say `org_rename_manage`, a `name` that differs from the one kept needs `manage`,
else `forbidden` (403); a patch of `name` alone needs `manage` and not `edit`; `purpose`,
`appearance` and the rest need `edit`; a `name` sent as it already reads is no rename. An
older server renames for `edit`), `factory.org_workstream_delete {id}`,
`factory.org_workstream_owner {id, kind, owner}` `PUT .../owner`,
`factory.org_workstream_shares {id, shares?, teams?, owner?, private?, rev?, include_linked, expect?}`
`PUT .../shares`,
`factory.org_workstream_share_preview {id, teams?, shares?}` `GET .../shares/preview?teams=&shares=kind:id:role,...`, and
`factory.org_workstream_import {from_local_id, name, ...}` `POST /v1/workstreams/import`.
The answer is the server's, in its own shape (lists are `[]`, never null). Ids are
checked before anything is sent (`bad_params`); the server's refusal keeps its status:
403 `forbidden`, 409 `conflict`, 412 `conflict` with `detail.reason` `stale` (read the
workstream again). A write that may have happened is `uncertain`. `factory.me` also
answers `teams`, the ids of the teams the person is in (`[]` from an older server).

An engine whose hello carries `org_docs` carries an organization's **live documents**:
the Yjs documents two people type into at once, a workstream page
`ws/<workstream>/page/<page>` or the text of a canvas frame
`canvas/<canvas>/frame/<frame>`. The server keeps, per document, an append-only log of
opaque Yjs updates stamped `seq`, `by`, `at`, plus the latest client-made snapshot and
the `seq` it covers; it never parses Yjs. Each method takes `connection` and `doc`:
`factory.org_doc_read {since}` `GET /v1/docs/{doc}?since=` answers `{doc, seq,
snapshot, updates, awareness, can_edit, compact}` (load `snapshot` when it is set, then
apply `updates` in order; `seq` is what to follow from);
`factory.org_doc_send {base_seq, update, seed?}` `POST .../updates` answers the stamp
`{doc, seq, by, at, compact}`; `factory.org_doc_snapshot {seq, state}` `PUT
.../snapshot` answers `{doc, seq, kept}` (`kept` false: a snapshot at or past `seq`
was already kept, not an error); `factory.org_doc_aware {client, state}` `POST
.../awareness` sends this client's y-protocols awareness state (`null`: it left), true
for 30 s unless sent again. `update`, `state` and `snapshot.state` are base64. Seeing the
parent item (`view`) reads, follows and sends awareness; `edit` sends updates and
snapshots; an archived workstream's pages are read-only; a document whose parent you
cannot see is `not_found`; a canvas frame's document follows its canvas (`org_canvases`):
found when the canvas is visible and the frame is in its snapshot, read with `view`, written
with `edit`, and dropped when the frame or the canvas is deleted. Refusals: `conflict` with `detail.reason` `seeded` (a `seed: true` update into a
document that has content: read it instead), `reset` (`base_seq` or a snapshot's `seq`
is past the server's head: the document was reset, read it again) or `snapshot_needed`
(see compaction); `bad_params` before anything is sent past 256 KiB per update, 2 MiB
per snapshot, 4 KiB per awareness state; `busy` (HTTP 429, `Retry-After: 1`) past 30 updates a second (burst
120) or 10 awareness states a second (burst 20) per person per document.

**A page's format.** Where hello and the server's features both say `org_page_format`,
every organization page carries `format` (on the workstream's `pages`, on
`factory.org_doc_read`'s answer, and on the versions' answers): the newest editor
schema its live document may hold, `1` until raised, only ever rising, `1` or `2`
(`2` adds the rich blocks). `factory.org_workstream_page_format {workstream_id,
page_id, format}` `POST /v1/workstreams/{id}/pages/{pid}/format` raises it (`edit`;
an editor raises it before it writes what an older editor cannot read) and answers
`{workstream_id, page_id, format}`, the format after the call: a format at or below the
page's changes nothing, and one the server does not know (above 2) is `bad_params`
(HTTP 422). A patch of the pages never moves it. The desk declares the format its
editor knows as `format` on `factory.org_doc_read` (`?format=`), on every
`factory.org_doc_send` and `factory.org_doc_snapshot`, and on
`factory.org_workstream_page_snapshot` and `_restore`; left out it is `1`. A write
declared below the page's format is refused `forbidden` with `detail.reason`
`page_format` and the message "Update WorkAF to edit this page." (HTTP 403, reason
`page_format`), and a read declared below it answers `can_edit: false` and `compact:
false`; reading, following and awareness go on. A seed (`seed: true`) must also declare
what the page's Markdown holds: `2` when it has bold, italic, strike, a divider, a table
or a callout (`> [!NOTE]`), else the same refusal, and while nothing is live a read
declared below what the Markdown holds answers `can_edit: false`, so a document Afi wrote
with a table is never seeded stripped while it is still format `1`; a desk that seeds
rich Markdown raises the page first. An older desk declares nothing, so
it reads a raised page read-only and anything its editor stripped is never kept. An
older server refuses `format` on a version's save or restore (HTTP 422) and an older
engine drops it, so a desk sends `format` only where both words are said.

**Compaction.** The client compacts; the server only keeps. Past 500 updates or 512 KiB
since the snapshot, every answer says `compact: true`: an editor posts
`Y.encodeStateAsUpdate` as the snapshot with the `seq` it has applied. Past 5000 updates
or 2 MiB the server refuses new updates with `snapshot_needed` until one arrives. A kept
snapshot drops the updates it covers. **Versions** are E2's: on 30 s idle the client that
wrote last posts the snapshot here and then `POST /v1/workstreams/{id}/pages/{pid}/versions
{body_md, state, reason:"idle"}` there; a restore answers `{body_md, state}` and the
restorer applies it as an ordinary update, so collaborators see it live.

`factory.org_doc_follow {since}` keeps the document's stream (`GET
/v1/docs/{doc}/events?since=`) open with the same session and relays it until
`factory.org_doc_unfollow`, the connection is detached, or its sign-in changes or ends:
`factory.org_doc_update {connection, doc, seq, by, at, update, snapshot}` in `seq` order,
never skipping one (a stream that drops or falls behind is reopened from the last `seq`
relayed and the server replays the rest; a replay that starts behind the snapshot opens
with the snapshot, `snapshot: true`, applied the same way with `Y.applyUpdate`);
`factory.org_doc_awareness {connection, doc, by, client, state, at}` (`state` null: the
client left or lapsed); and `factory.org_doc_closed {connection, doc, reason}`,
`removed` (the page was deleted) or `gone` (no longer visible, or signed out).
Document updates do NOT travel on `GET /v1/events`, whose durable window of 200 events
keystrokes would flush.
An engine whose hello carries `org_workstream_parts` changes one part of an
organization workstream at a time, so two people changing two different parts never
refuse each other. A page's BODY is not one of them (it is a live document); these keep
a page's place, title, kind and saved versions. `factory.org_workstream_page_create
{id, title, kind?, parent?, index?}` `POST .../pages`, `factory.org_workstream_page_update
{id, page, rev, title?, kind?, parent?, index?}` `PATCH .../pages/{page}` with `If-Match`
the PAGE's `rev` (every page carries one), `factory.org_workstream_page_delete {id, page}`
(its pages move up to its parent) — each answers the workstream. Versions:
`factory.org_workstream_page_versions {id, page}` (newest first, without words),
`factory.org_workstream_page_version {id, page, version}` (with `body_md` and `state`),
`factory.org_workstream_page_snapshot {id, page, body_md, state?, reason}` (`reason`
`idle` or `manual`; the same words twice answer the version already kept) and
`factory.org_workstream_page_restore {id, page, version}`, which keeps the old words as
a new version by the caller and answers them so the caller's editor applies them to the
live document. A version the agent kept (`reason` `agent`, `kept` true) carries
`based_on`, the version whose words the agent read and changed (0 when unknown, as on
every version kept before it existed); a client restoring it reads `based_on`'s words
and merges the change from them to the kept words onto the live document, three ways,
so nothing typed since the agent read the page is dropped, and says so in plain words
and keeps both texts where the two changes collide. `factory.org_workstream_plan_get {id}` answers `{plan, rev}` (`null` and
`0` before the first) and `factory.org_workstream_plan_set {id, rev, plan}` replaces it
(`rev` 0 for the first). `factory.org_workstream_wakes {id}`, `_wake_add {id, wake}` and
`_wake_update {id, wake_id, rev, wake}`, and the same three for suggestions
(`_suggestions {id, page?}`, `_suggestion_add`, `_suggestion_update {id, suggestion_id,
rev, suggestion}`), keep the desk's own objects with the server's `id`, `rev`, `by`, `at`,
`updated_by` and `updated_at` on top; an update merges one level deep and `null`
removes a key. Where hello and the server's features both say `org_page_suggest_comment`,
`factory.org_workstream_page_suggest {id, page, why?, base_version?, edits: [{find,
replace, why?}]}` `POST .../pages/{page}/suggestions` (`comment` or `edit`) keeps a
person's suggested edit on the page and answers 201 the part: `{id, workstream_id, rev,
by, at, updated_by, updated_at, page_id, base_version, why, agent: false, created_at,
author: {kind: "person", id, name}, edits: [{id: "e1"…, find, replace, why, state:
"proposed"}]}`, the same shape the agent's `ws_file_suggest` keeps (whose `agent` is true
and which has no `author`). 1 to 50 edits; `find` 1–4000 bytes, `replace` at most 16384
(`""` deletes), `find` ≠ `replace`, each `why` at most 2000; an edit's `why` falls back to
the suggestion's. The words are kept as posted and never checked against the page (422
only when the post contradicts itself; 404 for a page the project lacks; `forbidden` for
view). Keep and Drop through `_suggestion_update` still take `edit`, except that the
suggestion's author (its `by`, a person, on one no agent made) may withdraw it with
`comment`: an update that marks proposed edits `"dropped"` (with `decided_at`) and changes
nothing else; anything more from a person without `edit` is `forbidden`. `factory.org_workstream_job_add` and `_job_remove {id, job}` keep which
factory jobs (by number) belong to it, one workstream per job; the workstream answers
`jobs`. `factory.org_workstream_unarchive {id}` brings an archived one back, and
`factory.org_workstream_reopen {id}` takes one marked done back to the stage it had
(hello `org_workstream_reopen`, which the server's features list too). The
workstream also answers `budget_usd` (set with `factory.org_workstream_update
{budget_usd}`, negative clears) and `spend_usd`, the spend posted against it. A
decision a patch leaves out is kept as `superseded`, never deleted. Every author is
the server's.

An engine whose hello carries `org_workstream_files` keeps a workstream's Files, its
shared drive. A file (`OrgWorkstreamFile`) is `{id, ws, rev, folder?, kind, name,
made_by {kind person|afi|chat, id?, name, for?}, from_task?, used_by[], created_at,
changed_at, changed_by?, versions?, open_comments?, person_edited?, page_id?, canvas_id?,
url?, repo?, upload? {size, mime?, blob?}, target? {ws, file}, deleted_at?, deleted_with?,
source?}`; `kind` is `folder`, `document`, `canvas`, `upload`, `link`, `repo` or
`shortcut`. A file POINTS at what it holds: a document is a page of the workstream
(`page_id`; its words are the page's live document, its versions the page's), a canvas
an organization canvas made inside it (`canvas_id`), an upload bytes in the server's blob
store, a shortcut a file in another workstream (`target`), copied nowhere. A shortcut to
a Library page is a `link` whose `url` is the page's own address,
`codeaf://library/<page>` (Copy Link on the page); the desk draws it as "From the Library"
and opens the page in the Library, and the Personal store accepts that one non-web
address for a link. Files never mentions `versions` to a person and never offers a
restore: the desk asks before a delete instead (final spec, Files and the Library).
`factory.org_workstream_files {id, query?, deleted?}` `GET .../files` answers `{files,
deleted?, from?}`: the live files, Recently deleted when `deleted`, and `from {id, name,
files}`, the parent workstream's files, read-only, when the caller can see it. `query`
matches a name, an address or a document's words. The FIRST read of a workstream folds
in everything it kept before Files: each page becomes a document (a page holding pages
becomes a folder too), each source a link, repo or (a `file` source) an upload with no
bytes, and each canvas made inside it a canvas file. It makes no Decisions document: the
decisions are the workstream's kept list. Later reads fold in a page,
source or canvas an older client added through its own route.
`factory.org_workstream_file_create {id, kind, name?, folder?, from_task?, made_by?,
body_md?, canvas_id?, url?, repo?, data?, mime?, target?}` `POST .../files` (a document
also makes its page; `data` is an upload's bytes, base64, at most 25 MiB; `made_by` is
honoured only for kind `afi` or `chat`, stamped `for` the caller).
`factory.org_workstream_file_update {id, file, rev, name?, from_task?, used_by?,
edited?}` `PATCH .../files/{file}` with `If-Match` the FILE's `rev`; a document's rename
renames its page; `edited` `person` sets `person_edited` (an agent edits directly only a
file it made that no person has edited — every other change it makes is a suggestion).
`factory.org_workstream_file_move {id, files, folder, to?}` moves all or none (`folder` ""
is the top; a folder never moves into itself). With `to` (another workstream's id) the
files leave `id`'s Files for `to`'s, each still itself: same id, maker and upload bytes,
and a document takes its page, its versions and its live text. It asks what a task's move
asks: edit on both, and the caller looks after `id` or made every file (a chat's or Afi's
file counts as made for the person it was made for); else 403. A folder, an id `to`
already keeps, or a `folder` that is not `to`'s is 422. Both workstreams publish
`workstream.changed` with `part` `files` (`deleted` on `id`'s side). Bring along uses it. `factory.org_workstream_file_delete {id,
file}` moves it to Recently deleted for 30 days, a folder with everything under it
(`deleted_with`); `factory.org_workstream_file_restore {id, file}` brings it back, to the
top when its folder is gone. `factory.org_workstream_file_content {id, file}` answers an
upload's bytes `{data, type}`. Every change publishes `workstream.changed` with `part`
`files` and the file's id; a change with `edited` also carries `flagged`, the `used_by`
tasks it flags.

With `org_roles` in hello, a workstream's access is roles. A workstream row carries
`shares` `[{kind:"person"|"team", id, role}]` with `role` one of `view`, `comment`,
`edit`, `full` (each grants the ones before it), `private` (only its person owner
reaches it) and `my_role`, the caller's role. The owner holds `full`. `view` reads,
`edit` changes its words and approves its go-aheads, `full` archives it and changes
its owner, shares or privacy. The operator holds `view` on every workstream that is
not private and may change its owner or shares. For someone else's private
workstream the operator gets a name-only row (`my_role` `""`, id, name, stage, owner,
`private`, `updated_at`, zero counts, no shares), and `factory.org_workstream` on it
answers `not_found`. `shared_with` is still answered: the team ids among `shares`.
A direct read of the caller's My space preserves `space: true` so the app can
keep it out of project destinations after opening it.
`factory.org_workstream_shares` lands in one save on the server: `shares` (the whole
list) when sent, else `teams` (the older call: each team as `edit`, person shares
kept); `owner` when sent; `private` when sent (`true` needs a person owner and takes
it from everyone it was shared with; beside a non-empty `shares` it is a 422); a non-empty `shares` on a private workstream
makes it not private; `rev` when sent must be the rev read, else `conflict`/`stale`.
`expect` (hello and the server's features `org_shares_expect`) holds that whole save to
the workstream's stored grants, checked in its own transaction: each entry is a batch's
`{subject, grants?, exact?}` (see `factory.org_access_batch`; `share` is a 422 here, since
the route sets the shares itself, and a grant named twice in one entry is a 422). When one
no longer holds the answer is `conflict`/`stale` and nothing is saved: no owner, share,
privacy or linked change, no event, no record. A hand-over that takes away someone's
legacy share because a grant replaced it sends the replacement here, so it lands only
while that exact grant stands. A server from before the word refuses `expect` (422) and
an engine from before it drops it, so a client sends it only where both say the word, and
checks that before any write of the change it belongs to.
`factory.org_workstream_create` takes `private`. The server signs every decision that
is new or changed (`by` is the caller, `at` is now) and ignores the client's values,
and an import's `created_by` is always the caller. An import's `links` may name the
Personal ids of workstreams the same person already moved in; they are linked by
their organization ids, and a later import is linked from earlier ones that named it.
When the operator removes a person, their workstreams go to `?heir=<handle>` or the
operator, and they leave every share; each change is a `workstream.changed` event.

**A workstream's structure (Workstreams v5, SPEC §2.1).** An engine whose hello carries
`org_workstream_nesting` and `org_workstream_rules` carries these fields; an older server
answers a workstream without them.

- `parent` (summary and whole): the top-level workstream it sits inside. NESTING IS ONE
  LEVEL: `factory.org_workstream_create {parent}` or `factory.org_workstream_update
  {parent}` naming a workstream that has a parent, or moving one that has children, is a
  422. A child ALWAYS HAS ITS PARENT'S PEOPLE: the server copies the parent's owner,
  shares and privacy onto every child in the save that changed them, so
  `factory.org_workstream_owner` and `factory.org_workstream_shares` on a child are a
  422, and `create {parent}` beside `owner` or `private` is a 422. Creating inside needs
  edit on the parent. Hello `project_move` advertises `project.move {id, rev, parent}`.
  It uses the same revision-checked update, requires the source steward and
  edit on the destination, and returns the moved workstream. Send `parent: ""`
  to move it to the top level.
- `steward {id, name}` and `my_steward` (summary): who looks after it, its maker until
  handed on with `update {steward: handle}`. ONLY THE STEWARD sends `rules` or `steward`
  (else 403 `forbidden`); the steward also governs its people beside its owner, owning
  team and the operator.
- `people` (whole): owner and shares as one list, `{kind: person|team, id, name, role,
  members?, steward?, added_at?}`, owner first. A team's `members` are read now, so
  adding a team adds everyone in it, now and later.
- A person's `name` here, in the whole answer's `steward` and in `rules`' `default_owner`
  and `fallback` is the name they joined with ("Santosh Kumar"), or their handle when the
  organization knows none. A summary's `steward.name` stays the handle.
- `rules` (whole, filled with defaults): `{default_owner: {kind: person|everyone, id?,
  name?}, fallback?: {id, name}, start_without_asking_usd, keeps_running: {factory,
  orders: [order id]}}`. The default is the steward owning incoming work and `0`. A child
  starts with a copy of its parent's rules (its maker as `default_owner`) unless `create`
  sends `rules`, and changes its own copy. `update {rules}` replaces them whole and
  publishes `workstream.changed` with `parts: ["rules"]`.
- `start_without_asking_usd` IS THE WORKSTREAM'S GO-AHEAD: the server keeps one
  allowance `start-without-asking` in the policy under the workstream's id, covering its
  jobs with `per_job_usd` set to the amount (every job it starts is held to it) and
  `cap_usd` the amount times the jobs. It is written again whenever the rule or the
  workstream's jobs change; `0` takes it away (never start without asking). Allowances a
  person made keep their own ids and are not touched. An allowance's `per_job_usd` is
  `0..cap_usd`.
- `factory.org_workstream_archive_keep {id}` `GET .../archive/keep` answers `{parent?,
  keep: [{kind: page|source, id, title}]}`: what a child could leave in its parent when it
  is archived (nothing for a top-level one). An authorized archiver also
  receives `stops?: {agent?: {id, name, runner}, orders: [{id, title}]}`.
  This reports the project agent's future turns and enabled standing orders
  affected by archive. The read leaves the project and its work untouched.
- `factory.org_workstream_fold {id}` `POST .../fold` turns a child back into a heading in
  its parent: its jobs move into the parent and it is archived. It answers `{parent,
  heading}`, the heading being the child's name; tasks and files fold by that heading in
  their own lanes. A top-level one is a 422; it needs edit on both.
- Removing a person (from shares, or a team leaving) hands their open work in the
  workstream and its children to `rules.fallback`, else the steward (the tasks lane's
  hook).

**Standing orders scoped to a workstream.** An order carries `workstream` (absent: none),
and `orders.change {id, edits: {workstream}}` sets it, `""` clearing it. It changes
nothing about when or how the order runs; the desk lands a scoped order's results in
that workstream's task list as a group named after the order, and its People and rules
page switches it through `rules.keeps_running.orders`.

An engine whose hello carries `workstream_orders` makes one from that page.
`orders.create {title?, when, does, workstream, budget_per_run_usd?}` saves a work order
as `proposed` (nothing runs before `orders.ratify`), asking first, its results said
`not_here`, running from the person's home; an empty title takes the brief's first line.
`when` is the dialect `orders.change` reads (`every 0 9 * * 1`, `every 1d`, `at …`, `in
2h`), read in this machine's zone; one that cannot be read is `bad_params` and nothing
is kept. `orders.preview {when}` answers `{when, when_exact, next_runs}` from the same
reading without keeping anything. An order also carries `next_runs` (at most three)
whenever it repeats and may still run, switched on or not, and a run that is over
carries `outcome`, its own word (`done`, `your-call`, `incomplete`, `stopped`,
`skipped`, `quiet`, `unchecked`), beside `result`, which folds several into
`incomplete`. The desk that holds the order makes each run a task in the workstream
(`came_from {kind: order, order_id, name, run}`, `group {kind: order}`): an order's
workstream is the desk's own address for it, a Personal id or `org:<connection>/<id>`,
opaque to the engine.

An engine whose hello also carries `workstream_reminders` makes a reminder and a watch
through the same door: `orders.create {kind?, title?, when, does, workstream, condition?,
look?, once?}`. `kind` is `reminder`, `watch`, or absent for work. For a reminder `does` is
the line said when it fires and `when` its time (`at …` or `in …` once, `every …` for a
rhythm). For a watch `when` is how often it looks (`every …`; one moment is `bad_params`),
`look {command | files | tool, service?, args?}` what it looks at (exactly one of the three;
a command and a files glob are read from the person's home), `condition` the sentence each
look is checked against, `does` the line said when the condition turns true, and `once`
ends it after the first time it speaks. `condition`, `look` and `once` on any other kind are
`bad_params`. Both are saved `proposed` like work (nothing runs before `orders.ratify`) and,
having no work to say go to, never ask first (`trust: trusted`). An order says a watch's
`condition`. A run of either that says its line (outcome `done`) opens one Inbox item
(`inbox.added`), id `order:<order id>/said-<run id>`, `ask.title` the line,
`ask.subject {kind: automation, ref: <order id>}`, `ask.reason` the reminder's title or the
watch's condition, and no options: it waits until `inbox.dismiss` (or `inbox.later`), and a
dismissed line stays out across a restart; the order's next line replaces it.
The same line is Afi's current truth: one thread per order in `afi.today.threads`
`needs_you`, its fact the line, updated in place by the order's next line, and gone once
dismissed in either place (`inbox.dismiss` closes the thread; a thread dismissed or resolved
through `afi.thread.act` dismisses the Inbox item). A reminder's or a watch's run is never a
task: only an order of kind `order` makes a run the workstream's task.

A PLAIN-WORDS WATCH (hello `plain_watches`): `look {afi: true}` alone, with no command,
files or tool, lets Afi decide how to look at check time. It is its own kind of look, not a
watch without one: `afi` beside a command, files or tool, and a look with none of them and no
`afi`, are `bad_params`. ITS LOOK IS WORK: each check is one agent turn within the order's
limits whose account is then judged against `condition` like any look, so the order is saved
`trust: asks_first` and each check asks first (`orders.asked`) until the person trusts it. An
order says `look_afi: true` for such a watch.

A saved tool entry (`agents.entries`) carries `label`, the step in a person's words as its live
`turn.tool` row ended ("Set up a watch", "Couldn't check Gmail"). The record keeps no tool's own
failure flag, so a saved step reads as failed only when its `ok` is false or a door refused
it; a step that failed in its own words reopens as done. `ws_remind`'s label
says "a watch" when its call carries a look.

An engine whose hello carries `order_estimate` quotes an order before its switch.
`orders.estimate {does, workstream, when?, budget_per_run_usd?}` answers `{model, estimate:
true, basis, usd_per_run, exchanges, cap_usd?, runs_per_week, usd_per_week?, past_runs,
past_avg_usd?}`. `model` is the one a run is assembled with (the default talk model).
`basis` is `catalog` (that model's catalog price for `exchanges` exchanges of the brief)
until the workstream's orders have three finished, priced runs, then `past_runs` (their
average). `when`, given, makes `runs_per_week` and `usd_per_week`, where no run counts above
`budget_per_run_usd`. It spends and keeps nothing; an organization workstream is
`bad_scope`, and a model with no price and too few past runs is `conflict`.

The hello word `order_creator` announces the optional `Order.created_by {id, name}`
field. A local order you started carries the profile's `you` identity. An order
without recorded attribution omits the field. Organization workstream orders
already carry the creator's server identity from their own endpoint.

With `order_run_feedback`, `orders.change {id, edits: {trust: "asks_first", run}}`
resets trust and approved runs for the order after validating that `run` is a
finished, reviewable run of it. It leaves the run's outcome and any waiting ask
in place. A trust edit with no run and `orders.run` answers keep their usual
behavior.

An engine whose hello carries `org_agent_runner` reads and keeps where an organization
workstream's agent runs. `factory.org_agent_runner` `GET /v1/settings` answers
`{agent_runner, agent_runners}`: the operator's choice, `driver` (on the laptop of the
person driving the workstream, their engine and model key) or `server` (on the
organization's server with keys the operator set there), and the choices that server
offers; an older server reads as `driver` of `[driver]`. A server offers `server` once it runs
agents (`codeaf factory serve` does) AND the operator has given it a model key; choosing
`server` lets go of every driver's hand. `factory.org_agent_runner_set {agent_runner}` `PATCH /v1/settings` is the
operator's alone (`forbidden` otherwise); a choice not offered is refused by the server.
While it is `driver`, one person at a time drives a workstream's agent through its
driver hand: `factory.org_workstream_drive {id}` `PUT /v1/workstreams/{id}/driver` takes
it, or renews it when it is already yours, and answers `{handle, since, until, ttl_s}`;
the hand lapses `ttl_s` (90) seconds after its last renewal, so a desk renews it while
the window is open. Someone else's live hand is `conflict` with `detail.reason`
`driving` and `detail.by` `@handle`. `factory.org_workstream_let_go {id}` `DELETE`
lets go; its owner and the operator may also take it from someone else. A workstream
answers `driver` while someone holds it. `factory.org_workstream_spend {id, usd, key,
job?, chat?}` `POST /v1/workstreams/{id}/spend` posts what the driver's agent spent,
with `key` sent as `Idempotency-Key` so a retry counts once, and answers `{spend_usd,
budget_usd}`; the server names the spender from the session.

An engine whose hello carries `org_factory_spend` serves the organization's Factory
ledger, kept apart from chat and My space spend (`docs/design/factory-metering-wire.md`):
`factory.org_factory_spend {by?, window?}` `GET /v1/factory/spend` (`by` job|repo|person|team,
default job; `window` month|30d, default month), `factory.org_factory_spend_job {job}`
`GET /v1/factory/spend/jobs/{job}` and `factory.org_factory_spend_top {window?}`
`GET /v1/factory/spend/top`. Each answer is the server's, passed through whole with its
lists never null. They go with the signed-in person's own access: admins read `scope`
`all`, anyone else `mine`, and someone else's job answers 404 "That job has no Factory spend."
An administrator who is not the operator is named a repository only when they could open it
or a job of their own ran in it: by repository (`by: "repo"`, and `repos` in the top spenders)
the spend of the others is one row with `key: ""`, inside the same `usd`, and such a job's
`repo` is absent. Totals, people, teams and jobs are whole, and the operator's answers name
every repository.
"Admins" here are the organization's administrators by the one rule for every read of
organization-wide spend, stated with `factory.spend_by_repo` below. The routes exist only
where the organization's server runs the Factory's model door, so that server says
`org_factory_spend` in its own `GET /v1/features` (`factory.features`) there, and a window
offers the ledger on a connection when hello and that list both say the word; a server
without the door answers the three reads `not_found`.

An engine whose hello carries `org_readiness` serves `factory.org_readiness
{connection}`: `GET /v1/org/readiness`, the operator's one read of what the
organization's server has in place before a factory is attached. It answers
`{github?: {connected, login?, via?}, key_providers, agent_runner, runners?:
{enrolled, online, need_provider}}`. `github` is who the server reaches
GitHub as (`via` is `gh`, `token` or `env`); it is absent on a server with no
GitHub link and `{connected: false}` when no token resolves. `key_providers`
are the providers the organization keeps a model key for (`[]` is none).
`agent_runner` is where its agents run (`server` or `driver`). `runners`
counts every computer enrolled on the server, by machine, those online and
ready, and those online that need a model provider; it is absent on a server
that keeps no runners. Anyone but the operator is refused (403), because it
names every runner and the server's own GitHub identity.

An engine whose hello carries `org_scope` answers `factory.org_scope` `GET /v1/org/scope`
to any signed-in person: `{operator, model: {model?, effort?, runner, provider, payer},
reach: {github?: {connected, login?}, repositories, git_hosts?}, personal_keys: {served,
providers}}`. `payer` is `org` when the organization keeps a key for `provider` and `none`
otherwise; `model` and `effort` are absent on a server that runs no agents; the GitHub
`login` is named to the operator only, and no key, key tail or setter is ever carried.
An engine whose hello carries `org_models` answers `factory.org_models` `GET /v1/org/models`
to the operator of a team organization server: `{provider, models: [{id, name?,
context_length?, prompt_usd_per_mtok?, completion_usd_per_mtok?}]}` from the organization's
provider catalog, cached on the server and answering 503 when unavailable. Solo and in-app
servers leave the route unmounted (404).
With `org_my_keys`, `factory.my_keys` `GET /v1/hosted/keys` answers the caller's own keys
as `{keys: [{provider, last4, at, source}]}`, `factory.my_key_set {provider, key}` `PUT
/v1/hosted/keys/{provider}` keeps one and `factory.my_key_delete {provider}` `DELETE`
forgets it. Any sign-in works; a server that cannot keep keys refuses a set as conflict.

An engine whose hello carries `org_agent_server` speaks to the organization's own
model keys and to a workstream's agent on the server. `factory.org_keys` `GET
/v1/org/keys`, `factory.org_key_set {provider, key}` `PUT /v1/org/keys/{provider}` and
`factory.org_key_delete {provider}` `DELETE` are the operator's alone; the only provider
is `openrouter`, and a key is answered back only as `{provider, last4, set_at,
set_by}`, never whole. In `server` mode every workstream has one agent on the server,
and each person who can edit it has their OWN conversation with it, which nobody else
reads (the agent's memory is per person too); it is run with that key as an ordinary engine conversation whose tools are
`workstream_pages` (read the workstream and one page, write a page, make a page,
suggest a decision) and the workstream tools `ws_tasks`, `ws_task_create`,
`ws_task_update`, `ws_task_comment`, `ws_files`, `ws_file_read`, `ws_file_create`,
`ws_file_suggest`, `ws_file_comment`; no shell, repository or machine. Each `ws_*` call is answered by the
same route a person's client uses (`/tasks`, `/tasks/{tid}` with `If-Match`,
`/tasks/{tid}/comment`, `/files`), as the asker, so the routes' rules hold: what Afi
adds to a thread is `by {kind:"afi", name:"Afi"}`, a task it makes is `done_by
{kind:"afi"}`, `came_from {kind:"chat", chat_id:"afi", name:"Afi"}` and owned by the
asker unless it names another person who can edit or Everyone, and it changes only
tasks whose `done_by` is `afi` or `chat`; a file it makes is `made_by {kind:"afi",
name:"Afi", for:<asker>}`. It writes a page directly only when its file is
`made_by` an agent and not `person_edited`, first keeping the words before as a
version; any other page, and any page with a live document, gets its text as a page
version with `reason` `agent` (Kept · not applied), which is also what `ws_file_suggest`
keeps. `ws_file_read` on a document also answers `comments` `[{thread, quote, comments: [{by,
text, at}], resolved?}]`, its passage threads, open ones first (at most 100);
`ws_file_comment {file, quote | thread, text}` answers a thread through
`/comments/{cid}/reply` or starts one through `/pages/{pid}/comments` on words the page's
Markdown says exactly once, with `block` `[]` and `block_text` the quote (the desk finds
them on the live page), as Afi; neither marks anything read for the asker, and neither
changes the page. `ws_file_read {file, from?}` on an upload whose bytes are UTF-8 text answers
them as `text` (at most 100 KiB from byte `from`, with `more_from` and `said` when more
follows); any other upload answers `said`, that it has no words to read. The desk's
Personal door answers the same shape. `factory.org_workstream_agent
{id, since?}` `GET /v1/workstreams/{id}/agent?since=` (`view`) answers `{id, state,
turn?, for?, since?, entries, seq, can_talk, cannot?}`: `state` is `idle`, `working`
(`for` is whose message) or `stopping` (`for` is who stopped it); `entries` are the
lines after `since` (at most 200), each `{seq, at, kind, by?, text, tool?, failed?,
turn}` with `kind` `person`, `agent`, `step` or `note`, all of them the caller's own
conversation; `private` is `true` from a server that keeps each person's conversation to
them (an older server, which kept one conversation everyone read, leaves it out, and the
desk then must not say "Private to you"); `cannot` is the one sentence saying why an
editor cannot talk now (another runner mode, no key, archived, budget spent), absent for
a viewer. `factory.org_workstream_agent_send {id, text, tz?}` `POST
.../agent/messages` (`edit`, 1–16384 bytes) answers 202 with the agent working; `tz`
is the sender's IANA time zone (`America/Toronto`), and every turn tells the agent the
date and time in it, or in the server's own zone when it is absent or unknown; while
it still answers the caller's previous message the refusal is `conflict` with
`detail.reason` `busy` (another person's conversation never makes it busy).
Under hello `org_agent_message_estimate`, a message can be PRICED BEFORE SEND:
`factory.org_workstream_agent_send_estimate {id, text, chat?, model}` `POST
.../agent/messages/estimate` (`edit`, a signed-in person) answers `{usd, model,
estimate, basis, approval, expires_at}` without running a model. `usd` is an
estimate (`estimate` is always `true`), reckoned by `basis`
`model_rates_turn_allowance`: the model's listed rates over a fixed turn
allowance plus the message. It is also the bound: sending the same `text`,
`chat` and `model` with `approval` to `factory.org_workstream_agent_send` runs
the turn held to `usd`, and it stops rather than spend past it. One approval
runs one message and lapses at `expires_at` (two minutes); a different text,
chat, model or agent is `conflict`. A model that is unpriced or disallowed is
`bad_params`; a project or crew monthly cap it would pass is `payment_required`;
a server that cannot price is `conflict`. Every rule an ordinary send meets
still applies; under Afi's spend permission `ask`, which refuses an unquoted
message, the approved quote is the asking, as a planning quote is. A priced
message is not a planning message (`bad_params` with `planning_*`).
`factory.org_workstream_agent_stop {id}` `POST .../agent/stop` (`edit`) stops the
caller's own answer. The agent writes as the person who asked (their rights are checked
on every write); a decision is added `proposed`. What a
turn spent is posted to the workstream's spend under the asker with `chat` `agent`.
The server's `agent.entry {id, person, entry}` and `agent.state {id, person, state, ...}`
reach only `person`, while they can see the workstream, and are relayed as `factory.org_workstream_agent
{connection, id, chat?, entry?, state?}`.

Under hello `org_workstream_agent_model` (engine and server), the
`factory.org_workstream_agent` read carries `model` and `effort`: the model the server
answers the caller's ordinary messages on, resolved as a turn resolves it for that
conversation, and the reasoning effort when the configured model names one (`:high`
and the like; `effort` is absent otherwise). Both go only to a caller with `edit`, and
only when the server answers that conversation (the server runner, a person's own
chat, or their space). A workstream answered on its driver's laptop omits both: the
server does not know that model. An approved planning quote names its own model for
its turn.

Organization workstream summaries and full reads carry `glyph` and `color`
when set, to callers who can read the project's content.
`workstream.appearance.set {connection, workstream_id, glyph, color, rev}` uses the
same write access and revision check as rename and returns the updated
`OrgWorkstream`. Send both choices, with null for an unset choice. The HTTP patch
carries `appearance: {glyph, color}` with `If-Match: rev`. Glyphs are `folder`,
`flag`, `star`, `rocket`, `globe`, `chart`, `branch`, `pin`, `doc`, `runbook`,
`deck`, `app`, `kit`, `team`, and `overview`. Colors are `rose`, `orchid`, `leaf`,
`peach`, `lilac`, `sky`, `mint`, `clay`, `sand`, `slate`, and `pink`.
Clients derive the mark's default from the project ID when a choice is absent.

An engine whose hello carries `org_myspace` serves each person's own space inside an
organization ("My space") and a person's own chats on the server. `factory.org_myspace`
`GET /v1/myspace` answers the caller's space, made on first read: `{workstream,
limit_usd, spent_usd, at_limit?}`, where `workstream` is a workstream with `space: true`,
owned by the caller and private, read further with the workstream methods (files,
canvases, agent). A space is never in `factory.org_workstreams` or the requestable list;
it refuses tasks, shares, a new owner, a parent, a rename, archive and delete
(`invalid`), and a workstream cannot be made inside it. `spent_usd` is what it has spent
this calendar month (UTC); at `limit_usd` its chats answer `can_talk: false` with
`cannot` "Paused: this month's limit for your space is reached. …". The operator's
Both the engine hello and an organization's feature list advertise
`org_work_chat_counts` when they serve `factory.org_work_chat_counts` / `GET
/v1/workstreams/chat-counts`. The counts cover the caller's own server chats
in active visible projects and their own space. Running includes stopping.
The read opens no transcripts and does not create a space.

The engine and organization advertise `org_workstream_task_activity` for
`factory.org_workstream_task_activity {ws}`, which reads the standard task
list with its optional activity map via `GET .../tasks?activity=1`. The map is
keyed by visible task ID. Each value has the last recorded task event's
`at`, `by` and `kind`. It excludes journal text and leaves read markers alone.

Under `org_chat_live_tool`, an own chat can carry `live_tool`, the last tool
reported in its active turn. Shared chat metadata never includes the field.
Its absence means there is no current tool to show.

Under `chat_message_files`, `factory.org_workstream_agent_send` takes `files`, up
to 10 ids of the workstream's files the sender can read (no folders, nothing
deleted; 422 otherwise, and on a planning message). The person's line in the
conversation carries `files: [{id, name}]`, and the agent's turn is told each
file's name and id so it opens them with `ws_file_read`; the line's `text` stays
what the person wrote. Files are uploaded first through the workstream's files
route.

The organization's administrators (the operator and every member named an
administrator) read `factory.org_monthly_cap {connection}`, and the operator alone writes
`factory.org_monthly_cap_set {connection, limit_usd}` (`GET` and `PUT /v1/org/monthly-cap`).
They return `{month, limit_usd?, spent_usd, at_limit}`. The month is in UTC. The
amount is absent until saved, and zero stops new spend. The allowed amount is
0–1,000,000 USD, to the cent. The organization checks the cap alongside the space,
workstream and chat limits before admitting turns and during task budget checks.
Factory job starts and worker leases also check it. Job dollars use the Factory
spending ledger's existing date placement.

Under hello `spending_scope_limits`, `limits.scope_get` takes `connection`,
`scope` (`org` or `project`), `id` for a project and an optional current UTC
`month`. `limits.scope_set` also takes that `month`, the read `rev` and an
explicit `limit_usd`. Null clears the scope's cap. Zero pauses new paid work.
An optional `alert_thresholds` list contains increasing percentages from 1
to 100. An empty list clears the thresholds.
The response adds `rev`, `currency`, `reset_at`, `alert_thresholds` and
`at_cap_behavior` to the monthly cap fields above, plus an
`active_alert_thresholds` list of percentages already reached. A stale revision or month
refuses the write. Operators manage the organization cap. Project viewers
can read their project's cap and editors can change it. Hello
`crew_monthly_limits` adds scope `crew`, with the crew agent ID as `id`.
The crew's owner can read and set the cap.
Receipts attribute new hosted task and chat turns to the crew they ran under.
A project's receipt also carries `split {agent_usd, chats_usd, jobs_usd}`:
its month as the project agent's turns, its other receipts (chats) and its
Factory jobs, adding up to `spent_usd`. The organization's and a crew's
receipts have no `split`.
Hello `project_at_cap_choice` adds an optional `at_cap_behavior` to a
project's `limits.scope_set`: `pause` (stop new paid work, the default),
`ask` (paid work stops until someone who can change the project answers
Keep going on its limit Ask, or sends `approve_past_limit: true` with the
cap, which lets it go on until the month ends) or
`continue` (paid work goes on; the project's spending change is pushed once
a month when it passes the limit, and the receipt reads `at_limit`). The
project receipt's `at_cap_behavior` is the saved choice, and
`past_limit_approved` is true while an `ask` project's owner has let it go
on this month. The organization and a crew refuse `at_cap_behavior`.

With hello `project_settings`, `project.settings_get {connection,id}` reads
the access-checked project document and effective rules. Hello
`project_agent_read_scope` adds `project.agent_read_scope {connection,id}`.
Send `rev` and `scope` to save the allowlist, using null to clear the local
scope. A scope contains `file_ids`, `repository_ids` and `collection_ids`.
The server applies every ancestor's scope as well. The response includes
`rev`, `scope` and `inherited`. The shared Library's collection ID is
`organization-library`. Restricted projects use the server agent. The
scope blocks web, recall and connector reads. Scoped turns open fresh model
context, and each dispatch checks that the source policy and project access
still admit the turn. With
`project_factory_policy`, `project.factory_policy {connection,id}` reads the
project's merge restriction. Add `rev` and `merge_policy` (`inherit` or
`manual_only`) to save. Manual only disables automatic merge dispatch for
project jobs. The existing merge checks apply to manual merges. Hello
`project_proof_routing` adds `proof_recipients` to the policy. The revisioned
write accepts an optional replacement list of distinct handles who can see
the project. An empty list turns off delivery. Selected recipients read
`project.factory_proofs {connection,id}`, which returns
`{proofs: [{job,title,claims}]}` after checking their current project and
repository access. The server reads claims from the original job.

`factory.org_myspace_totals` `GET /v1/myspace/totals` answers the organization's
administrators `{month, limit_usd,
people: [{person, name?, spent_usd, items, at_limit?}]}`, totals only: nothing in it
names a space's things. `factory.org_myspace_limit_set {limit_usd}` `PUT
/v1/myspace/limit` (operator, 0–10000; default 20) answers the totals. When the operator
removes a person, their space goes to the heir as one private workstream named
"<handle>'s space". Hello `org_spend_ledger`: `factory.org_spend_ledger {month?}`
`GET /v1/org/spend/ledger?month=YYYY-MM` answers the UTC month's spending as
`{month, everyone, spent_usd, rows: [{at, person, kind, usd, project?, chat?,
job?, title?}], more?, people: [{person, name?, usd}], jobs: [{job, title?,
person?, usd}]}`. `kind` is `agent` (a project agent's turn), `chat` (any other
receipt) or `job` (a Factory job's spend, in the month its ledger places it,
under the person whose start it ran on). The organization's administrators read
everyone's rows (`everyone: true`); anyone else reads only their own. A row from a
person's space names neither project, chat nor job; a job the reader cannot see has
no title. The operator's rows name `project` and `chat`. For a member named an
administrator, a row about another person's work carries `project` (and a receipt's
`job`) only when they can see that project, and `chat` only when they may view that
chat; otherwise the row is `{at, person, kind, usd}` alone. Totals, `people` and a
job row's `job` are the same for every administrator. Rows are the newest 500; `more` counts the rest. Hello `org_chat_message_count` adds `message_count` to each
own chat row: the person's messages and the agent's answers in the whole
conversation, without steps, notes or proposed cards.
`factory.org_workstream_chats {id}` `GET .../chats` lists the
caller's own chats in a workstream (`{chats: [{id, title, state, created_at,
updated_at}]}`, newest first) and, metadata only, the chats of others that the
caller may view (`others: [{id, workstream, title, owner, owner_name?, state,
last_activity}]`, newest activity first; never a line of what is said; always empty
in a space). A chat is private by default (the policy's default for chats), and a
private chat is listed only to its owner and to the people it is shared with, so
`others` is empty until someone shares a chat with the caller; v2 ruling C10 once
listed every chat of a shared workstream here whatever its own privacy, and no longer
does. The list is decided by the same decider as `factory.org_grants`. `id` is the
`chat_id` on the tasks and files that chat made. `factory.org_workstream_chat_new {id, title?}` `POST
.../chats` (`edit`) makes one (`ch_` and 26 letters or digits; an empty title is the
first message's first line). `factory.org_workstream_agent`, `_send` and `_stop` take
`chat` to read, talk in or stop one; a chat that is not the caller's is `not_found`. A
chat, and every turn in a space, runs on the server whatever `agent_runner` says. Since
`org_myspace`, the operator is no longer told a private workstream or canvas exists:
the `name_only` row is gone.

With `org_chat_transitions` and the server's `actions` flags, a chat owner can POST
to `.../chats/{chat}/project`, `.../chats/{chat}/always-on`, or `.../chats/{chat}/crew`.
The project route creates a project and moves the chat through the usual resource
move. The other routes preserve the chat and keep the new doer under the caller's
agents. Only the crew made in a project is also listed as a project doer. The chat's
access settings are retained. These actions require an idle chat. The Work list uses
`factory.org_move` with kind `chat` and a project or My space destination.

A server with hosted chats on (`CODEAF_HOSTED_URL`, deploy/org/README.md) also posts what
every hosted chat's model calls cost to the caller's space: one spend row per call, `chat`
`hosted:<chat id>` (`hosted:<chat id>:own` when the call used the person's own key), so
`spent_usd` and `at_limit` above count them and a person at `limit_usd` has their hosted
chat refused with "You have reached your monthly limit of $L, so this chat is paused. The
organization's operator can raise it in Settings." (HTTP 402 from the model door, whose every
error carries `"door":"organization"` in its envelope so a client shows the sentence as written
rather than as a payment failure; a chat's own cap, `CODEAF_HOSTED_SESSION_CAP_USD`, default 5, refuses with "This chat has reached its
spending limit of $C, so it is paused. Start a new chat to carry on."). These are HTTP
routes of the organization server with no engine method yet, answered only to a signed-in
person and only about them: `GET /v1/hosted/keys` answers `{keys: [{provider, last4, at,
source}]}` (`provider` is `openrouter` or `github`, `source` is `own` or `sign-in`, never
the key), `PUT /v1/hosted/keys/{provider}` with `{key}` answers 204 (409 "This server cannot
keep personal keys safe yet, so it did not store yours. Its operator can set that up." when
the server has no `CODEAF_SERVER_KEY`), `DELETE /v1/hosted/keys/{provider}` answers 204, and
`GET /v1/hosted/audit` answers `{entries: [{at, person, chat, kind: "git", host, repo,
service}]}`, the caller's own latest git operations. A chat reaches git through
`/v1/hosted/git/<host>/<owner>/<repo>.git/...`, authenticated by the chat's own model access
as the password; the server adds the person's GitHub access upstream.

An engine whose hello carries `org_access` serves an organization's access policy and the
grants on its things. `factory.org_resource {kind, id}` `GET /v1/resources/{kind}/{id}` (hello
`org_resource`, said beside `org_access` by an engine that has the method) answers one
resource with the caller's own `my_role` and `my_verbs`; one the caller may not view is
`not_found`. A hosted chat that read a canvas the caller may not view is `not_found` too, on
the record, its grants, its people and the resource list, with one exception: its owner, and
whoever holds manage on it, still manage it. For them the record and the list row carry
`unavailable: "source_unavailable"` with no `label` and no project as `parent`; the grants and
the people are listed, a grant can be removed, the chat can be taken out of its project
(`"project": ""`) and deleted. A role can be lowered the way a client writes it, the lower
grant first and the removal of the higher one after: a new grant (and its preview) is taken
when its subject already holds a live grant on that chat whose role has every verb of the new
one and that does not end sooner. Everything that reads what the chat holds or shares it further
(`GET /v1/hosted/sessions/{id}`, its wire and its project, a grant to someone new, at a higher
role or for longer, a move or a filing into a project, a mention, a shared copy) answers them
HTTP 403 with
`reason: "source_unavailable"` and one sentence that names the kind of thing they can no
longer open, never which one: `This chat read a canvas you can no longer open, so its
conversation and files are closed to you. Ask for access to that canvas to open the chat again.
You can still see and remove who the chat is shared with, or delete it.` The chat is on no chat
list while that holds. The app passes that refusal through as it is: a hosted method that meets
it (`agents.open`, `agents.hosted_list` and the rest) fails `forbidden` with the server's
sentence as its message and `detail: {reason: "source_unavailable"}`. A 401, and a 403 that
carries no such reason, still read `signed_out` "Sign in to <host> first." `factory.org_policy` `GET /v1/org/policy` answers the policy to any
member: `{rev, roles: [{name, verbs}], owner_role, org_role, defaults: {<kind>: {visibility}},
sharing: {who}, operator: {role, sees_private, may_govern}, agents: {may_create, may_share,
may_grant, default_scope, scopes?}, chats?: {move_by?, approvals_by?, wake_by?}}` (`chats` is present only when set, and
each field only when set: `move_by` is `owner`, the default, or `manage`, who may move a chat; `approvals_by` is `owner`, the
default, or `answer`, who approves a tool call in a shared hosted chat; `wake_by` is `view`, the default, `run` or `owner`, who
may start a hosted chat that is not running), and the default policy when none was ever saved, which
is how the server behaved before policies existed. A role is a named bundle of verbs from a
closed list (`view`, `comment`, `edit`, `run`, `steer`, `answer`, `share`, `manage`), every
role holds `view`, and the four names `view`, `comment`, `edit` and `full` are kept. Only
the operator saves one: `factory.org_policy_set {policy}` `PUT /v1/org/policy` takes the
document as the last read answered it, `rev` included, and answers the saved one (a stale `rev` is
`conflict` with the reason `stale`; a document the rules refuse is refused with the server's words). A change to who may
see anything reaches everyone it concerns as that thing's own change event, to the people who
could see it before and the people who can now, and as `org.policy_changed {rev, by?}` to
every member, who then read the policy again. `factory.org_grants {kind, id}` `GET
/v1/resources/{kind}/{id}/grants` lists, for anyone who may view the resource, the owner
(`source: "owner"`), each share on the workstream or canvas itself (`source: "share"`), each
stored grant (`source: "grant"`, or `"policy"` when the organization's policy wrote it) and,
for a canvas or a chat inside a workstream, what reaches it from that workstream (`source:
"inherited"`): `{resource, grants: [{id, subject: {kind, id}, role, granted_by?, created_at,
expires_at?, note?, source, live}]}`; a resource the caller may not view is `not_found`. An
inherited row is the workstream's owner, one of its shares (`id: "inherited:<kind>:<id>"`) or
one of its stored grants (the grant's own `id`), and its `resource` is the workstream, not the
canvas or chat asked about: it is changed or taken away on the workstream, and a client lists
it as coming from the project rather than as a share of the child it can edit. A reader that
knows only `share`, `grant` and `policy` must treat `inherited` as access it cannot change
here, never drop it. `factory.org_grant_add {kind, id, subject, role,
expires_at?, note?}` `POST .../grants` needs the share verb, and the role may hold only verbs the
caller holds on the thing: a person's own verbs, or for a server-run agent its person's verbs
cut to what the policy lets the agent do. A grant to an agent is refused with words: an agent's reach is the
policy's. `factory.org_grant_preview` takes the same params and answers `{gains, loses,
audience_before, audience_after}` without writing anything. `factory.org_grant_remove {kind, id,
grant}` `DELETE .../grants/{grant}` removes a stored grant; a share on a workstream or canvas keeps
its own methods and answers `conflict` naming them. It answers success only when its own
transaction deleted the row: a removal that read the grant but lost the row to another removal
answers `not_found` (404), and records, announces and hands on nothing, so a client never counts
another editor's removal as its own. When the item was found and the caller reaches it but the
grant is not on it (never there, or another removal took it), that `not_found` carries
`detail.reason: "grant_gone"` (the server's 404 says `reason: "grant_gone"`): only then is the
grant known to be gone. A `not_found` without it is the item's own (it is missing, or the caller
can no longer view it) and says nothing about the grant, so a client treats the removal as
unverified, as it must against a server from before the reason. `factory.org_access_batch {kind, id, expect?,
add?, remove?, shares?}` `POST .../grants/batch` (hello and the server's features
`org_access_batch`) writes grant adds and removals, and on a workstream the legacy shares of the
subjects in `shares` (`{kind, id, role}`, `role: ""` takes one out), in one transaction or not
at all. Each `expect` entry (`{subject, grants?, share?}`) must still hold when it is written:
every grant id it names still stored and live, and where `share` is given exactly that share
(`""` none); a grant in `remove` must still be there. When one does not hold the answer is
`conflict` with reason `stale` and nothing is written. Each write is allowed as its own method
allows it. It answers the grants it stored, with their ids, and the ids it removed. A server and
engine that also say `org_access_exact` take two more expectations: `exact: true` makes `grants`
the subject's whole set of live stored grants on the item, so a grant of theirs given since the
batch was worked out refuses it as well (a client that counts someone else's grant as already
standing for what it would put back relies on that grant, and on nothing else arriving); and
`share` may be expected on a canvas too. Such a server also takes `shares` on a canvas, allowed as
the canvas's own shares route allows it (Share; under "only owners share", the owner) and written
in the batch's transaction, so an older share a grant replaced is taken out only while that exact
replacement stands. A server from before the word refuses `exact`, and `share` or `shares` on a
canvas (its decode takes no unknown field; it answers 422 for a canvas share), and an engine from
before it would drop `exact`, so a client sends them only where both say the word. A server and
engine that say `org_access_batch_large` take `remove`, and each expectation's `grants`, longer
than 100: each id in one of them must be a distinct live stored grant on the item (named twice is
`bad_params`, 422; missing or lapsed, `conflict`/`stale`), so a valid list is never longer than the
rows the item holds. The engine relays up to 5000 ids in each; `add`, `shares` and the number of
`expect` entries stay at 100. Without the word each list is 100 at most.

| Request or event | Server behavior |
| --- | --- |
| `factory.org_move {kind, id, to}` → `POST /v1/resources/{kind}/{id}/move` | Moves a canvas or a chat. It needs `manage` on the item and `edit` on the destination. An unseen destination is `not_found`. Spaces, workstreams and sessions stay where they are and return `conflict`, except a hosted chat (kind `session`, id `hs_…`): for one, the move files it in project `to` exactly as `factory.org_hosted_file` does, and answers the chat with that project as its `parent`. |
| Canvas move | Answers `{resource, dropped}`. The canvas's own grants appear in `dropped` when the destination is private. |
| Chat move | Only the chat's owner can move it. A chat that is answering or an archived destination returns `conflict`. The chat retains its owner and moves its conversation folder. Moving into My space drops its own grants and leaves it only in the owner's chat list. A shared workstream's chat list still shows its title, owner, state and last activity. |
| Chat move answer | Adds `agent_usable` to `{resource, dropped}` and includes `agent_words` when the named agent is unavailable in the destination. The conversation stays readable and future spending goes to the destination. |
| `factory.org_transcript {kind, id, since?}` → `GET /v1/resources/{kind}/{id}/transcript` | Reads a registered chat or session through the current view permission. Answers `{kind, id, state, seq, entries}`. With `since`, entries begin after that sequence number. The transcript offers read access only. A missing or inaccessible resource returns `not_found`. |
| `resource.changed {kind, id}` | A chat move or a lapse of a grant on a registered resource reaches the combined old and new audience. Canvas and workstream grant lapses emit `canvas.changed` and `workstream.changed`. |

A conversation owner can create a read-only copy for an organization member.
`factory.org_conversation_share {connection, kind, id, recipient}` returns
`{id, owner, recipient, title?, created_at}`. Use kind `chat` for a server chat
or `session` for a registered Afi pane. The owner or recipient calls
`factory.org_conversation_share_read {connection, share}` for
`{share, entries: [{at, kind, text}]}`. The copy contains the retained person
and agent messages at creation time. New messages stay in the original.
The owner can remove the copy with
`factory.org_conversation_share_revoke {connection, share}`. Each read checks
membership and the source's current sharing permissions.

For a local-only Afi transcript and hello feature `org_local_conversation_share`, call
`factory.org_local_conversation_share {connection, agent, recipient}`. The
engine reads the locally held transcript by ID and uploads a fixed copy of its
saved person and agent messages as the authenticated member. The upload is
bounded to 200 messages and a 1 MiB JSON request. Read and revoke the resulting
share through the same methods. Reads recheck current membership and the
organization's sharing policy.

An engine whose hello carries `org_bots` can manage bot identities on an organization
server. The server returns each secret in its minting answer once. Lists show token
metadata and a short hint.

| method | HTTP request | Server behavior |
| --- | --- | --- |
| `factory.org_bots` | `GET /v1/bots` | Lists the caller's bots and their token metadata. The operator sees all bots. |
| `factory.org_bot_new {name, scope?}` | `POST /v1/bots` | Creates a bot and returns `{bot, token}`. The optional scope names a current organization role. |
| `factory.org_bot_token_new {bot, label?, expires_at?}` | `POST /v1/bots/{bot}/tokens` | The bot's creator mints a token. The response includes `token_id` and `token`. |
| `factory.org_bot_token_revoke {bot, token}` | `DELETE /v1/bots/{bot}/tokens/{token}` | The creator or operator revokes a token by ID. |
| `factory.org_bot_remove {bot}` | `DELETE /v1/bots/{bot}` | The creator or operator removes a bot and ends its tokens. |

Who an organization server takes a request to be: a person's token or sign-in, a
bot's token, or, only where `loopback_trust` is on (solo by default, off on a team
server), a request from the server's own computer. A request carrying a forwarding
header is never from the server's own computer unless a listed proxy names a
loopback client in `X-Forwarded-For`. Registering a runner (`POST /v1/workers/attach`
and `POST /v1/runners/attach`) follows the same setting: with it off, a runner
presents the host's access token or a signed-in person's session even from the
server's own computer, and names its handle unless its session does; with it on,
nothing changes. A bot token is refused there.

Hello `org_agent_uses` adds `uses` and `used_at` to each `factory.org_agents` row.

Hello `org_agent.handle` adds `handle` to an organization's agent wherever it is listed (`factory.org_agents`, `org.agents.reachable`, a workstream's agents, a chat's agent): lowercase, unique among the organization's agents and set once, so a rename keeps it. Agents kept before it existed get one from their name, oldest first, with `-2`, `-3`… telling apart two with the same name. A member's handle is the one `factory.members` already returns.
`uses` counts the chats anyone started with that agent (`factory.org_workstream_chat_new`
with `agent`), absent at zero; the desk draws it as "212×". `used_at` is when the caller
last started one, absent if they never did; it is never another person's, and the desk
sorts its Recent tab by it.

An engine whose hello carries `org_agents` keeps an organization's agents: a name and
instructions one person made in their space. `factory.org_agents` `GET /v1/agents`
answers `{agents: [{id, name, instructions?, owner, owner_name?, roster?, team?, mine?,
workstreams?, created_at, updated_at}]}`: the caller's own, the organization's list
(`roster: "org"`), and for the operator the ones waiting on them (`roster: "asked"`). An
agent its person keeps to themselves is never in anyone else's answer, the operator's
included; the totals count it among the space's `items`. `factory.org_agent_new {name,
instructions, team?}` (`ag_` and 26 letters or digits; name 1–60 characters and never
"Afi", instructions 1–8000 bytes, at most 100 per person), `_set {agent, name?,
instructions?, team?}` and `_delete {agent}` are its person's only. `factory.org_agent_roster
{agent, on}` is its person asking for the organization's list (`asked`; the operator's
own goes straight to `org`) or leaving it, and the operator approving or declining an
`asked` one. `factory.org_workstream_agent_list {id}` is People and rules › Agents, the
list a task's doer is picked from: `{agents: [{id, name, kind: "agent", from:
"space"|"org", owner, owner_name?, team?, by, at}]}`. `factory.org_workstream_agent_add
{id, agent}` (`edit`) adds the caller's own (Share, `from: "space"`) or one on the
organization's list (`from: "org"`) and `_drop` takes one off (`edit`, or its person); a
space takes none. Off the organization's list, an agent leaves the workstreams others
added it to; deleted, it leaves them all. `factory.org_workstream_chat_new` takes `agent`
to talk to one instead of Afi: in a space one's own or one on the list, in a workstream
one it lists. Its chats carry `agent: {id, name}`, and a message to one whose agent is
no longer usable there is refused (`conflict`). When the operator removes a person,
their agents go to the heir.

An engine whose hello carries `org_crews` serves an organization's crews to an
organization window. `factory.org_crews` `GET /v1/crews` answers `{crews: [{id, name,
owner, owner_name?, started_by, started_at?, projects: [{id, name}], chat?, mine?}]}` and
`factory.org_crew {crew}` `GET /v1/crews/{crew}` one of them. A crew is an agent whose
owner, owner_name?, started_by, started_at?, last_activity_at?, projects: [{id, name}],
chat?, mine?}], agents}` and `factory.org_crew {crew}` `GET /v1/crews/{crew}` one of them,
which also carries `messages?`: how many messages (the person's and the agent's) its
conversation holds, a count to everyone who may read the crew and never what they say.
`last_activity_at` is when the crew last did anything: its conversation's latest entry,
or `started_at` when nothing has been said since. `agents` is how many agents the listed
crews hold: each crew is its agent and the helper it brought, and neither is in another
crew. A local `crews.list` and `crews.archived` likewise answer `agents`, each member
counted once even when it is in several crews, and each local crew carries
`last_activity_at?`: the latest of a line on its log, a current member's conversation
changing, and when it was made. A crew is an agent whose
person brought helpers into its chat (`factory.org_workstream_chat_crew`); `started_by`
is that person and `started_at` when the chat became a crew (absent for a crew made
before the server recorded it). Each answer holds only the crews the caller could already
know: their own, the organization's list, the operator's waiting ones, and crews listed by
a live project they see; `projects` names those projects. No instructions or helper brief
cross, and `chat` (the crew's conversation, read through its chat resource with that
resource's own rules) is its person's only. Another crew is `not_found`.
A chat's own daily cap (hello `org_chat_day_cap`). `factory.org_workstream_chat_new`
takes `day_cap_usd`, more than 0 and at most 1000 (`bad_params` otherwise): the most the
chat may spend in one UTC day. The new chat and every row of
`factory.org_workstream_chats` carry it back as `day_cap_usd`, absent when the chat has
none. It only adds a limit: the workstream budget, the space's monthly limit and the
project, crew and organization caps all still apply. A chat that has reached it says
`cannot: "This chat has spent its daily cap. It can talk again tomorrow (UTC)."` and a
message to it is refused (`conflict`) until the UTC day turns.
With hello `org_chat_new_skills`, `factory.org_workstream_chat_new` also takes
`skills`, at most 64 organization skill ids. Sent, they are the skills the new chat
keeps in place of the organization's new-chat defaults (`new_chats` on a skill's
scope); `[]` keeps none, and leaving it out keeps the defaults. Each id must be a
skill the organization provisioned and the workstream's team allows, or the server
refuses the chat (422). The team's skill rule is still checked on every turn.

With hello `org_create_local`, the app can send `factory.org_create_local {name}`.
It starts a private team service on this computer, claims its first owner and
returns `{connection}`. Bootstrap secrets stay inside the engine. The resulting
sign-in uses the existing `factory.sessions` secure-store handoff.

Starting an organization (hello `org_setup`, v2 designs J2 and J3). `factory.org_profile`
`GET /v1/org` answers `{name, description?, set_up, by_hand?, relay?}` to anyone signed in (`relay` is the address of the relay the organization runs for its members' computers, when the operator named one);
`factory.org_profile_set {name?, description?}` `PUT /v1/org` is the operator's "Start your
organization" (a name of 1 to 40 characters, a line of at most 200 that every Afi on the
server is told). `factory.org_setup {since?}` `GET /v1/org/setup` is the operator's own
conversation with Afi about the set-up, `{agent, card?, made, set_up}`, where `card` is
what Afi's `org_propose_setup` proposed (`{workstreams:[{name, purpose?, people?,
inside?:[{name, purpose?}]}], teams?:[{name, people?}], invites?:[{name, email?, team?}]}`);
`factory.org_setup_send {text, tz?}` and `factory.org_setup_stop` work as the workstream
agent's do, and its lines are relayed as `factory.org_workstream_agent` with id `org-setup`.
`factory.org_setup_apply {card}` `POST /v1/org/setup/apply` makes the card as the person left
it in one order (teams, workstreams, the workstreams inside them, invites) and answers
`{made:[{kind, name, id, parent?, url?}], failed?, done}`; a part that fails is named in
`failed`, and the same call again makes only what is left. `factory.org_setup_by_hand`
marks the organization set up with nothing made.

**Afi's task cards** (hello `org_agent_cards`). A desk that draws them sends `cards: true`
on `factory.org_workstream_agent_send`; only that turn's agent carries `ws_task_propose`
(a task's own run never does). A proposal is a line of `kind` `cards` in the caller's own
conversation, its `text` the plain words ("Proposed 2 tasks: …") and `cards {group?, tasks:
[{title, request, done_by: afi|person, person?, owner?, due?, waits_on?, checklist?}]}`, 1 to 8 cards,
`person` and `owner` handles (absent is the caller), `waits_on` the 1-based numbers of
earlier cards; a `group` is a plan and needs 5 or more. Nothing is written until
`factory.org_workstream_agent_cards_add {id, seq, group?, tasks}` `POST
.../agent/cards/{seq}` (`edit`; only the conversation's own person): the ticked cards, as
changed, are made as tasks in order as the caller (`came_from` Afi), five or more sharing
one group that waits for Start, and a `note` line `{took: seq, tasks: [ids]}` says "Added
N tasks · <names> is told". A cards line is added once: again is `conflict`; one no longer
kept is `not_found`. If some tasks are refused after others were made, the note says
"Added k of N tasks; the rest were not added: …" with `failed`, and the line is taken.

An engine whose hello carries `org_task_work` reads and steers a task's Working
conversation: what Afi says and does while it works a task on the organization's
server (OWNER-DECISIONS 2026-11-17 §8). Unlike Afi's pane, it is shared: everyone who
can see the workstream reads it. `factory.org_workstream_task_work {ws, id, since?}`
`GET /v1/workstreams/{ws}/tasks/{id}/work?since=` (`view`) answers `{id, task, state,
turn?, for?, since?, entries, seq, can_steer, steerer?, can_revise?, can_direct?,
usd?}`: `state` is `working` while a run goes (`for` is who started it) and `idle`
otherwise; `entries` are the lines after
`since` (at most 200) in the pane's shape, a steer being a `person` line with `by`, and
the run's first line a `note` "Started by <handle>"; `can_steer` is whether the caller may
steer now, and `steerer` whether they could while a run goes (they own the task, or
started the run, or the task is everyone's and they can edit); `can_revise` is whether
their words would start a revision run now (a done Afi task with nothing working);
`can_direct` is whether they would start the work again with a new direction now (an
agent's task that was stopped, interrupted, failed or did not report back, with nothing
working); and `usd` what every run of the task has spent.
`factory.org_workstream_task_steer {ws, id, text}` `POST .../work/messages` (1–16384
bytes) answers 202 with the conversation; the words reach the run at its next step, or
start a turn of the run's own when its turn has just ended. On a done Afi task with no
run going they start a revision run and the task stays done. On an agent's task that
was stopped, interrupted, failed or did not report back, with no run going, they start
its doer again, told to go on from where it stopped and follow them. That is a Start:
the task says `running` once the doer took it; a start it cannot take leaves the task
as it was, adds a `note` saying why after the words, and is refused as a Start is
(`conflict` when the doer cannot take it); a bot's words are `forbidden`. Otherwise,
with no run going, the refusal is `conflict` with `detail.reason` `idle`; from anyone
else it is `forbidden`. A person's comment that asks for a change on an Afi task that
is running or done gets Afi's offer "Revise with this" under it, and taking that offer
(`offer` state `taken`) hands the comment's words to the run, or starts a revision.
The server's `task.work {id, task, entry?, state?}` reaches everyone who can see the
workstream and is relayed as `factory.org_workstream_task_work {connection, id, task,
entry?, state?}`.

An engine whose hello carries `org_library` keeps an organization's Library: pages its
people added on purpose, which everyone in the organization reads. `factory.org_library`
`GET /v1/library` answers `{pages: [{id, title, by, by_name?, from_workstream?,
from_name?, mine?, changeable?, created_at, updated_at}]}`, newest change first and
without words; `factory.org_library_page {page}` adds `body`. `from_workstream` and
`from_name` are said only to a caller who may see that workstream (`from_name` is "My
space" for the caller's own). `factory.org_library_add {title, body, from_workstream?,
from_file?}` (`lb_` and 26 letters or digits; title 1–200 characters, body 1–64000
bytes of text, at most 500 pages) is Add to Library: nothing else adds a page, and a
`from_workstream` must be one the caller can see. `_set {page, title?, body?}` and
`_delete {page}` are the person who added it, or the operator (`changeable`). Every
chat the server runs carries the read-only `org_library` tool beside its others.

The organization Library question log contains only questions explicitly
published by a signed-in member. Recall history stays private. Readers get up
to 50 open questions, newest first, optionally filtered by a case-insensitive
substring. The log holds up to 500 questions of 4000 bytes each. Repeating the
same open question as its author returns the existing row. Closing a question
removes it from the log.

An engine whose hello carries `org_workstream_tasks` reads and changes an organization
workstream's tasks (Workstreams v5, SPEC §2.2). Every param names the workstream `ws`
and the task `id`, the same words the desk's Tauri `workstream_task_*` commands take,
and a task and an event are the server's shapes passed through whole: a task is `{id,
ws, rev, title, request, owner, done_by, came_from, state, state_reason?, step?,
waiting_on, due?, group?, results, check?, ask?, cost_usd?, created_by, created_at,
updated_at, done_at?, answered_by?, handed_by?, for_you?, stopped_by?, run?, queue?,
title_by?, request_by?, following?, follow_updates?, spend_usd?}`, `title_by` and `request_by` being who last wrote each (`person`,
`afi`, …; server-written only, absent on older tasks), `state` one of `up_next`, `running`, `needs`,
`done`, `failed`, `interrupted`, `stopped` (Stopped by you, to `stopped_by`; Stopped by
<name> to everyone else), `no_report` (Didn't report back), or `wont_do`; an event is `{id, task, at, by, kind, text, steps?, duration_s?, offer?,
undo_until?, option?, mentions?}`, `option` being the chosen answer's id on an `answered` event; a
standing order's task names its run in `came_from.run`. A person on a task (`owner`, `done_by`, `came_from` and
`created_by` of kind `person`) is named, in every answer that carries the task, by the
name they joined with ("Abir Das"), or their handle when the organization knows none;
a task made with `owner: {kind: person, id}` alone reads back named. `factory.org_workstream_tasks {ws}` `GET /v1/workstreams/{id}/tasks`
(`view`) answers `{tasks}`: the kept tasks and every Factory job of the workstream (its
membership, else its go-ahead group) as a task with id `job:<n>`, `done_by.kind`
`factory`, its state from the job's, its Ask the job's open question and `step` "Step
4 of 4, Review"; jobs are never copied, and what a person sets on one (owner, waits,
due, heading) is kept as an overlay under its id. `factory.org_workstream_task {ws,
id}` reads one; `_task_events {ws, id, seen?}` answers `{events}`, oldest first, and
with `seen: true` (`GET .../events?seen=1`, sent only when a person opens the task on a
screen, never by an agent) marks the thread read for the caller. `handed_by` (a
PersonRef) is who last handed the task to its owner, absent when the owner took it by
their own hand. `for_you` is the reader's own and never kept: `{comments, mentioned?,
last}`, the unread `comment` lines of the last fourteen days on a task the reader owns
or that name the reader with @, not their own, and the newest of them as `last`.
`_task_create {ws, title, request?, owner?, done_by, came_from?, waiting_on?, due?,
group?, state?, words_by?}` `POST` (`edit`) answers the task, 201; `words_by: "afi"` says
the desk's Afi wrote the title and request through the person's token, and only ever lowers
trust in them (the server agent's web_fetch follows an address only in words a person wrote);
`"person"` or leaving it out changes nothing, and `_task_update` and `_workstream_request`
take it the same way; whoever asked owns it, work
from the Factory or a standing order goes to the workstream's default owner, and a
group named without an id joins that workstream's group of the same name and kind.
`_task_update {ws, id, rev, ...change}` `PATCH If-Match: rev` (`edit`; rev 0 for a
Factory task's first overlay) takes any of `title`, `request`, `owner` (send alone),
`waiting_on` (same workstream, never itself, never a circle: 422), `due`, `group`
(null clears), `state`, `state_reason`, `results`, `check`, `ask` (null clears, except a
review's: below) and `move_to` (another workstream, edit on both; the thread moves with
it). Only the owner or the person doing it ticks a person task (`state` `done`).
Stopping (`state` `stopped`) and `move_to` are the
task owner's or whoever looks after the workstream's (its steward, or full access);
anyone else gets 403 "only the task's owner or whoever looks after this workstream can
stop or move it". `waiting_on`, `due` and `group` are the task owner's or whoever looks
after the workstream's too (`org_task_stewards`, below); anyone else gets 403 "only the
task's owner or whoever looks after the workstream changes its order and heading". A
person who changes a task's `title`, `request` or `brief` without being its owner adds
an `edited` event to its thread, whose `text` names what changed ("the brief", "the
title and the brief"), so the owner sees who changed their task's words; the owner's own
changes add none.

| method | params in addition to `connection, ws` | result |
|---|---|---|
| `afi.turn.effects` | `turn, chat?` | Private creation receipts in `{effects}` |
| `afi.turn.undo` | `turn, chat?, objects:[{id,rev}]` | Per-object results in `{outcomes}` |
| `afi.permissions.get` | `action` | Viewer mode, effective permission, revision and optional audit ID |
| `afi.permissions.set` | `action, mode, rev` | Updated policy and audit ID |
| `afi.permissions.default.get` | `action` (no `ws`) | `{mode, rev, audit_id?}`: the viewer's permission for every project without its own choice |
| `afi.permissions.default.set` | `action, mode, rev` (no `ws`) | Updated default and audit ID |
| `afi.preferences.get` | none | Viewer reply and runtime preferences with revision |
| `afi.preferences.set` | `tone, brief_length, planning_model?, trust_default?, promotion_runs?, pause_seconds?, retention_days?, pause_after_runs?, rev` | Updated preferences |
| `afi.ask_answer.quote` | `id, ask, option?, text?, approved, rev` | One-use quote ID and expiry for the viewer's exact answer |
| `afi.planning.quote` | `id` (replaces `ws`), `chat?, text, seq, rev` | Quote ID, selected model, USD ceiling, sequence, revision and expiry |
| `follows.list` | none | The viewer’s visible subscriptions in `{follows}` |
| `follows.set` | `kind, id, on, rev, seen?` | Subscription, current revision and read position |
| `follows.changes` | `kind, id` | Subscription and unread thread changes |
| `follows.summary.quote` | `kind, id, model, rev, version?, draft_revision?, draft_text?` | Estimate with quote ID, revision and expiry |
| `follows.summary.get` | `kind, id, quote_id, approved, rev, version?, draft_revision?, draft_text?` | Cached or newly generated prose, revision and charged spend |
| `work.next_attention` | none | The viewer's next item in `{next?}` |
| `factory.jobs.next_gate` | `job` | The visible job's next approval for the viewer in `{next?}` |

Hello `follows.followed_at` adds `followed_at` to each `follows.list`,
`follows.set` and `follows.changes` row. It is the time the viewer started
following. It is absent for a follow kept before the time was recorded.
`followed_by` is the signed-in person who started the follow.

The hello capabilities are `afi_turn_effects`, `afi_task_policy`,
`afi_spend_policy`, `afi_reply_preferences`, `afi_ask_answer_quote`,
`afi_planning_quote`, `task_follows`, `follow_summary`, `follow_summary_draft`
and `work_next_attention`. Turn undo has a 30-second window and requires the
creation revision. External receipts use a local receipt ID and can expose an
original `object_id`, a `provider` and an `undo_unavailable_reason`.

Hello `afi_turn_receipts` (also in the server's `/v1/features`) gives the
desk's own Afi the same undo for what it makes through the person's token in
an organization's project. `factory.org_workstream_task_create`,
`factory.org_workstream_order_create` and `factory.org_workstream_file_create`
take `chat` and `turn`: the desk's Afi chat (the engine conversation's id,
1 to 128 of `A-Z a-z 0-9 . _ -`, never a server `ch_…` chat) and that
chat's turn number (from 0). Both are sent together, and only beside Afi's
words (`words_by: "afi"`, or a file's `made_by: {kind: "afi"}`); otherwise
the create is refused with 422 and nothing is made. The server keeps that
turn's receipt for the signed-in person under the desk chat's own key, apart
from every server chat, and `afi.turn.effects {ws, chat, turn}` and
`afi.turn.undo {ws, chat, turn, objects:[{id, rev}]}`, with the same `chat`
and the turn as a string (`"12"`), answer it with every rule unchanged: only
that turn's creations, only the person who made them, within the 30-second
window, at the creation revision (412 "Expected the creation revision" when
it differs), and each kind by its own conditions (a task still up next with
nothing waiting on it, an automation still off and never run, an unused link
or folder). A task created already running keeps no receipt. Undo on a
Personal workstream stays the desk's own. A chat and turn must name one turn
of one person: two turns given the same pair share one receipt list. An
older server refuses the unknown fields with 422 and makes nothing.

Hello `afi_result_anchors` says Afi's results carry their causes. A cause id
is `mail:<message id>`, `calendar:<event id>`, `slack:<channel>/<ts>`,
`job:<factory>/<number>` or `run:<automation id>/<run id>`. A `turn.tool` end
of a successful call adds `causes`, the items its arguments acted on. An
answer or update entry's `text` has the model's `[[cause: …]]` markers
removed, and `anchors` (`{at, causes}`, `at` a UTF-16 offset in `text` where
the caused sentence ends) says where they stood; streamed `turn.delta` text
never carries a marker. An `orders.list` / `orders.runs` run's `detail` and
`line` have markers removed, with `anchors` on `detail`, and `results`
(`{call, action, title?, causes}`) lists the run's successful calls that could
change something, read from the run's own conversation. An organization
`TurnEffect` may carry `causes` and `action`.

Hello `afi_order_pause_runs` adds `pause_after_runs` (0 to 100, 0 or absent
is off) to the preferences. A standing order Afi wrote (`words_by: "afi"`)
follows its author's value in its workstream: before a run would be made, if
its newest that many finished runs in a row failed (`failed`, `no_report`) or
were answered Not right, the order is switched off instead, with no run counted
and no task made, and the project's activity records the pause. A finished,
skipped, otherwise stopped or interrupted run ends the streak; a run still
waiting or working is passed over. Orders a person wrote never pause this way.

Hello `afi_permission_default` adds `afi.permissions.default.get/set`, carried
to `GET/PUT /v1/afi/permissions/{action}`: the signed-in person's own Afi
permission for one action in every project of the organization that has no
choice of its own. A project without its own choice answers
`afi.permissions.get` with the default's `mode` and `inherited: true`, keeps
its own `rev` (0), and is enforced by that mode; saving a project's own choice
ends the inheritance there, and changing the default never changes a project
that has one. The default binds only that person's Afi and cannot widen
anything: a project with no choice and no default already reads `do_it`, and
`effective` and the spend cap are still decided per project by the person's
rights there. The default has no `effective` of its own.

Policy and preference writes send `If-Match` and use revision zero before
the first save. The actions are `task_edits`, `spend`, `ask_answers`,
`mail_draft`, `mail_file` and `mail_send`. Mail requires a write-capable
connection for the viewer. Pass an approved Ask answer's quote ID to the
private `ws_ask_answer` tool. The quote covers the answer, and a delegated
answer that would resume Afi leaves the task Up next for a separate start.

On a solo factory, a private Afi turn can use `ws_task_update` to edit a
person's task under the existing `afi_task_policy` permission and the
task's normal viewer and revision checks. The tool schema advertises
`goal`, `deliverable`, `acceptance`, `inputs` and `constraints` as individual
brief replacements, and `checklist` as a whole-checklist replacement.
An existing checklist ID keeps its tick. Viewer edits exclude task state,
run results and Asks.

Private Afi's `ws_creation_context` also lists the viewer's standing orders
and their revisions. `ws_order_pause` takes an order ID and revision and
calls the viewer's order PATCH with `on:false`. The route checks steward
access and the revision, and refuses attempts by an agent to switch an order on.

To run a quoted plan, send the quoted text and chat with
`factory.org_workstream_agent_send`, `planning_quote_id` and
`planning_approved:true`. A quote binds the viewer, conversation sequence,
preferences revision and text for two minutes. Planning returns a read-only
reply to the conversation.

Follow writes carry the followed object's revision. Summary calls for a
document or page take a saved `version` or the pair of `draft_revision`
and `draft_text`. With a draft, send the editor's current text again at
approval. A moved journal or different text invalidates the approval.
Attention estimates include a reason and omit their range until three
comparable observations exist.

Hello `follow_facts` adds `followed_at` (RFC 3339) to every follow row from
`follows.list`, `follows.set` and `follows.changes`: when the viewer started
following. A follow kept before the engine recorded it has none.
`followed_by` names that person. A page or document's unseen `version`
change in `follows.changes` also carries `by`, who saved that version; an
`updated` change has no single writer and no `by`.

- Hello `workstream_task_follow` advertises `workstream.tasks.follow {ws,id,on}`,
  which sends `PUT .../follow` and returns `{following}`. A person who can read
  a task can set this private preference. Changes to the task still use the
  existing task event stream. Subsequent comments by others appear in
  `for_you`, and other thread changes in `follow_updates: {count,last}`.
  Opening the thread with `seen:true` clears both unread summaries.
- Hello `workstream_task_transfer` advertises
  `workstream.tasks.transfer {ws,id,rev,owner_id}`. It sends
  `POST .../transfer` with If-Match and returns the task. The current owner or
  whoever looks after the workstream (its steward, whoever may change its
  people and rules, or an organization operator who governs it;
  `org_task_stewards`) can transfer it to a member who can edit the
  workstream; an agent or Afi never can. The owner, revision, and handoff
  line change in the same transaction. The legacy `owner` patch has the same
  permission checks. Legacy Everyone remains collective ownership for editors.
- Hello `workstream_task_wont_do` advertises
  `workstream.tasks.transition {ws,id,rev,state:"wont_do",reason?}`. It sends
  `POST .../transition` with If-Match and returns the task with its owner and
  optional `state_reason`. Existing stop permissions apply. Open Asks close,
  and any dependent task still needs completed work.
- Hello `workstream_task_retry` advertises `workstream.tasks.retry_estimate`
  and `workstream.tasks.retry` for failed Afi tasks. Both take
  `{connection,ws,id,rev,model,cap_usd,scope:"project",file_ids?}` and send the
  task revision in If-Match. Estimate returns `{quote_id,usd,cap_usd,expires_at}`.
  Retry takes the same inputs plus `quote_id`, and returns `{task,attempt}`.
  The quote expires after two minutes and binds the person and the task,
  project and selected file revisions. The caller needs project edit and
  task stop permission. The original outcome remains in `retry_attempts`.
- Hello `workstream_task_spend` advertises optional `spend_usd` on task
  reads. It reports the settled task working-conversation spend or a visible
  Factory job's recorded lifetime spend, when a positive amount is known.
- Hello `org_task_review` (also in the server's `/v1/features`; a desk draws
  a review and its answers only where both say it) is REVIEW BEFORE DONE.
  The workstream's `rules.accepts_agent_work` says who accepts Afi's finished
  work: `""` or `"default"` (the default: the task's owner in a workstream of
  more than one person, Afi itself for someone working alone), `"owner"`
  (always the owner) or `"agent"` (Afi's done stands, as before). Only a task
  Afi does with a person as its owner is reviewed, and never a Factory task or
  a run of a standing order, whatever the rule says: the person who set the
  order up already said what each run does. A run is one the order made: of an
  order the server runs (`came_from.order_id` starts `or_`, which a client's
  `_task_create` may not name: 422 "a run of one of this project's automations
  is made by the automation; send the task without it"), or of an order a
  person's desk runs that the task's owner made (`created_by` is its owner);
  a task someone else made for the owner that says it came from an order is
  reviewed. Where the
  task is reviewed, Afi's done sets no state; the task gets an Ask to its
  owner instead, with an id that starts `ask_review_`, the title "<doer>
  finished. Accept the work?", Afi's hand-off and the brief's acceptance lines
  in `detail`, the results in `files`, and the options `accept` (Accept,
  recommended), `send_back` (Send back, with words) and `take_over` (Take it
  over). It is answered with `_task_answer` by whoever may answer the task's
  Ask, with one of those three options: words alone answer nothing in it and
  are refused (422 "a review is answered Accept, Send back with what to
  change, or Take it over"). Only the task's owner hands it to someone else
  with `ask_hand`; anyone else who may hand an Ask on only gives it back to the
  owner (403 "this work waits for its owner's review: only they hand it to
  someone else"). Nor does anyone but the owner give the task a new owner
  while the review is open, by the `owner` patch or `workstream.tasks.transfer`
  (403 "this work waits for its owner's review: only they hand the task to
  someone else"), since whoever owns the task answers its review; the owner
  hands it to one person, who then reviews it, never to Everyone (403 "this
  work waits for its owner's review: hand the task to one person, who then
  reviews it"). A task in review is not moved to another place: a place
  transfer's `release` or `inspect` of it is refused (403 "this work waits for
  its owner's review: Accept, Send back or Take it over answers it"), as is
  one of a task any other of the server's own questions waits on (403 "Answer
  the question waiting on this task before moving it"). A task moved in
  (`prepare`, `accept`) whose document says Afi's work is done, or that an
  open question's `then` makes done, is refused where the project reviews
  Afi's work to anyone but its owner (403 "Afi's work on this task goes to its
  owner for review, so only they move it here done"), whatever its
  `came_from`; a moved-in task in review is refused too, and every question on
  a moved-in task is asked (`asked_at`) when it arrives. `accept` makes the task
  done ("Accepted by <name>"), and only it releases what waits on the task;
  when another question on the task is still open the Accept is kept on it, and
  the last of them answered makes the task done. `send_back` runs Afi again
  with the words as its instructions ("Sent back by <name>: <words>"), and is
  refused (403 "another question on this task is still open; Send back once it
  is answered, or Take it over") while another question is open. `take_over`
  makes the owner the task's doer, `up_next`, as their own checkbox ("Taken
  over by <name>"). The owner's `take_back` while the review is open is that
  same answer: the thread records the review answered `take_over` and "Taken
  over by <name>", never a review cleared. While the review is open the server refuses (403) a
  `state` `done` from anyone, Afi's run included, a change of `done_by` ("…
  Accept, Send back or Take it over first, then change who does it"),
  `ask: null`, and any other question put in the review's place, and any other
  `state` but `wont_do` (`stopped`, `running`, `up_next` and the rest: "this
  work waits for its owner's review, so it cannot be stopped or restarted now:
  Accept, Send back or Take it over answers it"), which would leave the review
  open on a task no answer reaches; `wont_do`, by whoever may stop the task,
  closes it and its review. The owner may still put the review off (Later:
  the same Ask with a new `later_until`). A done that
  carries a question is refused whoever sends it ("ask or say done, not both:
  send the question on its own, and say done once it is answered"; 422 from
  `_task_update` for `state` `done` beside `ask` or `add_ask`), and changes
  nothing, so the question is asked on its own and never closed by the done.
  Before the work reaches review, a `state` `done` on a task whose Afi work
  the project reviews is the owner's alone: from anyone else, a bot of theirs
  included, it is refused whatever the task's state (403 "Afi's work on this
  task goes to its owner for review, so only they mark it done"), so nobody
  skips the review or closes a question to the owner unanswered. Nor does
  anyone else change its `done_by` away from Afi, whatever its state (403
  "Afi's work on this task goes to its owner for review, so only they change
  who does it"), which would let them tick it themselves; `wont_do` stays
  theirs. The owner's `take_back`, with or without a review, leaves every
  question still open to someone else going back to `up_next`, the owner's
  checkbox, once answered.
  A MOVE KEEPS THE REVIEW. From anyone but the task's owner (the owner this
  server kept, when it kept the task), a task moved in by a place transfer
  arrives with `came_from`, `created_by`, `undoable` and `answered_by` as this
  server kept them in the project it left; from another server a `came_from`
  of kind `order` is dropped, `created_by` is the mover, and no `undoable` or
  `answered_by` comes with it. A `done_by` other than the one it left with is
  refused (403 "only the task's owner changes who does it on the way: move it
  as it is, then change who does it"); from another server, so is a person
  other than its owner doing Afi's work where the project would review it.
  `move_to` refuses a task in review (403 "this work waits for its owner's
  review: Accept, Send back or Take it over answers it"); from anyone but the
  owner it refuses Afi's work the project reviews going where it would not be
  reviewed, or where its owner cannot edit (403 "Afi's work on this task goes
  to its owner for review, so only they move it where they would not review
  it"), and Afi's work arriving done where it is reviewed (403 "… so only they
  move it here done"). A review's answer is never undone (`undo_answer`: 403
  "a review's answer stands and is not undone"). When the owner of a task in
  review is removed from the project, or stays and can no longer edit it, the
  review ends as Take it over for whoever the task is handed to: it is their
  checkbox, `up_next` (once any other open question is answered), and the
  thread says "<owner> can no longer review Afi's work, so it is taken over by
  <name>"; with nobody to take it, the task is Everyone's, `up_next`, still
  Afi's to do. An owner lowered to view keeps their other tasks. An answer to
  a task that changed after the server read it and before its write is
  refused (409 "this task changed while you answered; read it again, then
  answer") and keeps nothing.
  ON ONE SERVER, ONLY A RELEASED TASK ARRIVES, AS IT LEFT. The server's record
  of a moved-in task is found by its id alone, whatever `rev` the move names:
  the task as one of its projects holds it, else as its latest `release` left
  it. A `prepare` or `accept` of a task another of the server's projects still
  holds, even deleted and waiting on Undo, is refused (403 "This task is still
  in another project here. Move it from there."). From anyone but the task's
  owner, a task the server has a record of also arrives with its thread
  (`events`), `sent_back`, `stopped_by` and each `assumed` line's
  `overturned_by` as the record has them, and Afi's work the project it left
  reviews arrives only where it is reviewed and its owner can edit (403 "Afi's
  work on this task goes to its owner for review, so only they move it where
  they would not review it"); from another server, an agent or a person other
  than its owner as `done_by`, on work the project would review, is refused
  (403 "only the task's owner changes who does it on the way: …"). A moved-in task one of the server's
  own questions waits on (a can't-do, a limit, a changed file, a decision's
  exception and the rest) is refused whoever moves it (403 "Answer the
  question waiting on this task before moving it"). When Afi says done on
  work whose owner can no longer edit the project, the review it raises ends
  at once as Take it over, as above, and the run is told so. Keep going on a
  pause at the project's monthly limit lets paid work past it only with the
  answer: an answer refused 409 keeps no approval.
  A RECORD IS ONLY FOR WHOEVER COULD READ IT, AND NOTHING WRITTEN ON THE WAY
  IS LOST. A `prepare` or `accept` whose record is in, or left, a project the
  mover cannot see is refused as for no task at all (404 "task not found"),
  never as one held there, and keeps nothing; that project gone, only the
  task's owner or whoever released it may use the record. The record's thread
  is kept, and each line of the document's `events` whose `id` it lacks
  follows it: from the task's owner (the record's) as written, from anyone
  else as the mover's own plain `comment` with the line's words, so none
  stands as a review, a decision, an answer or another person's word. A
  changed `done_by` is refused (403 as above) only on a task a person owns
  whose Afi work is reviewed where it left or where it arrives; from another
  server, only a person other than its `owner`, or an agent, doing Afi's work
  where the project would review it, so its owner may do it. When the
  document names another owner than a release's receipt and the mover is
  neither that receipt's owner nor whoever released it, the task was handed
  on elsewhere: it is judged as one from another server, with the receipt's
  thread before the document's lines. A `token` names one transfer: sent again
  for another project, task, `rev` or `person`, it is refused (412) and keeps
  nothing. A task released and then refused where it was going is not lost:
  send `release` again, to the project it left, under the same `token` to read
  its receipt, then `prepare` and `accept` that under a new token back into
  that project, or wherever else it may arrive.
  The task's owner, and whoever released it, may always use the record, even
  after losing the project it left: they hold its receipt already. AN IMPORT
  IS A MOVE: each task `POST /v1/workstreams/import` brings along, with `to`
  or as a new project, passes the same door in the import's own write, with
  its own lines of `task_events` as its thread (the record, a project the
  mover cannot see, a task still held here, the review, the doer, the
  server's own questions, the thread, each answered as above). A refused
  import keeps nothing: no task, file or line, no page of a `to` project and
  no new project. The same import sent again is judged by the record it
  first arrived with.
  An older server marks Afi's work done at once.
- Hello `org_task_stewards` (also in the server's `/v1/features`; a desk
  offers these to a steward only where both say it) is a steward's controls
  on a workstream's tasks. Whoever looks after the workstream (its steward,
  whoever may change its people and rules, or an organization operator who
  governs it) may, on a task someone else owns or does: change `waiting_on`,
  `due` and `group` (its order, due date and milestone), so handing a task on
  never takes its sequencing from the person who looks after the project;
  mark a person's task done for the person doing it, which needs a
  `state_reason` (422 "say why you mark it done for <name>" without one; the
  thread reads "Marked done by <name>: <why>"); and give it a new owner
  (`workstream.tasks.transfer`, the `owner` patch), except while its review
  waits (`org_task_review`, above). An older server refuses the
  first two to anyone but the task's owner (403) and a transfer to anyone but
  the owner or an organization operator who looks after the project.

TASKS START BY THEMSELVES WHEN THEIR WAITS CLEAR (hello
`org_task_starts`; owner decisions 2026-11-17, 1): when a tick or a run's `done` finishes
the last thing an Afi task waited on, and the task starts by itself, the server starts Afi
on it inside that same write, with the rights of whoever finished the work, and its thread
gains "Started: <title> is done". Whether it starts by itself is, in order: its own `starts`
(`when_ready` or `by_hand`; set with `_task_update`'s `starts` by its owner or whoever looks
after the workstream, 403 otherwise, `""` back to the default, and the thread reads "<name>
set it to “Starts when ready”"); a plan (a `batch` of five or more) nobody has started waits
for its Start, and a started plan is consent for all of it; else the owner's "Start tasks
when what they wait on is done", on unless they turned it off. Every Afi and chat task reads
back `starts_when_ready`, what that resolves to, filled when read and never kept.
`factory.org_work {}` `GET /v1/me/work` and `factory.org_work_set {start_when_ready}` `PUT
/v1/me/work` read and write the signed-in person's own default (`{start_when_ready}`). Any
other release starts nothing: a chat's task (woken on its person's machine), a task Afi
cannot take now (no model key, already being worked on) and a task that does not start by
itself stay `up_next`, unchanged, and the thread gains "Ready to start: <title> is done";
there, `running` is set only by whoever wakes the doer. On the server that is a
person's own `state` `running` on an Afi task: the server starts Afi on it in the
task's own run (the caller's rights, nobody's conversation) inside the same write, and
the task says `running` only once Afi took it; a server that cannot run Afi or a task
already being worked on is 409 with nothing changed. A person's `done`, `stopped` or
`up_next` ends a run still going on it.
An engine whose hello also carries `org_workstream_task_start` serves this Start; a desk
offers Start and Start all on an organization only where it hears that word.
Where the hello also carries `org_workstream_task_doers`, every agent doer starts the
same way: a chat's task and a named agent's (`done_by {kind:"agent", agent_id, name,
crew?}`, from the workstream's agent list, which names and kinds it) run in the task's
own seat, from the task's brief and never the chat's conversation; an agent the list no
longer names is 409. `done_by` is also a change (Change who does it): the task's owner's
or whoever looks after the workstream's (403 otherwise), never on a `running` task (403,
stop it first), a `done` one (403) or a Factory task (403); a person not in the
workstream or an agent not on its list is 422. Work that ended without finishing goes
back to `up_next`, the owner is unchanged, and the thread gains a `handed` line "from
<old doer> to <new doer>".
`org_task_crew_doer` adds `done_by {kind:"crew", crew_id, name}` for a crew on the
project's list. The task still has its own owner and run. A desk passes
`task_crew_doer: true` beside `connection`, which sends `X-Codeaf-Task-Crew-Doer: 1`
to the server. Earlier app clients read a crew as `{kind:"agent", agent_id, name,
crew:true}`.
Send back is `state`
`up_next` on a `done` task by someone other than its owner, or with a `state_reason`:
anyone who edits may do it (a person task included), and the thread line and the
task's `state_reason` read "Sent back by <name>[: <why>]" until its next change. A done
task reopened (sent back or unticked) makes every unfinished task that waits on it wait
again: one that was `running` goes back to `up_next` (a Factory task keeps its job's
state), and each gains the thread line "Waiting again: <title> was reopened". A person's
`stopped` records `stopped_by {id, name}`, and its thread line reads "Stopped by <name>";
any later state clears it. A `running` task Afi does carries `run {live, since?}`, filled
at read time: `live` false means nothing on the server is working on it, and a PATCH
`state: running` then starts Afi on it again (thread line "Started again by <name>: nothing
was working on it"); with `live` true that PATCH changes nothing. The server settles a run
a restart cut off (thread lines "Interrupted: the server restarted while Afi was working on
it", then "Resumed after the restart"; a second cut leaves it `interrupted`) and one quiet
for a minute (`no_report`). At most 3 Afi runs go at once per workstream and 10 per
organization; a start over either limit is accepted and the task, `running`, carries
`queue {place}` (read time; its place among the workstream's waiting runs, from 1) until a
place frees; Stop takes it out of the queue. A run past its spending cap (the workstream's
Start without asking, else $0.50), the workstream's budget, 60 steps or 15 minutes is
paused: the task goes `needs` with an Ask whose id begins `ask_limit_`, options `keep_going`
and `stop_here` (thread line "Paused: <title>"); answering `keep_going` starts Afi again,
`stop_here` stops the task, and neither records a decision. A running task's `run` also
carries `now` (its last step, in a person's words: the running row's second line), `steps`
and `usd` (so far; each absent while zero); a queued task has none of them. A Factory task's state is its job's (409). A stale rev is 412.
`_task_answer {ws, id, option?, text?}` `POST .../answer` is the owner's (with owner
`everyone`, anyone who edits; after a day, also the workstream's fallback), 403
otherwise; the first answer decides and records `answered_by`, a second is 409; a
Factory task's answer goes through the job's own answer door and its rules.
`_task_comment {ws, id, kind?, text, offer_for?}` `POST .../comment` (`edit`, 201)
adds a `comment` (the default), `posted`, `request_note`, `worked` or `offer` (Afi's,
under the comment `offer_for`); a comment or post never changes the task's state. A
`comment` answers with `mentions`, the handles of the workstream's people (its persons
and everyone in its teams) it names with `@handle`, `@Name` or `@FirstName`; an @
naming nobody in the workstream, or inside a word (an address), names nobody. With
`offer {event, state}` instead it takes or dismisses an open offer (`undo_until` is five
seconds on) or, with `state` `open` before then, undoes the take (the owner or the
taker). `_tasks_start_all {ws, group}` `POST .../tasks/start_all` names the group's up
next Afi tasks that wait on nothing unfinished the way a person's `running` starts one,
and answers `{tasks}` with those Afi took, now `running`; a chat's tasks are left
`up_next`. If none could be taken it is that refusal (409).
Every change publishes `workstream.changed` with `part` `tasks` and `part_id` the task.

AN ORGANIZATION WORKSTREAM'S STANDING ORDERS (hello `org_workstream_orders`; fix wave
X1). They are kept and run by the organization's server, never by a person's computer:
`orders.create` refuses an `org:` workstream with `bad_scope`, and the clock passes such
an order over. `factory.org_workstream_orders {ws}` `GET /v1/workstreams/{id}/orders`
(view) answers `{runs, orders: [{id, ws, title, does, every, zone, on,
budget_per_run_usd?, next?, runs, created_by, created_at, updated_at, rev, when}]}`;
`runs` is false on a server that cannot run Afi (no model key), which then refuses to
make one or switch one on (409). `_order_create {ws, title?, when, zone?, does,
budget_per_run_usd?}` `POST` (the steward; `when` is `every <cron or interval>`) makes
one switched on; `_order_update {ws, id, rev, on}` `PATCH` switches it; `_order_delete
{ws, id}` `DELETE` removes it. Each run is ONE task (`came_from {kind: order, order_id,
name, run}`, done by Afi, owned by the owner of incoming work, group `order:<id>`): it
starts at once when `start_without_asking_usd` covers `budget_per_run_usd`, else waits
on the Ask `order:<run>` "Run … now?" (go, skip, not_right). Go starts the workstream's
agent on the server as whoever answered; skip and not_right leave it `stopped` with the
reason. A change relays part `orders`.

ORGANIZATION ORDER TRUST (hello `org_order_trust` and the selected server's
`trust_overrides: true` from `factory.org_workstream_orders`).
`factory.org_orders.change {connection, ws, id, rev, trust}` patches one order
with `If-Match: rev`. The steward can select `asks_first`, `earning`, or
`trusted`. The returned order and list rows carry `trust` (effective under
current workstream rules) and optional `trust_override` (steward selection).
Asks first and earning require an Ask. Trusted still requires the existing
start-without-asking spend rule. Pending Asks still belong to their task owners.
A change relays part `orders`.

ORGANIZATION ORDER EDIT AND RUN NOW (hello `org_order_edit`, `org_order_run_now`).
`_order_create` takes `on: false` to make the order switched off in one write (a
reviewed copy that never runs until switched on). `_order_update {ws, id, rev, …}`
takes either `on` or an edit of `title`, `does`, `when` ("every …"), `zone` and
`budget_per_run_usd` (0 clears it), never both; the edit is checked as a new
order is, keeps `on`, moves `next` to the new schedule, and sets `words_by` when
the words change. Only a person (not an agent call) edits. `factory.org_workstream_order_run
{connection, ws, id, rev}` `POST /v1/workstreams/{ws}/orders/{id}/run` with
`If-Match: rev` makes one run now at the rev whose `budget_per_run_usd` and `trust`
the person was shown (412 when the order changed since): the run is the same ONE
task a scheduled run makes, waits on `order:<run>` "Run … now?" unless
start-without-asking covers the budget, counts in `runs`, and leaves `next` where it
was. It works on an order switched off. Steward only; 409 where the server cannot
run Afi; 403 when the project's team resource policy keeps the order out.

A TEAM'S REVIEWED STATUS (hello `org_order_team_send`).
`factory.org_workstream_order_send_to_team {connection, ws, task, text}` `POST
/v1/workstreams/{ws}/tasks/{task}/send_to_team` sends the status a standing order's
run drafted, in the words the person approved (`text`, 1 to 32768 bytes), to every
other member of the team that owns the workstream: `{team, sent_to, already_sent}`.
Each member gets it as a direct message from the sender that mentions them, so it
shows in their Inbox (`GET /v1/messages/mentions`). A person sends it, never an
agent, and only one who may change the workstream and looks after it or owns the
run's task (403). The task must come from a standing order and the workstream be
team-owned (422), and the run must be done (409). Sending the same run again
delivers nothing new: those members are in `already_sent`.

AN ORGANIZATION'S REMINDERS AND WATCHES (hello `org_order_reminders`).
`factory.org_workstream_order_create` also takes `kind` (`reminder`, `watch`, absent for
work), `says` (the line, in place of `does`), and for a watch `condition`, `look` and `once`.
A reminder's `when` may be one moment, `at <RFC 3339>` or `in 2h`; work and a watch repeat
(`every …`). A watch's `look` is exactly one of `{tool, args?}`, where `tool` is one of the
workstream's reading tools or the web (`ws_tasks`, `ws_files`, `ws_file_read`,
`ws_decisions`, `web_search`, `web_fetch`), or `{afi: true}`: the server has no shell and none
of the person's files, so `command` or `files` is 422 with that reason in plain words. Each
check is one capped, read-only turn of the workstream's agent as the order's maker, so a
watch names `budget_per_run_usd` (what one check may spend) and switching one on (create
with `on` absent or true, or `on: true`) is 409 unless start-without-asking covers that
budget and its trust is not overridden: no check runs unapproved and none asks every hour.
Afi drafts one only switched off (its private turn's `ws_order_create`, or `ws_remind`). A
reminder runs no model, so a server without one keeps and fires it. Orders carry `kind`,
`says`, `condition`, `look`, `once`, `at`, `seen` and `last_said {run, text, detail?, at}`
with `said_dismissed`. A fired reminder or a watch that spoke is NEVER A TASK and never runs
now (`order_run` is 422 for it): its line is said to the person who made it.
`factory.org_orders_said {connection}` (`GET /v1/orders/said`) is the caller's own waiting
lines, newest first: `{lines: [{ws, ws_name, order, title, kind, condition?, run, text,
detail?, at}]}`, for the Inbox (Needs you), re-read when `factory.org_workstream_changed`
names part `orders`. The engine keeps each line as one thread in Afi's Today
(`afi.today.threads`, key `order:org:<connection>/<ws>/<order>:said`); a thread dismissed
there is dismissed on the server as the list is read and left out of it.
`factory.org_order_said_dismiss {connection, ws, id, run}` (`POST
/v1/workstreams/{ws}/orders/{id}/said/dismiss {run}`) dismisses the order's lines up to
`run` and closes the thread; only the order's maker dismisses (403).

AFI'S PROPOSED MOVES (hello `organize_suggest`). `crews.organize_suggest_quote
{connection, source}` (source = the person's own space) prices one pass of the
organization's Afi model over its unfiled chats and files (up to 30) against the
projects the person can write (up to 40): `{quote_id, model, usd, expires_at, items,
projects}`, held 2 minutes and bound to exactly what the pass reads.
`crews.organize_suggest {connection, source, quote_id, approved: true}` reserves that
price in the spend ledger (Afi spend policy, My space month and org month caps), asks
once, settles at the actual cost and answers `{model, usd, suggestions: [{kind:
chat|file, id, name, to, to_name, why}]}`: only items and projects it was given, one
per item. Nothing moves; the desk shows Review moves and applies each with the chat
move and file link actions. 409 when the server has no Afi model route or the quote is
not current (anything unfiled changed); persons only.

PROJECT AGENT PAUSE (hello `project_agent_pause`). `project.agent_pause {connection,
id}` reads `GET /v1/workstreams/{id}/agent-pause` -> `{rev, paused, pause?: {by:
{id, name}, at}}`; with `rev` and `paused` it writes `PUT` with `If-Match: rev`
(steward only, never an agent). The workstream also carries `agent_pause`. While
paused, no task run (Start, Go on an Ask, retry), agent turn (the agent read says
why it cannot) or standing-order run starts by itself: an order's run waits on
"Run … now?" and its Go is refused (409) until resumed. Work already running goes
on; Stop ends it. A change relays part `workstream`.

ORGANIZATION ORDER CI TRIGGER (hello `org_order_ci_trigger`; the selected server's
`factory.org_workstream_orders` says `ci_triggers: true` where it can watch CI, i.e. it
runs Afi and holds a GitHub read grant). `_order_create` takes `trigger: {kind:
"ci_failed", repo: "owner/name"}` in place of `when`; `repo` must be one of the
workstream's `repo` sources and `budget_per_run_usd` is required, so the per-run
price is on the order before it is switched on (create it with `on: false`, show
the price, then switch on). The order reads `trigger`, empty `every`/`next`, `when`
"when CI fails on owner/name's default branch", and `ci_seen_sha` (the newest failing
commit it ran for). Every 5 minutes the server reads each watched repository's
default-branch head (commit status failure/error, or a failed/timed-out check run);
each failing commit makes ONE run per order through the scheduled-run path ("Run …
now?" unless start-without-asking covers the budget). An unlinked repository runs
nothing. 409 where CI cannot be watched; 422 for an unlinked repo or a missing budget.

`orders.events {connection, ws, id}` reads `GET /v1/workstreams/{ws}/orders/{id}/events`
with workstream read access. It returns `{events: [{kind: "trust_changed",
order_id, actor, at, previous_trust, new_trust, rev}]}` in revision order.
The previous rung is the prior override, or the effective rung before the first
override. Trust changes and audit entries commit together, and repeat writes
of the same override at the current revision are idempotent.

Hello `org_order_run_draft` adds `orders.run_draft {connection, ws, id, run}`
(`GET /v1/workstreams/{ws}/orders/{id}/runs/{run}/draft`): the exact pending
run of one standing order, read-only. The viewer needs workstream read access
and must see the task that run made under the task list's repository and
hidden-task rules; otherwise it is 404, never another run. It answers
`{workstream, order, order_title, run, task, task_rev, ask?, state, reviewable,
may_go, words, asked_at?}`. `words` are exactly what the run will be asked.
`reviewable` is true only while the task Needs and its open Ask is that run's
own `order:<run>`; `may_go` is whether this viewer may answer that Ask. Once
the run has started, been skipped or finished, `reviewable` is false, `ask` is
absent and the desk opens `task` as history instead of a draft. Go stays the
task's Ask answer (`factory.org_workstream_task_answer`).

A REQUEST INTO ANOTHER WORKSTREAM (hello `org_workstream_requests`; Workstreams final
spec, flow 7). `factory.org_workstreams_requestable {}` `GET /v1/workstreams/requestable`
answers `{workstreams: [{id, name, parent?, in, receiver?}]}`: every open workstream
the caller is in or that is not private, by name, `in` saying whether they are in it
and `receiver` its owner of incoming work (absent for Everyone).
`factory.org_workstream_request {ws, title, request?, from_ws?, from_task?}` `POST
/v1/workstreams/{id}/requests` (any member; 404 for a private workstream they are not
in, or an archived one) makes a task there: owned by the workstream's owner of
incoming work, done by that person (Afi when it is Everyone), `up_next`, `came_from`
`{kind: person, id, name, ws?, ws_name?}` naming the workstream it came from when the
caller can edit `from_ws`, and the thread line "Requested by <name>[ from <workstream>]".
The task `from_task` in `from_ws` gains "Sent a request to <workstream>: <title>". It
answers 201 `{id, ws, ws_name, title, owner, task?}`, the whole task only to someone in
the workstream.

Effective request recipient (hello `request_recipient`, EP5): each requestable row
also carries `recipient: "person" | "everyone" | "none"`. `person`: `receiver` takes
it. `everyone`: the workstream's rule is Everyone. `none`: the saved owner of
incoming work has left the organization or can no longer see the workstream, so a
request lands with Everyone and no one in particular; `receiver` is absent. The
read and `factory.org_workstream_request` use the same check, so the read never
names someone a request would not reach. Tasks already made keep their owners.

Invites (workstreams v2, J4 and J7; hello word `org_invites`). `factory.org_invites {}` `GET /v1/invites`
lists the organization's invites, each with `id`, `ref` ("invite:<id>", the name the person goes by before
joining), `email`, `name`, `team`, `team_name`, `workstreams`, `workstream_names`, `state` ("invited",
"joined", "expired"), `joined_at`, `handle` and `emailed`, and says `mailer` when the server mails links.
`factory.org_invite_create {email?, name?, team?, workstreams?}` `POST /v1/invites` makes one (or adds to the
open one for the same email) and answers `{invite, url}`; `factory.org_invite_resend {id}` makes a new link
for seven more days; `factory.org_invite_withdraw {id}` ends one nobody used. Only the operator calls those
four. `factory.org_welcome {}` `GET /v1/me/welcome` is the caller's "added you to" line, `show` false once
`factory.org_welcome_seen {}` was sent. `factory.org_person_remove {handle}` `DELETE /v1/people/{handle}/sessions`
is the operator removing someone: their workstreams go to the operator and the tasks they owned arrive in the
operator's Handed to you.

Under hello `factory.org_welcome.provenance`, `factory.org_welcome` keeps
how the caller came in after Got it: `invited_by`, `invited_by_name`, the
invite's `workstreams`/`workstream_names` and `team`/`team_name`, and
`joined_at` (when the join was carried out), with `show: false`. Someone who
came in another way gets none of these. `joined_at` is the server's proof: a
server older than this omits it and answers only `show: false` after Got it.

`factory.link_copy {factory, id}` takes a listed access link ID. It reports the
link's current `entry.status` and only copies if the link is open and the engine still
holds its secret for this sign-in. On `outcome: "not_copied"`, invite links can
return `replacement: {name?, max_uses, login?, duration_seconds?}`. Use these
choices to prefill a separate, explicit `factory.link_create` with a fresh expiry.
An expired, used-up or revoked link is never reopened. The original `{factory, ref}`
retry form continues to address an opaque held copy.

Personal sign-ins use `factory.org_sessions {connection}` (`GET /v1/me/sessions`).
The response has `factory` and `sessions: [{id, device, created, last_seen, current}]`,
limited to the caller. `factory.org_sessions_end_others {connection}`
(`POST /v1/me/sessions/signout-others`) returns `{factory, signed_out}` and preserves
the current sign-in.

Hello `org_invite_copy` adds `factory.org_invite_copy {connection, id}`
(`GET /v1/invites/{id}/copy`). Only the operator can retrieve
`{url, expires_at}` for a pending, unused invitation. It preserves the original
link and expiry and sends no email.

Hello `org_person_sessions` adds `factory.org_person_sessions
{connection, person, cursor?, limit?}` (`GET /v1/people/{handle}/sessions`).
It returns `{sessions: [{id, kind, created_at, last_seen_at?, current}], next_cursor?}`
with a default page size of 50 and maximum of 100.
`factory.org_person_session_revoke {connection, person, id}`
(`DELETE /v1/people/{handle}/sessions/{id}`) ends the single sign-in matched by
its immutable ID and returns `{id}`. Members can manage their own sign-ins,
and operators can also manage another member's sign-ins. Member removal is
a separate call.

Hello `org_person_session_network` adds an optional `network` to each session:
the coarse network of that sign-in's newest request, read through the
factory's trusted proxies. It is an IPv4 /24 (`"203.0.113.0/24"`) or an IPv6 /48
prefix, never the full address. A session that has not been used since the
factory learned this field has no `network`. The factory has no geolocation
database, so it sends no city or region.

An engine whose hello carries `org_workstream_decisions` adds Asks, views and decisions
(Workstreams final spec, "Working with other people"). A task's `ask` is its OWNER's
Ask; `asks` are its other open Asks, each `{..., decider: {id, name}}`, and the task is
`needs` while any is open. Every Ask may carry `by` (who raised it, a thread `by`),
`views` `[{by: {id, name}, text, at}]` (one per person, never the decider's) and
`against` `{decision, text, by, why}` (the Ask the decision check raised). These, and
`then` (the state its answer leaves the task in), are the server's: a new Ask sent in
`ask` or `add_ask` keeps none a client gives (its `by` is whoever sent it), the same
Ask sent again (Later) keeps what it had, and an Ask a person or a bot sends may not
take the id of one of the server's own questions (`ask_review_`, `ask_cant_`,
`ask_team_review_`, `ask_invite_`, `ask_file_`, `ask_decision_`, `ask_limit_`,
and `order:` on a run of a standing order the server runs, whose `came_from.order_id`
starts `or_`; 422 "that id is one the server gives its own questions; send the
question without an id"). A desk that runs its own order still asks its runs'
`order:` question itself. One of the server's own questions sent again with its
id is only put off: the stored question is kept whole and only its `later_until`
is taken, so its title, options, `kind` and `reversible` stay as the server asked
them. `asked_at` is the server's too: a new Ask is asked when the server receives
it, whatever `asked_at` it carries, and the same Ask sent again keeps its own.
One of the server's own questions is answered, not cleared or replaced: `ask: null`,
or another question in its place, from anyone but the task's owner (or the server's
own agent) is refused (403 "this question is answered, never cleared or replaced:
only the task's owner may take it away"). An option
may carry `decides`, the decision its answer records in one line. Under hello
`workstream_task_ask_files` an Ask may also carry `files` (up to 5 workstream file
ids it is about) and an option `picture` (the id of an uploaded image file that shows
that answer). Both are set when the Ask is raised (`ask`, `add_ask`, or an agent's
`ws_task_update`) and must then be live files of the task's workstream, a picture an
image upload (else 422); an agent may name only files its own reads see. A file
deleted later stays named and no longer opens. A task may carry
`assumed` `[{id, text, at, by, overturned_by?}]`, what its agent decided without
asking. `_task_update` also takes `add_ask` (another Ask, with its `decider`),
`ask_later {ask, until}` (Later, by that Ask's decider), `assumed` (lines to add) and
`overturn` (an assumed id; with `state_reason` the why; a done task goes back to its
doer, its reason reading "instead of “…”, <why>"). `_task_answer` takes `ask` (which
Ask; absent, the task's own); only its decider answers it (else 403 "only <name>
answers this Ask"), the task runs again only once no Ask is open, and the answer
RECORDS A DECISION in the workstream: the option's `decides`, else the question and
the answer; a changed file's question and "Keep the decision" on a conflict record
none. `factory.org_workstream_task_view {ws, id, ask, text}` `POST .../tasks/{tid}/view`
(`edit`) puts the caller's view on an Ask (`text` "" takes it away; the decider's own
is 403) and answers the task. `_task_comment {kind: request_note, decision}` records
`decision` as the caller's, from that task. A rules change (`update {rules}`) records
one decision per rule that changed, the steward's ("Tasks under $5.00 start without
asking"). A decision (`WorkstreamDecision`) gains `by_name`, `from {kind:
ask|request|rule, task?, task_title?, ask?, asked_by?, views?, replaces?}`,
`replaced_by`, `changed_by {id, name}`, `changed_at` and the state `withdrawn`.
`factory.org_workstream_decision_withdraw {id, decision}` `POST
/v1/workstreams/{id}/decisions/{did}/withdraw` and `factory.org_workstream_decision_replace
{id, decision, text}` `POST .../replace` are ITS MAKER'S ALONE (403 "only the person who
made a decision can withdraw or replace it"); the old one stays, `withdrawn` or
`superseded` with `replaced_by`, and both answer the workstream. A whole-workstream
save that changes or leaves out someone else's kept decision is refused the same way.

With hello `workstream_task_subtasks`, `factory.org_workstream_task_create`
takes `parent`, a task id in the same workstream (another is 422). Every task
carries `parent` when it has one, set at creation and never changed. A
one-task read carries `subtasks: [{id, title, state}]`, oldest first: the
parent's live children the reader can see under the task list's own
repository and hidden-task rules. Deleted children are absent. A SUBTASK
STARTS WHERE ITS PARENT STANDS: made without `waiting_on`, it waits on what
its parent waits on (leaving out a task archived since), and made with neither
`request` nor a brief, it starts from its parent's: the request "Part of
“<parent>”: <what the parent delivers>" and the parent's goal, inputs and
constraints, never its deliverable or acceptance. Both stay the subtask's own
to change. Its `request_by` is the less trusted of its parent's `title_by` and
whoever wrote the parent's deliverable (Afi's, when there is one). `waiting_on:
[]` makes a subtask that waits on nothing: the engine sends the empty list on
(it is a pointer there, so `[]` and leaving it out differ), where it used to
drop it.

With hello `workstream_task_ask_quote`, an Ask (the task's `ask` or one of
`asks`) may carry `quote: {text, kind, by?, id?, name?, at?}`: the words the
question came from (at most 600 characters), who said them, and where
(`kind` one of `thread`, `chat`, `page`, `document`, `task`, `mail`,
`slack`; `id` and `name` of that place; `at` RFC 3339). It is the raiser's
quotation, like `detail`, and not a verified record. Passing an Ask to
another person is the existing hand (`ask_hand {to}`); a note to the Ask's
author is a task comment, which reaches people through "Comments for you"
and runs no model unless it names an agent with an approved estimate.

With hello `workstream_review_on`, a workstream (summary and whole) carries
`review_on` (YYYY-MM-DD), the project's next review date, when set.
`factory.org_workstream_update` takes `review_on`; `""` clears it and any
other value that is not a date is 422. Anyone who can change the workstream
can set it; a space refuses it as it refuses other project fields.

With hello `workstream_agent_sees`, a workstream agent read carries
`sees: {workstream, reads[], not[], limited?}`, the engine's statement of
what this conversation's agent reads (`tasks`, `files`, `decisions`,
`your_chats_here`, `repositories`, `collections`, `web_pages_you_named`) and
what is out of its reach (`other_projects`, `your_mail`, `your_calendar`,
`your_slack`, `other_peoples_chats`, `your_other_chats`). `limited` says the
project's agent read scope narrows files, repositories and collections to the
chosen ones. A project-bound dock uses this conversation; the words are fixed
and a screen phrases them.

With `org_page_task_read` in hello and the organization's features, a
project page carries optional `read_by_jobs`. Project creation may set it
on an initial page. A project editor can change it with
`factory.org_workstream_page_update` at the page's revision. Older whole-project
writes preserve a page's setting. A missing value keeps legacy direct file
access and omits the page from shared task context. An explicit false also
blocks direct document reads from a task run.

`project.task_context {id}` reads `GET /v1/workstreams/{id}/task-context` as a
person with project view. It returns `{pages: [{id, title, markdown}]}` with
only explicitly shared, live pages allowed by the project's inherited agent
read scope. The Markdown has a shared byte budget. Task packets use the same
eligibility check. A task-linked runner chat binds its quote to the signed-in
caller and the shared pages. It rechecks that evidence when sending and before
model dispatch. It drops withdrawn or edited pages during a turn. Newly shared
or edited pages require another quote. A repeated approval for an already
accepted message returns the original agent to the same caller.
Automatically shared project pages travel in the current model request and
are omitted from the recorded input. Task history is scoped to current page
restrictions alongside the inherited source allowlists.

With hello `agents_send_project_task_context`, a private task-origin Afi send
may include `project_task_context: {connection, workstream_id}` on
`agents.send`. The engine uses its existing signed-in account to read the
same scoped endpoint before each primary model request of that turn.
With `agents_send_signed_project_task_context`, a client can add
`expected_signer` to the reference. The engine refuses the send if it
cannot verify this handle against the active organization credential.
Reading project documents remains optional. The evidence and model
continuation remain in memory for the authorized turn. The reference
and evidence are excluded from the engine journal and hosted transport.

THE DECISION CHECK runs in the engine's session, around `ws_task_create` and around
`ws_task_update` with `state` `done`, whichever door answers them. It calls the door's
`ws_decisions` (`{decisions: [{id, text, by, by_name}]}`, a tool the model also holds)
and, with any, asks the conversation's model one short question; for finished work it
reads the task (`ws_tasks {task}`) and up to three result files (`ws_file_read`). A
conflict makes new work and then raises the Ask, or keeps everything but `done` of
finished work, through `ws_task_conflict {task, decision, why}` — a verb the doors
answer and the model never holds — which adds the Ask to the decision's maker with
"Keep the decision" (recommended, records nothing) and "Go ahead anyway" (records an
exception). A door without `ws_decisions`, no decisions, or a reply the check cannot
read lets the call through unchanged. The organization's server answers both for its own Afi
(`internal/factory/serve/workstream_agent_work.go`), so a server conversation is checked
the same way, with the server's model; `ws_task_conflict` there is no route, only the
agent door reaches it.

COMMENTS ON A PASSAGE OF A PAGE (hello `org_workstream_page_comments`; Workstreams final
spec, "Comments attach to passages and go to people"). A thread is the desk's Personal
shape: `{id, ws, page_id, block, block_text, offset, quote, comments: [{id, by: {kind,
id?, name}, text, at}], resolved?: {by, at}, unread?}`, where `block` is the block's
path through the editor's content arrays, `block_text` that block's whole text when the
thread was posted and `offset` the code points before `quote` in it. THE SERVER KEEPS
THE ANCHOR EXACTLY AS POSTED and never says `anchored`: the page is a live document it
never parses, so the desk finds the words again in its editor on every read (the path,
then the one place in that block, then the one place on the page, else not anchored).
A post is refused 422 only when it contradicts itself (`quote` is not the words at
`offset` in `block_text`), when it has no words or more than 16384 bytes, a quote over
4000 bytes, or no block. A page holds at most 2000 threads (413).
`factory.org_workstream_page_comments {ws, page, resolved?}` `GET
/v1/workstreams/{id}/pages/{pid}/comments[?resolved=1]` (view) answers the open threads,
or every one; `_page_comment {ws, page, block, block_text, offset, quote, text}` `POST`
the same path (edit) answers 201 the thread; `_page_comment_reply {ws, thread, text}`
`POST /v1/workstreams/{id}/comments/{cid}/reply` (edit, 201) opens a resolved thread
again; `_page_comment_resolve {ws, thread, reopen?}` `POST .../resolve` (edit);
`_page_comment_seen {ws, thread}` `POST .../seen` (view) marks it read for the caller
alone; `_page_comments_for_you {ws}` `GET /v1/workstreams/{id}/comments/for_you`
answers the open threads with a comment by someone else the caller has not read. A
person's own comment is read the moment it is written. Every change relays as
`factory.org_workstream_changed` with part `page` (the page's id) and part `files`, and
a document's file counts its open threads as `open_comments`. Where hello and the
server's features both say `org_page_comment_verb`, the comment verb is enough to talk:
`_page_comment` and `_page_comment_reply` need `comment` (or `edit`), and
`_page_comment_resolve` (resolve or `reopen`) is allowed to the person who started the
thread with `comment` and to anyone with `edit`; anyone else is `forbidden` (403). A
reply to a resolved thread opens it again, so it asks the same: from a commenter who did
not start that thread it is `forbidden` (403) and nothing of it is kept; on an open
thread `comment` is enough. An older server refuses a commenter without `edit` (403) on
all three.

An engine whose hello carries `org_canvases` reads and writes an organization's
canvases, which live on its server and are kept there by canvas-core (`canvas rpc`), so
every canvas shape on these methods is canvas-core's own, passed through unchanged — the
same snapshot, op, op record, version and mark the desk reads for a Personal canvas. Each
takes `connection` and, but for the list, create and import, `id` (`cv_` and twelve
letters or digits): `factory.org_canvases` `GET /v1/canvases` (`{canvases}`, each the
canvas-core summary plus `owner`, `shares`, `private`, `my_role`, `seq`, `updated_by`,
`workstream?`; a private canvas is answered to its owner alone, never to the operator),
`factory.org_canvas_get`, `factory.org_canvas_create {title, owner?, shares?, private?,
workstream?}` (with `workstream`, hello word `org_workstream_canvases`: the canvas belongs
to that organization workstream and is reached the way the workstream is; it needs `edit`
on the workstream, and `owner`/`shares`/`private` beside it are refused),
`factory.org_canvas_update {title?, trashed?, workstream?}` (`workstream` puts it in one, or
`""` takes it out; full on the canvas), `factory.org_canvas_delete`, `factory.org_canvas_snapshot`,
`factory.org_canvas_ops {since}` → `{seq, ops}`, `factory.org_canvas_apply {base_seq, ops}`
→ `{seq, ops}` (the records written, each stamped `person:<handle>` by the server),
`factory.org_canvas_apply_checked {base_seq, ops}` → `{seq, ops}` (available with
`org_canvas_apply_checked` in hello and the organization's features, requires
edit access and an explicit nonnegative reviewed sequence, returns a conflict
with reason `stale` if the sequence changed),
`factory.org_canvas_versions`, `factory.org_canvas_version_create {label?}`,
`factory.org_canvas_restore {version}` → `{seq, ops}`, `factory.org_canvas_marks` (each
mark with `by`), `factory.org_canvas_mark_create {mark}`, `factory.org_canvas_shares
{shares:[{kind, id, role}], owner?, private?, expect?}` (`expect` on `org_shares_expect`, as
on `factory.org_workstream_shares`: the save is held to the canvas's stored grants in its own
transaction, else `conflict`/`stale` and nothing saved; a server from before the word drops
it), `factory.org_canvas_import {snapshot,
assets:[{sha, data, type, name}], from_local_id, title?}` (a laptop canvas moving in once;
again answers the first), `factory.org_canvas_asset_get {sha}` → `{data, type}` and
`factory.org_canvas_asset_put {sha, data, type, name?}` (`data` is base64). Roles: `view`
reads; `comment` adds marks and takes a hand; `edit` writes ops, versions and restores;
`full` shares, trashes and deletes; a canvas you cannot view is `not_found`. A hand is a
lease op `{t:"lease", frame, actor:"", until:"hand"}` (`until:""` lets go); `member`,
`wait`, `proposal` and `suggest` ops and reserved meta keys are `bad_params`. A write
into, or a hand on, a frame another person's hand is on is `conflict` with
`detail: {reason:"conflict", frame, holder, seq, ops}`, `ops` being every record after
`base_seq`. Text inside a frame is not these ops: it is a shared document (`org_docs`).

A comment on a canvas is a mark with words, and its `shape` says what part of a thread
it is, in the one vocabulary the desk's canvas writes. A pin (its spot, `{x, y}`) or
`{doc: "thread"}` on a block, a row or a section is a thread's first comment. `{doc:
"reply", thread}` answers the thread whose first comment's mark id is `thread`. `{doc:
"resolved", thread}` closes that thread; its words are the outcome, and it is the one
mark `factory.org_canvas_mark_create` takes with no words. `{doc: "pending"}` is a request
to an agent to write, not a comment. Anyone who may add a mark (`comment` and above) may
reply to a thread, whoever started it. Whoever can change the canvas (`edit` and above)
resolves any thread; someone who may comment and not change it resolves only a thread they
started, and is refused another's (HTTP 403, reason `role`) in canvas-core's words (`Only
whoever started this thread, or someone who can change the canvas, can resolve it.`). The server
says which the caller is to canvas-core (`commenter: true` on the request for a caller
below `edit`), and canvas-core holds the rule. A resolved thread takes no more replies:
a reply to one, as `factory.org_canvas_mark_create`, as a `mark` op or as Afi's `doc-reply`,
is refused in canvas-core's words, `This comment thread is resolved.` (HTTP 409, reason
`stale`, from the two canvas routes; the command route answers it as its refusal), and
nobody is told of a reply that was not kept. Who wrote a mark is said by the
server, never by the request: it sends the signed-in caller to canvas-core as the
request's `author` (`person:<handle>`, the value it sends as `actor`), writes that value
over any `by` a mark's `shape` carried, in `factory.org_canvas_mark_create` and in a
`mark` op alike, and refuses a `by` that is not text (`bad_params`). A client sends no
`by`; it reads the writer as `by` on the mark (and `shape.by` on a thread and a reply).
The server reads these shapes and no others. A comment and a reply reach the canvas's other readers' `factory.org_activity` as
`New Canvas comment` and `New Canvas reply` with `target: {kind: "canvas", object: <canvas
id>, sub: <first comment's mark id>}`; a resolution, a request to write and a mark with no
words are not news. A comment on a picture try its author has not shared or used tells
nobody else. A hosted session that reads a frame (`org_canvas`) is told its comments as
threads: `comments: [{id, frame, node?, by, at, text, resolved?, resolution?, replies:
[{id, by, at, text}]}]`.

`factory.org_canvas_command {workstream, args, input?, files?}` → `{output}` (hello
`org_canvas_command`) runs one `canvas` command line in an organization workstream as the
caller: `args` are the words after `canvas`, `input` its stdin, `files` the files it names
by plain name. It is the desk's Afi drawing an organization window's canvases on the
server rather than the laptop, through the same checks as the server's own agent: only that
workstream's canvases, view to read and edit to change, `new --title T` made in its Files;
`look`, `render`, `export`, `trash`, `members`, `--root`, `--out`, `--worker` and `--wait`
are refused. A read answers the caller's own view of the canvas: `show`, `marks` and
`asset list` leave out a picture try its author has neither shared nor used, the comments
on it and its picture, for everyone but that author, and `marks --unread` does not mark
read a comment the caller is not shown. It still hands each unread comment over once: where
a comment is hidden from the caller the server itself records which ones it handed over, so
asking again answers only what is new, and a comment it handed to one person's Afi is not
handed to another's. The command is also run for the caller
(`WORKAF_CANVAS_VIEWER=person:<handle>` in its environment, never a flag), so a canvas
program that knows a viewer reads as them by itself. A file in `files` needs a plain name, and a
failure that is the server's own answers one fixed sentence (HTTP 500), never a path. `doc-reply ID THREAD --text T` answers a comment in its own thread and asks
what the caller's own reply asks: the comment permission on the canvas, not edit, and a
thread the caller can read (a comment on a picture try its author has not shared is that
author's alone). The reply is written as the agent, the canvas is not marked as changed,
and its other readers' `factory.org_activity` is told `New Canvas reply`. The verb has
its own word, `org_canvas_reply`, in hello and in the organization's `GET /v1/features`
(where canvas-core runs): a client sends `doc-reply` only when both say it, and an
older server refuses the verb as not available on the organization's server.

The event `factory.org_changed` `{connection, kind, id}` says a team or workstream
changed on an organization's server, so a window showing that organization reads it
again instead of polling. Once a connection has answered any of the methods above,
the engine follows its `GET /v1/events` with the same session and relays the
server's organization kinds, already filtered to what this person may see:
`kind` `team.changed` (a team was made, renamed, deleted or its members changed;
read `factory.teams`), `workstream.changed` (made, edited, owner or shares changed;
read `factory.org_workstream {id}`, which answers `not_found` once it is no longer
visible), `workstream.removed` (archived or purged; drop it), `canvas.changed` (a canvas
was made, written, renamed or shared; it also carries `seq`, the seq it reached, and `by`,
the handle that wrote it, so a window already at `seq` reads nothing and any other reads
`factory.org_canvas_ops {since}`), `canvas.removed` (deleted or no longer shared with
you; drop it), `resource.changed` (who may see a chat, a file or an agent changed: `id`
is its id and `part` its kind; drop what you kept of it and read it again) or
`org.policy_changed` (the organization's access policy changed: `id` is `"policy"`, `rev`
the policy's rev; anything may now be seen differently). A `workstream.changed` from a
server with `org_workstream_parts` also carries `part` (`page`, `versions`, `plan`,
`wakes`, `suggestions`, `jobs`, `spend`, `files` or `workstream`), `part_id`, `by`, `rev`,
`deleted` and, for `files`, `flagged`, so a window can read just that part. `connection` is the
`wakes`, `suggestions`, `jobs`, `spend`, `tasks` or `workstream`), `part_id`, `by`, `rev` and
`deleted`, so a window can read just that part. `connection` is the
id the methods take. For example:

```json
{"event":"factory.org_changed","seq":812,"data":{"connection":"fc_acme","kind":"workstream.changed","id":"ws_01JD…"}}
```

**A job in an organization workstream answers to that workstream.** A job belongs to
the workstream whose go-ahead started it (`desk.policy_group` `ws_…`). On a team
factory, every `POST /v1/jobs/{id}/<verb>` (stop, steer, priority, prioritize, reply,
nudge, recheck, request_changes, undo and the rest) needs the job's person, `edit` on
its workstream, or the operator; a job with no person needs `edit` on its workstream.
`follow`, `brief_seen` and `scout` only need sight of the job, and `take`/`release`
keep the lease desk's own person rule. A job outside every workstream with a person is
changed only by that person or the operator (it used to be anyone who could read the
repository). The refusal is 403 `reason: "not_job_person"`, `error` "only @santosh and
people who can edit this job's workstream can do this" (`job_person` absent when the
job has none). Undo of a stop is allowed to whoever stopped it and to the job's person.
A job is seen only with read on its repository AND `view` on its workstream: the
queue, `GET /v1/jobs/{id}` (404), the record and `activity`/job events leave it out.
A sign-in whose token row names no one sees no workstream job and acts as no one's
person, where it used to read as the server machine's own GitHub login.

An empty `id` means the stream dropped and the server could not replay what was
missed; the engine then sends one `team.changed` and one `workstream.changed`, both
with `id` `""`: read both lists again. A dropped stream is otherwise reopened with
`Last-Event-ID`, so nothing is lost. Following ends when the connection is detached,
its sign-in changes, ends or is refused, or the engine stops; the next organization
method starts it again.

An engine whose hello carries `org_presence` also says who is in an organization
item and who changed it. Every `factory.org_changed` carries `by`, the handle of the
person who made the change as the server stamped it from the sign-in (`""` on a
resync and from an older server).

`factory.org_presence {item: {kind, id}, part?, editing?, left?, client?}` is
`POST /v1/presence`, a heartbeat the desk sends every 10 s while the item is open:
`kind` is `workstream` (or `canvas`, on a server that keeps canvases), `part` the
page or frame the person is on (`""` for the item itself), `editing` whether they
are typing in it, `client` a window id so two windows of one person are told apart,
and `left: true` once when the item closes. A person not heard from for 30 s has
left. The answer is `{item, here: [{handle, part, editing}]}`, who is on it now,
one row per person and part. An item the caller may not view is `not_found`. The
server publishes only a CHANGE to that list (an arrival, a move to another part,
editing starting or stopping, a leaving or a silence), relayed as the event
`factory.org_presence {connection, item, here}` to those who may view the item:

```json
{"event":"factory.org_presence","seq":813,"data":{"connection":"fc_acme","item":{"kind":"workstream","id":"ws_01JD…"},"here":[{"handle":"santosh","part":"pg_retry","editing":true}]}}
```

With hello `org_presence.afi` a beat may also carry `afi: {state: "drafting", frame}`
while the person's own Afi drafts on that frame (`""` for the whole item; a sheet has no relayed document
awareness to say so). Their row in the answer and the event then carries the same
`afi`, kept for the same 30 s; a beat without it, or with `afi: null`, clears it,
and a change is published like any other. Only the state and the frame travel,
never the ask or the suggestion. A desk that never sends it never sees the field.

Presence is not kept: a restarted server knows nobody until the next beat. Carets
inside a document are not presence; they travel with that document's awareness.

`factory.org_activity` (hello `org_activity`) reads the signed-in person’s profile
notifications from `GET /v1/profile/activity`. The response has `notices` and `more`. To
page backward, send the last notification’s millisecond timestamp and ID together.
`factory.org_activity_update` posts to the same route. `read` marks an ID as read
while preserving its history. `notices` records newly observed, accessible sources
for the same profile; a notice dated more than a day ahead of the server's clock is
refused with the rest of its batch, because it would never age out. Notification IDs make
retries idempotent. Each new team membership writes one notice for the person added,
with a `team` target. The server keeps a
notice for 90 days: a first-page read forgets older ones for everyone, read or not,
then looks through the reader's tasks for news no write recorded (a Factory job's task)
and writes only what the history does not hold yet. Its cost follows the number of
workstreams the reader can see, not their tasks, and of each workstream's threads it
reads only what was said within those 90 days.

For you's marks (hello `inbox_marks`) are one state per person per item: `{key, read?, done?,
cleared?, snooze_until?, at}`, where `read` and `done` are the item revisions the person
read and marked Done, `cleared` is the Done revision they took off their Done list (still
done; while it equals `done` the item is listed nowhere until a new revision), all opaque
to the engine, `snooze_until` is when Remind me later ends (ms), and `at` is the keeper's
stamp at the last write (ms). In an organization they are kept by its
server per signed-in person: `factory.org_inbox_marks {connection, since?}` is `GET
/v1/profile/inbox-marks?since=` and `factory.org_inbox_marks_set {connection, marks}` is
`POST /v1/profile/inbox-marks`. In Personal this engine keeps them in
`<home>/v3/inbox_marks.db`: `factory.inbox_marks {since?}` and `factory.inbox_marks_set
{marks}`. All four answer `{marks, at}`: a read the marks written at or after `since`
(every one when it is 0 or absent), a write the marks as kept. The keeper stamps a write
inside the transaction that keeps it: its clock, or one past the person's newest mark when
that is later, so a person's stamps rise in the order their writes are kept. A write's
`at` is that stamp. A read's `at` is where the next read starts, which it passes as
`since`: one past the newest mark it answered, or `since` again when it answered none
(0 for a first read of no marks). It is never the keeper's clock, so a write kept a moment
after a read answered is not skipped; a reader may ask a little earlier and hear marks
again, which changes nothing. A written mark is `{key, read?, done?, cleared?,
snooze_until?}`: an omitted field is left as it is, `""` (or `0`) clears it, and last write
wins. A key is 1 to 300 bytes, `read`, `done` and `cleared` at most 200, and one write at
most 500 marks; anything else is `bad_params` (the server answers 400) and nothing of it is
kept.
A read answers at most 3 MiB of marks (as JSON), ending between two writes, and then says
`more: true`: read again at once with its `at` as `since`. One write's marks always fit,
so every read moves on, and an answer never passes the 4 MiB an engine reads. A person
keeps at most 10000 marks: a write past that forgets the least useful first, oldest first
within each (a Done taken off the Done list, then a mark neither Done nor reminding
later, then the rest), never its own marks. A full read (and the activity history's first
page) first forgets every mark nobody wrote for 90 days, as the notices of that age go, except a Done still on the Done
list (`done` set and `cleared` not equal to it), which is kept until the person takes it
off, and a mark whose Remind me later is ahead or ended less than 90 days ago; a mark whose
parts were all emptied is kept until then, so a read since hears of it.
Events `inbox_marks.changed` `{connection?, at}` after every write that succeeded through
this engine, to every window; `connection` is absent for Personal.

`factory.org_profile_appearance` (hello `org_profile_appearance`) reads the signed-in
person's own appearance from `GET /v1/profile/appearance`: `{handle, name, avatar_url?,
operator, screen_name?, badge_hue?}`. `factory.org_profile_appearance_set {screen_name,
badge_hue}` `PUT`s it and answers the same shape: a screen name is 1 to 39 letters,
digits, hyphens or underscores and is `conflict` when another member holds it, and the
hue is one the server offers. Each person the server lists then carries `screen_name`
and `badge_hue`.

Both the engine hello and an organization's feature list (`factory.features`, `GET
/v1/features`) advertise `org_activity`, `inbox_marks`, `org_profile_appearance`,
`org_canvas_command`, `org_canvas_reply`, `org_chat_payer`,
`org_coding_chat_project` and `org_factory_spend`, each when it serves those methods and routes. A client offers one
on a connection when both say the word, because an engine may be attached to an older
server.

`factory.org_workstream_activity {id, since?, limit?}` is
`GET /v1/workstreams/{id}/activity`: every recorded change to the workstream and its
go-aheads, oldest first (at most 500, the newest), as
`{id, events: [{id, at, kind, verb, object, handle, detail, actor}], people}`. `verb`
is the words a person reads (`created workstream`, `changed workstream`, `changed
sharing`, `changed owner`, `archived workstream`, `changed go-aheads`, and the page,
plan and job verbs); `detail` names the fields that changed, never their words;
`handle` is who made it, stamped by the server. A workstream the caller cannot see is
`not_found`. Changes to teams and to the factory's rules, routing, spending defaults
and settings are recorded the same way and read in the factory's activity list
(`object` `team:<id>` or `factory`).

An engine whose hello carries `factory.group_policy` and `factory.waits_set`
(and capabilities `group_policy: true`, `waits_on: true`) serves go-aheads the
factory follows by itself. `factory.features {factory}` answers `{features}`, what
that one factory keeps (`GET /v1/features`): `group_policy` and `waits_on` (a factory
with a store), `keyed_create` (the keyed create rule below), or `[]` from a factory
older than the route. `factory.policy_get {factory, group}` and
`factory.policy_set {factory, group, stopped, allowances}` (`GET /v1/policy?group=`,
`PUT /v1/policy`) answer `{group, version?, stopped, owner?, updated_at?, spent_usd,
allowances: [{id, jobs, cap_usd, ends_at, spent_usd, state}]}`; a set replaces the
group's whole policy and its caller becomes its owner (on a team, only the owner or
the operator may change one someone keeps: `forbidden`). When `group` is an organization workstream's id, only those who can see that
workstream read its policy (`not_found` otherwise, as for the workstream itself) and only
those who can write it set one (`forbidden`). `group` is 1–200 plain
characters; at most 50 allowances, each a distinct id of 1–64 of `A–Z a–z 0–9 . _ : -`,
1–200 distinct job numbers, a cap above 0 and at most 10,000, and an RFC 3339
`ends_at`, kept as sent; anything else is `bad_params` before it is sent. `state` is
`ended` once the policy is stopped or `ends_at` has come, `spent` once the jobs the
allowance started spent its cap, else `active`. `factory.waits_set {factory, job,
waits_on, expect?}` (`POST /v1/jobs/{id}/waits_on`) replaces the jobs one job waits on
(0–20 distinct others on the same factory, no circle) and answers `{factory, job,
waits_on, current?}`. After every poll — on a team server (`codeaf factory serve`) every
tick of its own poll, with or without a GitHub grant and with no app attached; on the
app's own local factory only while the app runs with its runner on (`factory.local_run`,
which needs `factory.setup_connect` first), never after the app quits — the factory starts a covered job that never ran
and sits in Backlog once every job it waits on has merged, while one allowance naming
it is active and the job is not someone else's; each started job holds its budget
(lowered to what is left of the cap) until it finishes. A started job carries
`policy_run` (the allowance id) and its start record `auto_started` with detail
`allowance <id>`; a covered job not yet started carries `blocked {by: waits_on|policy,
reason, job?, allowance?, since?}` — a full cap reads "its go-ahead's cap is spent" when
the allowance's jobs spent it and "its go-ahead's cap is held by jobs already running"
when running jobs only reserve it — and every job answer, `factory.queue` rows included,
carries `waits_on` and `waiting_on`.
Stopping, ending or withdrawing an allowance starts nothing further and stops nothing
already running.

A Factory job create (`POST /v1/jobs`, or `POST /v1/issues` when it opens the
GitHub issue first) sent with an `Idempotency-Key` header is remembered for 24
hours per caller, route and key, so a resend with the same key does not make a
second job or issue, within two limits. The caller is the exact `Authorization`
and `Cookie` headers: a resend under a new bearer or a rotated session cookie is
not matched to the first answer and runs as a new create. And the answer is saved
only after the create has committed, so a Factory that stops between the two runs
the resend again. A Factory with this rule lists `keyed_create` in
`GET /v1/features`; an older one keeps every keyed answer, a refusal or a 5xx
included, for 24 hours, so an engine sends a create key only to a Factory that
lists it. An answer given before the create wrote anything carries
the response header `X-Codeaf-Phase: pre-mutation` and is not kept, so the same
key runs the create again. Such answers are refusals of the request (a bad field,
a repository the caller cannot see or that is off, a missing pipeline), sign-in and
read failures, GitHub's own 4xx refusal of the issue, and GitHub not answering
before the issue request was sent. An answer given once the issue request may
have reached GitHub or the job exists is replayed unchanged, including a 5xx or
408. Examples are a lost or 5xx GitHub answer, or a job made whose start failed.
After an `uncertain` keyed create, resend the same key: a create that wrote nothing
runs again, and one that did returns its first answer. If that is the same failure
again, read the queue, since the job or issue may exist. A create without a key is
never replayed. Worker and runner routes keep their own rule: a 5xx, 408 or 429 is
never kept, and a report refused as invalid is checked again.

`factory.job_create` keeps `title` trimmed and separate from literal `text`,
including details whitespace in the job ask and body; empty details stay empty.
Neither field lifts
terminal chips or changes budget, approval steps, rounds, effort or security.
The job title alone supplies the draft PR title. Existing jobs are not rewritten.
The method, reply, `factory.job_actions` hello feature and error codes are unchanged.
Factories without the separate-title capability retain their prior behavior.

With hello feature `factory.chat_handoff`,
`factory.chat_handoff {agent, factory, repo, title, assignee, text?, …}` takes
the backlog options for `factory.job_create` (including `folder` in place of
`repo`, `workstream`, and the optional retry `key`). It requires a named,
locally held chat and an assignee. The job carries the source chat reference
and its saved person and agent messages under the existing job text limit.
The Factory applies the ordinary create permissions. The handoff queues the
job in the backlog and spends nothing. The normal job-start flow applies.

When both hello and the Factory's feature list contain
`factory.chat_handoff.start_now`, ask `factory.chat_handoff_quote` with the
handoff fields, `start:"now"` and a fresh UUID `client_id`. It returns
`{quote_id, cap_usd, expires_at}`. On confirmation send the same fields and
`quote_id` to `factory.chat_handoff`. Changes to the saved chat, chosen
pipeline, assignee or budget require a new quote. The first job document
contains the chat copy and queued run. The Factory's keyed create receipt
returns the same job for a matching retry. Use `factory.job_create_status`
to resolve an uncertain acknowledgement. A named workstream must be editable
by the caller, and its revision is bound to the quote. The Factory commits
membership and the queued job together before a worker can take it.

`factory.job_create` also accepts these optional fields. Engine capabilities are
`create_issue`, `create_group` (group and milestone), `create_budget`,
`create_key`, `create_split_from` and `job_context` (the separate attachment write
below). Each is true when the engine carries that feature end to end; an older
engine omits it or answers false. These flags describe the engine; the attached
Factory may still be older than a feature. `create_key` alone also describes one
Factory: `factory.capabilities` takes an optional `factory`, and `create_key` is
true only in an answer naming a Factory whose `GET /v1/features` lists
`keyed_create` (it keeps a keyed create's answer only once the create wrote
something). Without `factory`, or for a Factory that does not list it or cannot
be asked, `create_key` is false. A Factory without the word keeps every keyed
answer, a refusal or a 5xx included, for 24 hours, so the engine never sends it
a key: it asks the Factory again on every create with a key, and to a Factory
that does not list `keyed_create` that create answers `conflict` with
`detail.reason: "factory_too_old"` and no create is sent. A create without a key
is sent as before and asks nothing.

| Parameter | Rule |
| --- | --- |
| `open_issue` | Boolean, default false. True sends `POST /v1/issues`: open one GitHub issue using only `title` and `text`, then create the job tied to its number. False sends `POST /v1/jobs` and opens no issue. |
| `group`, `milestone` | Opaque labels, trimmed, at most 200 characters each, with no control characters. Empty means none. |
| `budget` | Initial job budget in USD: one of the standard steps, 5, 10, 20 or 30. Recorded as a budget action before starting; a start now or later keeps it instead of taking the pipeline default. |
| `key` | A create key of 1–128 characters from `[A-Za-z0-9._:-]`, sent only as the create request's `Idempotency-Key` header, and only to a Factory that lists `keyed_create`. `key: ""` is the same as no key (`omitempty`): no header is sent. |
| `split_from` | Integer at least 1, naming a job held by the same Factory that the caller can see. Stores the job this new job was split from. An explicit zero or negative number is `bad_params` before sending. |

The Factory stores group and milestone outside the description.
`factory.job`, queue rows and `current` carry the labels when present.
Those reads also carry `split_from` when supplied, omitted otherwise. The parent
job stays unchanged. The new job's own activity adds one line, `split from #N`.
Split lineage leaves normal pipeline stamping, step briefs and run-as-new
cleanup behavior in effect; it is stored separately from `from_job`.

A missing or hidden `split_from` parent is the same Factory 422 refusal, mapped
to `bad_params`, before any job or GitHub issue is made, including with
`open_issue: true`.

Bad extras answer `bad_params`, naming the field and limit, before anything is
sent. The Factory also validates extras before opening an issue or making a job.
A Factory's 422 strict-decoder refusal of `group`, `milestone`, `budget`,
`issue` or `split_from`, or the issue create route missing (a 405 there, or a 404
whose body is the Factory's `factory endpoint not found` or is not its JSON),
answers `conflict`
with `detail.reason: "factory_too_old"` and the existing update instruction:
"This factory doesn't support that yet; nothing was changed. Update the factory
to use it." No fallback request is sent. Any other 404 on the issue create route,
such as the Factory's own "repository not found" for a repository the caller
cannot see, stays `not_found` with the Factory's words. A 501 stays `engine` with
"this factory does not provide that action"; GitHub and sign-in refusals retain
their existing mapping. A timeout or 5xx stays `uncertain`.

The reply is unchanged: `FactoryJobActed` with `action: "create"`, `job` and
optional `current`. On a Factory that lists `keyed_create`, a resend with the
same key within 24 hours does not make a second job or issue; a different key
creates a separate job. After an `uncertain` create, resend the same key, never
a new one, and if the answer is still uncertain read the queue before trying
again. Two limits remain: the Factory matches a resend by its exact
`Authorization` and `Cookie` headers, so one sent under a new bearer or a
rotated session cookie runs as a new create, and it saves the answer only after
the create has committed, so a Factory that stops between the two runs the
resend again. With none of the new fields, the route, body and absent
idempotency header are unchanged.

`factory.job_create` takes `workstream` (an organization workstream id, `ws_…`),
passed to the factory as `POST /v1/jobs {workstream}`. The factory checks the
caller can edit that workstream (403 otherwise, 404 when they cannot see it, 409
when it is archived) before the job exists, and the job joins the workstream in
the same request, as `PUT /v1/workstreams/{id}/jobs/{job}` would. On an
organization server a signed-in person reads the repositories turned on in Repos
(the organization's) besides those their own GitHub sign-in reads; a job on one
they read ONLY through the organization must name such a workstream, or is
refused 403 with "Make this job in a workstream you can edit: this repository is
the organization's." The operator is never asked for one. An older factory
ignores the field, so a desk that sends it still adds the job to the workstream
itself afterwards; that add is a no-op when the job is already in it.

Under hello `factory.job_from_task`, `factory.job_create` also takes
`from_task`, a task of that `workstream` the new job takes the place of (`POST
/v1/jobs {workstream, from_task}`; `bad_params` without `workstream`). The app
sends the task's title and request as the job's `title` and `text`. Once the job
has joined the workstream, the task is gone from its list and the job's task
(`job:<n>`) keeps the task's owner, what it waits on, its due date and heading,
and its whole thread with who read and follows it, ending with a `handed` line
"from <doer> to the Factory as job #<n>"; every task that waited on it waits on
the job's task. Only the task's owner or whoever looks after the workstream may
hand it (403), a task already a Factory job is 422, one that runs or is done is
409, and a task not in the workstream is 404, each before the job is made. A task
waiting for its owner's review is refused to anyone (403 "this work waits for
its owner's review: Accept, Send back or Take it over first, then change who
does it"), and Afi's work the workstream would review is refused to anyone but
the task's owner (403 "Afi's work on this task goes to its owner for review, so
only they change who does it"): both before the job is made and again when the
task gives way to it, where a review opened meanwhile keeps the task and the
job stays as made. A
factory whose `GET /v1/features` does not list `job_from_task` would make the job
and leave the task beside it, so the engine refuses `from_task` to it as too old
(`conflict` with reason `too_old`) before sending anything.


An engine whose hello carries `factory.stop_any_version` accepts
`factory.job_stop {factory, job, expect?}` and
`factory.job_step_stop {factory, job, step, expect?}`. An omitted `expect`
is accepted; when supplied it retains the existing shape, including a positive
`version`. On an active job, a mismatching `expect` does not refuse Stop.
Step Stop still requires the named step to be current and running, and refuses
finished or publishing jobs. Ended jobs retain their existing `stale` or
`conflict` refusal; permissions are unchanged. Replies remain `FactoryJobActed`
and errors retain their existing codes, including `bad_params` for malformed
requests. Other job actions retain their guards except Pause and Resume, described below.

`factory.setup_github` in hello features says the engine can connect the
first run's GitHub in the browser with GitHub's OAuth device flow. It is
announced only by a build that names an OAuth app (the client ID stamped in at
build time, or `CODEAF_GITHUB_CLIENT_ID`); without one the three methods are
`unknown_method` and setup offers the gh login and a pasted token.
`factory.setup_github_start {caller}` answers `FactorySignIn` (`flow`,
`factory`, `user_code`, `verification_uri`, `interval`, `expires_in`), the
shape `factory.sign_in_start` answers; GitHub's device code stays in the engine
and a second start from the same caller replaces the first. The scope asked
for is `repo`. `factory.setup_github_poll {flow, caller}` answers
`{state: pending|signed_in|expired|denied, interval?, message?, github_token?,
view?}`; a poll sooner than `interval` is answered `pending` without asking
GitHub, and `slow_down` raises `interval`. On approval the engine connects the
token exactly as `factory.setup_connect {source: token}` does and only then
answers `signed_in` with the setup `view` after the connect and the token,
once, as `github_token`, for the app to keep in its Keychain as it keeps a
pasted token. It is the only answer of the setup wire that carries a secret. A
connect that fails is that connect's error, and the flow is over either way.
`factory.setup_github_cancel {flow, caller}` forgets the flow. Another
caller's flow, an ended flow and an unknown one are `not_found`.

`factory.intake` in hello features says the engine serves `factory.intake_add`:
outside work filed as a job through `inbox.Add` in the engine's own process, on
the factory this engine serves; the factory has no HTTP intake, and another
factory is `not_found` ("work is filed on the machine that runs the factory; on
another machine, connect GitHub or Jira there or send it through AgentField").
Work for a repository that is off is `conflict` with the factory's repo-off words.
Its params are `{factory, source, external_id, title, body?, url?, author?,
labels?, priority?, repo?, trust?}`; `source` is a lowercase name (`jira`,
`inbox:ops`), `priority` is `p0`..`p3`, and `trust` is `owner` (the default),
`collaborator` or `stranger`, the job's tier; a repeat may lower it, never
raise it. The pair `(source, external_id)` is
the identity: a second call updates the job it made and answers `created:
false`. The reply is `{id, created}`. A malformed entry is `bad_params` with
the inbox's own sentence.

`factory.agentfield` in hello features says the engine serves the six
`factory.agentfield_*` methods, which make this machine's factory a node on an
AgentField control plane so AgentField's triggers are its intake
(internal/factory/agentfield).
`factory.agentfield_connect {factory, url, api_key?, base_url, node_id?,
listen?, trust?}` checks `url` and `api_key` against the control plane's
`GET /api/v1/sources`, binds the node's listener on `listen` (default:
`base_url`'s port, on 127.0.0.1 when `base_url` is loopback, else 0.0.0.0),
registers node `node_id` (default `codeaf-factory`) with reasoners `intake`
(accepts webhooks), `message` and `status`, and answers `FactoryAgentFieldStatus`
once the control plane took the registration; a connect that fails any of
those keeps nothing (`bad_params` for a refused key or registration,
`unreachable` for a control plane that does not answer). `trust` is the
ceiling for every entry the node files: `owner`, `collaborator` (default) or
`stranger`. The registered `base_url` carries a 64-hex address secret
(`<base_url>/n/<secret>`), the node answers nothing outside it, and neither the
key nor the secret is ever in a reply. `factory.agentfield_status {factory}`
answers `{factory, connected, url?, node_id?, base_url?, listen?, trust?,
key_kept?, listening?, registered_at?, lease_seconds?, lease_until?,
last_event?, last_event_source?, last_event_what?, last_error?,
last_error_at?, executions?}`. `factory.agentfield_disconnect {factory}` tells
the control plane the node is offline, stops the listener and forgets the
settings, the key and the secret; jobs already filed stay.
`factory.agentfield_triggers {factory}` is `GET /api/v1/triggers` for this node:
`{factory, node_id, triggers: [{id, source, reasoner, event_types?, enabled,
managed_by?, secret_env_var?, ingest_url, events_24h?, failed_24h?,
last_event_at?}]}`, `ingest_url` being the control plane's `/sources/<id>`.
`factory.agentfield_sources {factory}` is the control plane's catalog,
`{factory, sources: [{name, kind, secret_required, config_schema?}]}`.
`factory.agentfield_trigger_add {factory, source, config?, secret_env_var?,
event_types?}` is `POST /api/v1/triggers` targeting `<node_id>.intake` and
answers the trigger. Every method but connect is `conflict` on a factory that
is not connected, and every method is `not_found` for a factory other than
this machine's.

`factory.agentfield_triggers` in hello features says the engine also serves
the trigger page's two calls. `factory.agentfield_triggers {factory}` then
carries the catalog beside the triggers, `sources: [{name, label, kind,
secret_required, config_schema?, config_fields?: [{name, label, secret?}],
event_types?}]` (`event_types` only when the control plane's catalog lists the
events a source can emit)
(every source in `factory.agentfield_sources` carries `label` and
`config_fields?` too), and each trigger adds `entry_source` (the source a job
it files carries, `agentfield:<source>` with `_` written `-`, what a routing
rule's `when.sources` names), `label?`, `webhook_url?` (the `ingest_url`,
absent for a `loop` source such as cron, which nothing posts to) and
`created_at?`. `factory.agentfield_add_trigger {factory, source,
event_types?, config?, secret_env_var?}` makes one trigger aimed at
`<node_id>.intake` and answers `{factory, trigger, setup?: {webhook_url?,
secret_env_var?}}`. A source the catalog does not have, or one that needs a
signing secret given no `secret_env_var`, is `bad_params` in words before
anything is made. `setup.secret` is never filled: AgentField reads a source's
secret from its own environment variable and never hands one back. A refusal
of either add never quotes the `config` it was sent.

**A pipeline step's model.** `factory.pipeline_edit_model` in hello features
says `factory.pipeline_preview` takes `model` on a `set_step` or `add_step` of a
chat step: one model id (no spaces, at most 200 characters), or `""` to clear
it. A check, gate or agentfield step refuses it (`bad_value`). It writes the
file key `model:` (`factory.step_model`), a runtime key, so it is taken only for
a file its factory attested. The source's steps and a preview's step values
carry `model`, and a step change lists `model` among its fields.

**A pipeline step that runs on AgentField.** `factory.pipeline_edit_agentfield`
in hello features says `factory.pipeline_preview` takes an `add_step` of
`kind: "agentfield"`: `prompt` is the reasoner, `node.reasoner`, and the
optional `input` maps the reasoner's field names to text with the job's
`{placeholders}` (`{title}`, `{body}`, `{repo}`, `{repo_url}`, `{base}`,
`{issue_url}`, `{issue_number}`, `{job}`, `{pr_url}`; a value that is exactly one of them is
sent as that fact's type, so `{issue_number}` is a number). `{pr_url}` explicitly
binds the job's first opened PR for a downstream step. Before dispatch, earlier
phases must be done or skipped, at least one earlier work step must be done,
and the job must have a PR URL; otherwise the consuming step fails before
contacting its reasoner. Unmapped default inputs do not gain this field.
A job's `steps[]`
read it back as a `StepDef {kind: "agentfield", target, input}`, and the run's
executions follow it as steps whose `parent` is that step. The job also carries
`agentfield_steps`, each run by its step's name. `factory.agentfield_reasoners
{factory}` (hello feature of the same name) lists what such a step may name:
`{reasoners: [{node, reasoner, target, description?, online, input?: [{name,
required?, type?}]}], placeholders: [...]}`, read from the control plane's
`GET /api/v1/nodes`, and `conflict` on a factory that is not connected.

**A run's pause for a person.** A reasoner that pauses for approval puts its job
in Needs you with `needs_you.question.kind: "agentfield_approval"`,
`who_can_answer: "job_person"`, and on the question `text`, `body` (the whole
markdown it asks about), `options: ["Approve","Ask for changes","Reject"]`,
`from_step` (a step in `steps[]`), `approval_kind` (`plan_review`, `question`,
`approval`), `node`, `round` (from 1), `previous_body` and `note` (the words
that asked for this round) from round 2, and `url`. Its id changes with each
round. `can.approve`, `can.request_changes` and `can.reject_plan` are true. The
answers are the job verbs: `factory.job_approve {words?}` is the control plane's
`approved`, `factory.job_request_changes {words}` is `request_changes` with the
words (required), and `factory.job_reject_plan {words?}` (words may be empty for
this kind) is `rejected` and stops the job. An answer given first somewhere else
stands: the job's question comes down, and a late answer is `conflict` with
"this was already answered somewhere else, and that answer stands".

**A harness step's question.** A codeaf harness step that asks
(`chat --once --events --steer`) waits for an answer. The factory puts the
question to the job's manager and then to the person as an ordinary step
question (`needs_you.question.kind: "step"`, with `options`, `pick` and `why`),
answered with `factory.job_answer {factory, job, question_id, option?, words?,
expect: {version, state}}` (hello feature `factory.job_answer`): `question_id`
is `needs_you.question.id`, `option` one of its `options` by label, `words` the
person's own; at least one, and with both the step reads `<option>: <words>`.
It is `FactoryJobActed` with action `answer`. A changed question or a moved job
is refused as the factory's answer door refuses it, and an
`agentfield_approval` question is `bad_params` (answer it with the three verbs
above). This answers any step's question, a native step's too.

`factory.job_pause` in hello features says `factory.job_hold` also pauses a
running job. Both `factory.job_hold` and `factory.job_resume` take
`{factory, job, expect: {version}}` (`FactoryJobActionParams`) and return
`FactoryJobActed`, with action `hold` or `resume`. Hold keeps a queued job from
starting or cancels a running step's current model round. Its work, conversation
and recorded spending stay. Resume continues the same step and round, reopening
its conversation when available. Pause releases the worker lease and capacity
slot after the cancelled round's final work and spending are saved. Resume queues
the saved run for a worker: it continues as soon as a slot is free, or reads as
an ordinary queued job with the existing waiting presentation while slots are busy.
No model round starts while it waits. Progress alone never makes Pause or Resume
stale: both accept an outdated `expect.version`. A stopped or finished job refuses
Pause with `conflict` and “<job> is not running”; a stopped job refuses Resume
with `conflict` and “<job> is not paused”. A refusal changes neither the job nor
its activity record and starts no model round. Stop committed before Resume wins.
No additional hello feature is needed; desks still send the same `expect` shape.

`factory.jobs_pause_all {connection}` (`POST /v1/jobs/pause-all`) applies the single-job
pause to each visible queued, running or pauseable decision job on that Factory.
It returns `{paused: [job_id], refused: [{job, reason}]}`. It checks each job
separately and preserves the single-job pause rules, including revision checks on
decisions. `factory.jobs_resume_all {connection}` (`POST /v1/jobs/resume-all`)
uses the single-job Resume door for each visible paused queued or running job.
It returns `{resumed: [job_id], refused: [{job, reason}]}`. Check the
`factory.jobs_resume_all` hello feature before binding the action.

The job's person may use these actions. `can.hold` permits a queued or running
job, excluding a job waiting for a person, finished or publishing; `can.resume`
permits a paused job. A paused running job keeps `state: "running"` even
after its lease is released, with `can.resume: true`,
`state_presentation.kind: "paused"`, title `Paused`, and no new question.
After Resume, `state` is `queued` until a worker takes a free slot; its paused
flag is cleared and the ordinary queue presentation applies. Its activity says `paused`, then `resumed`, and Held/Resumed receipts
name the caller. Explicit Resume also writes exactly one `resumed` line into the
manager chat, including while the old lease drains; a repeated Resume adds none.
Automatic continuation does not add this explicit-action note. Existing errors apply: `forbidden` for another person's job,
`conflict` for an inapplicable state, and
`bad_params` for an
invalid request. Neither action resets spending. If the saved chat cannot be reopened, the step
uses a new chat.


`factory.job_step_rerun` records retry progress as `trying <step> again` in the
manager conversation. Retry and `factory.job_control` handovers do not emit a
person's `stopped` progress fact. `factory.job_stop` and `factory.job_step_stop`
retain that fact. Their parameters, replies, hello features and error codes are
unchanged.

On the worker HTTP interface, a revoked lease still returns HTTP 409. Retry or
manual takeover adds `X-Codeaf-Lease-Withdrawn: 1`, so the worker cancels its old
execution without reporting a person's Stop. The latest withdrawn lease is
retained per worker until that worker pulls again.

`factory.job_step_rerun` records retry progress as `trying <step> again` in the
manager conversation. Retry and `factory.job_control` handovers do not emit a
person's `stopped` progress fact. `factory.job_stop` and `factory.job_step_stop`
retain that fact. Their parameters, replies, hello features and error codes are
unchanged.

On the worker HTTP interface, a revoked lease still returns HTTP 409. Retry or
manual takeover adds `X-Codeaf-Lease-Withdrawn: 1`, so the worker cancels its old
execution without reporting a person's Stop. The latest withdrawn lease is
retained per worker until that worker pulls again.

`factory.job_step_rerun` records retry progress as `trying <step> again` in the
manager conversation. Retry and `factory.job_control` handovers do not emit a
person's `stopped` progress fact. `factory.job_stop` and `factory.job_step_stop`
retain that fact. Their parameters, replies, hello features and error codes are
unchanged.

On the worker HTTP interface, a revoked lease still returns HTTP 409. Retry or
manual takeover adds `X-Codeaf-Lease-Withdrawn: 1`, so the worker cancels its old
execution without reporting a person's Stop. The latest withdrawn lease is
retained per worker until that worker pulls again.

`factory.job_step_rerun` records retry progress as `trying <step> again` in the
manager conversation. Retry and `factory.job_control` handovers do not emit a
person's `stopped` progress fact. `factory.job_stop` and `factory.job_step_stop`
retain that fact. Their parameters, replies, hello features and error codes are
unchanged.

On the worker HTTP interface, a revoked lease still returns HTTP 409. Retry or
manual takeover adds `X-Codeaf-Lease-Withdrawn: 1`, so the worker cancels its old
execution without reporting a person's Stop. The latest withdrawn lease is
retained per worker until that worker pulls again.

An engine whose hello carries `factory.job_events` and whose capabilities
answer `job_events: true` serves `factory.events_since
{factory, after?, limit?, follow?}`. `factory` is required; `after`, when
present, is an integer at least zero. An absent cursor requests an initial
reset; zero requests the beginning. `limit` is 1–500, or 0/omitted for 100.
Invalid parameters answer `bad_params`. An engine without the Factory outcome
reader answers `unknown_method` and does not announce the feature.

The result is `{factory, supported, events, cursor, reset, more}`. `events`
is always an array, in increasing `seq` order, and includes only jobs the
caller may see; the cursor also advances past hidden outcomes. It does not
advance past an outcome whose repository GitHub could not answer for just
now (a 5xx, a failed connection or a spent GitHub rate limit, which
is never kept as a denial): the page ends before it with
`more: true`, and a read that would start at it fails (the Factory's HTTP
503, the engine's `engine` error) so the caller reads again later from the
same cursor. The cursor
belongs to the Factory and survives an engine restart. `more: true` asks for
another read after `cursor`. With no further outcomes, `cursor` is the latest
position. Other Factory errors retain their usual codes. A Factory older
than `GET /v1/job-events` answers `supported: false` with an empty event array
and no error; following does not start for that answer.

Each event is `{factory, seq, kind, job, at, title?, group?, how?, reason?,
need?, code?, step?, pr_number?, pr_url?}`. `kind` is `finished`, `merged`,
`failed` or `needs_you`. `how` describes a non-merge finish; merged outcomes
carry the PR number and URL; failures carry code and step; needs-you outcomes
carry need and reason. Titles are limited to 200 bytes at a rune boundary.
A `failed` outcome is a new failure on a job that `factory.job` then shows
as `needs_you`, or a failure other than `stopped` on a `done` job. A job a
person stopped, by any door or by an answer that stops it, and a job a
change of assignee stopped, read `backlog` and record nothing; a Close or
Reject records only its `finished`. A change of assignee or an unassign
also takes down the question the cut run asked, so the job shows no
`waiting_since`. A `needs_you` outcome is recorded only for a job with no
failure on it, once per wait: its `at` is the job's `needs_you.since`, which
is when that wait began (its failure's, question's or step's own time, or,
for a wait with none, such as a start held for approval, a take-over or an
AgentField run's approval, the moment the Factory saw it begin) and does not
move while the job waits with the same need and question, however many
writes the job takes. A client that forms the same occurrences
from a full `factory.job` read keys `failure` as a failed job only when
`state` is `needs_you`, or `done` with a code other than `stopped`, and keys
a wait only when `state` is `needs_you` and the job has no `failure`, from
`needs_you` (or `waiting_since` when `needs_you` is absent): the `stopped`
failure a `backlog` job (a person's stop) or a closed or rejected job
carries is not a failed job, a failed job's own wait is its `failed`
occurrence, and a job in any other state waits on nobody.
The Factory records outcomes at job updates even with no app connected and
keeps the newest 2,000 independently of its live notifications.

`reset: true` means read the Factory's current state once, then continue from
the returned cursor. A reset has no events. It occurs on an initial read,
an expired or replaced cursor, or a gap caused by an older writer. Cursor
zero on an empty record is caught up and does not reset repeatedly. A gap
resets once: the Factory read that finds it closes it, and the returned
cursor is past it.

`follow: true` starts one follower per attached Factory. A later outcome is
pushed as `factory.event` with the same `FactoryEvent` shape and sequence.
The push is a prompt copy: the app can always read again from its own cursor.
Repeated follow calls raise the follower's cursor without duplicating it.
A follower takes reset cursors silently; the app's own read observes resets.
After a reset that leaves its cursor where it was (a Factory without the gap
repair resets every read during a gap), the follower waits 2 seconds,
doubling to a minute while that repeats, before it reads again.
Closing the engine or detaching the Factory ends following. The Factory HTTP
read takes `after`, `limit` and optional `wait` seconds (0–15, default 0),
returning on an outcome or reset when a watch is available.

An engine whose hello carries `factory.spend_by_model` (and capabilities
`spend_by_model: true`) serves `factory.spend_by_model {factory, from, to}`:
the same days and the same job spend as `factory.spend_by_repo`, from
`GET /v1/spend/models`, as `{factory, from, to, time_zone?, models, unknown_usd?}`.
Each model is `{model, cost_usd, calls, input_tokens?, output_tokens?, jobs}`,
dearest first and then by name. `unknown_usd` is spend in that range that was
not recorded against a model, including every job from before model lines
were kept; it is omitted when there is none. The model costs and
`unknown_usd` add up to `factory.spend_by_repo`'s `total_usd` for the same
days. A triage read, a scout, and page AI that is not booked on a job are in
neither total. A factory older than the route answers not found.

Who reads what the whole organization spends is one rule on every such read:
the organization's administrators, who are the operator and every member named
an administrator (`role: "admin"` on their row of `factory.people`). It covers
`factory.spend_by_repo` and `factory.spend_by_model` in an organization,
`factory.org_myspace_totals`, everyone's rows of `factory.org_spend_ledger`,
`week_spent_usd`, the reads of `factory.org_monthly_cap` and of the organization's
limits, and scope `all` of the Factory meter's reads (`factory.org_factory_spend`,
`factory.org_factory_spend_top`, `factory.org_factory_spend_job`: `GET /v1/factory/spend`,
`/spend/top`, `/spend/jobs/{job}`). Anyone else is answered `forbidden` with
`only the organization's administrators read what the whole organization spends`,
which names no repository, folder, person or amount, or is answered only their own
rows where the read keeps rows by person (the ledger, the Factory meter). Saving a
limit, a cap or the policy stays the operator's alone. A window tells whether its
person is an administrator from data it already has: their own row of
`factory.people` (`you: true`) says `operator: true` or `role: "admin"`, and the
reads that keep rows by person say it themselves (`everyone` on the ledger, `scope`
on the Factory meter).

In an organization those reports total the whole organization for every administrator,
as the ledger and the Factory meter do. `factory.spend_by_repo` still names only the
repositories and jobs its reader may see: what the other jobs spent is `other_usd` over
`other_jobs` jobs, with no repository named, and is part of `total_usd`. Both are absent
when the reader sees every job, and on a Personal factory. `factory.spend_by_model`
counts the same jobs, so its costs and `unknown_usd` still add up to that `total_usd`.

An engine whose hello carries `factory.pipeline_performance` serves
`factory.pipeline_performance {factory, from, to}`: each pipeline's record over
the same kind of range (the factory's own days, both inclusive, at most 366),
from `GET /v1/pipelines/performance`, as
`{factory, from, to, time_zone?, pipelines}`. Each line is
`{repo, pipeline, ended, merged, answered?, median_cost_usd?, cost_jobs?,
median_proof_seconds?, proof_jobs?, stops}`, sorted by repository and then
pipeline name; only repositories the caller can read are counted. A job counts
on the day it ended (its close, else its run's end or last change); jobs still
open, and jobs with no recorded pipeline, are in no line. `answered` jobs
ended with an answer and no pull request, so a merge rate is `merged` out of
`ended - answered`. `median_cost_usd` is over the `cost_jobs` ended jobs that
spent anything; `median_proof_seconds` is from a run's start to its step named
`proof` finishing, over the `proof_jobs` ended jobs whose last run finished
one. Each is omitted when no job gives it. `stops` are `{step, how, jobs}`,
most jobs first: the step where the other ended jobs failed or were when they
ended, and their `done_how` (`stopped`, `dropped`, `closed`,
`closed_locally`). The record is of a pipeline's name, not one version of its
file. Unlike the queue's all-time `pipeline_performance`, it covers a range
of days and says how each job ended. A factory older than the route answers
not found.
The job manager's model tools also expose the plan send-back: `factory_status`
includes the exact pending `question_id` in its text at every waiting gate.
`factory_answer {action: "reject_plan", question_id, answer}` sends the requested
changes (1–4,000 characters) through the same typed plan-revision door as
`factory.job_reject_plan`. It checks the manager binding and exact decision on
the locked job; a stale decision changes nothing. The prior step runs again with
the words in a new round, then approval is requested again. Omitting `action`
retains persisted step replies; other gates keep their existing job controls.
These model tools add no app-wire method, hello feature or wire error code.
A confirmed send-back reports acceptance, not worker startup; an unconfirmed
result directs the manager to read status before retrying and explain the
outcome to the person without internal identifiers.

Cap questions use one next budget: `factory.job`'s existing
`spending_limit.next_limit` and `questions[].next_limit` are the smallest of
$5, $10, $20, $30 strictly above recorded spend. Once spend reaches $30,
double the current cap, repeatedly if needed, until it is above spend.
The next limit is never zero. A new question says
`budget of $30 reached · $31 spent · raise it to $60, or stop?`. Yes or
continue, including on an older saved question, uses that same next cap.
The desk sends that next cap as the existing `factory.job_set_budget`'s
`budget`, never as an answer field. No new field, method, hello feature, or
error code is added; `factory.job_actions` remains the existing feature.

`factory.job_set_budget` keeps its existing params (`factory`, `job`, `budget`,
required `expect.version`) and `FactoryJobActed` reply. Budgets accept $5, $10, $20, $30 or exactly the job's next cap.
Other amounts are refused with HTTP 422 (`bad_input`), mapped to app-wire
`bad_params`. Raising the cap above recorded spend resolves a `cap` question and resumes
the interrupted step in the same conversation and round, with spend retained,
in Auto or Manual on local and leased runners. Manual still asks before its next
step. Take over and publishing jobs do not resume through a budget change.
Chat records one
`budget raised to $10 · carrying on` line for a $10 cap. An increase at or below
spend updates the question and keeps work waiting. A decrease below spend is
still refused (`bad_params`). Other questions and publication approvals are
unchanged. This corrects existing behavior; method names, errors and hello
feature identifiers are unchanged.
An engine whose hello carries `factory.plan_files_answer` reads structured plan
files. `factory.job` keeps its existing `{factory, job}` request and `Job` reply;
`steps[].files` carries the plan step's answer (`null` for an absent field, `[]`
for an explicit unknown list). Worker step reports and pulls carry the same
`files` array in `StepResult`. `planned_files` is derived from the current finished
plan, never from prose or a cache. No method or error code changes.

The plan's model fills `stage_result.files` as part of its answer, alongside
`output`; the plan schema requires the field. At most 200 entries, 512 bytes per
path, with the strict repository-relative declaration path rules. Any invalid
entry, empty list or disagreement with a `Files:` declaration makes the list
unknown. An absent field falls back to the strict declaration for older plans.
One existing correction attempt asks for a missing or invalid list within the
existing step budget. A provider that ignores the schema can still omit it;
the protected-path gate then pauses safely. The stored unknown-list hold suffix
remains `the plan names no files`; visible words describe the missing checkable
list rather than claiming the plan names no files in prose.

`factory.job.approval` keeps the latest settled decision, including its kind,
actor and times, while later work or gates wait and after restarting the app.
A later gate retains its own waiting step, `needs_you` and `can.approve`; the
earlier decision never passes it. Beginning another approval replaces the single
summary with that decision and its own undo window. Activity keeps the receipts.
No method, parameter, reply field, error code or hello feature changes.

`factory.activity` records automatic approvals and their publications with
`actor: {kind: "factory"}`, an empty `handle`, and no actor name. A person's
approval keeps `actor: {kind: "person", name: "@handle"}` and their handle.
Automatic approval has an empty `approval.decided_by`. A stale action after
an automatic approval says `approved automatically at HH:MM` (UTC), with no
`by` or `approved_by`; `reason: "stale"`, the receipt event and commit remain.
Saved events keep their original attribution. Automatic approval trailers
use `Factory-Approval: evt_<id> factory <commit>`; personal trailers keep
`@handle`. Workers must accept the factory actor to publish automatic approvals.
No method, parameter, reply field, error code or hello feature is added.

An engine whose hello carries the feature `factory.rules_changed_by` answers
`factory.rules` and `factory.rules_set` with `changed_by`, the GitHub login of
the person who made the last write of the factory's rules, and `changed_at`,
the RFC3339 time of that write in UTC to the second, beside `rules`:
`{"factory": "...", "rules": {...}, "changed_by": "octocat",
"changed_at": "2026-10-11T12:00:00Z"}`. The rules belong to the factory, not to
one repository, so there is one pair per factory. Both fields are absent when
the rules were never written, and when the factory last wrote them with a build
that did not record the change. A write sent with the factory's script
credential records the factory's operator.

Under hello `factory.rules_approvals`, the factory's rules carry two more
optional words for every repository, `rules.approver` and `rules.pass`, and
`factory.rules_set` takes `approver` and `pass` (each omitted keeps the
factory's, `""` clears it; only the operator writes, as for the rest).
`approver` is who an approve step that names nobody waits on: `@handle` or
`operator`; absent leaves such a step to the job's person, as before. A step's
own `who` and its `who_paths` stand. `pass` is the loosest pass any approve
step may have: `person`, or `manager when <condition>`; `manager` adds nothing
and is kept as absent. A step whose own pass is stricter keeps it (person over
manager when over manager; between two manager-when words the step's own
condition stands). Both reach every approve step a job is given from any
pipeline layer (the repository's file, the factory copy, the library, the
built-in steps) when it is staged, and travel with the job; a job already
staged keeps the steps it has. A repository's file never loosens them. Any
other word is `bad_params`.

Under hello `factory.rules_step_pass`, the factory's rules also carry
`rules.step_pass`, an object from a step kind (`review`, `test`, `proof`) to a
pass word (`person` or `manager when <condition>`), and `factory.rules_set`
takes `step_pass` (omitted keeps the factory's, `{}` clears it; only the
operator writes). A kind it names is no longer passed by its own until rule
alone: when a job is staged, each such step (proof: the proof step or any that
runs until proven; test: the Test conversation; review: a conversation named
`review…`) is followed by an approve step with that pass, waiting on
`rules.approver` and holding exactly when the step runs. An approve step
already standing straight after it with no condition of its own (or the
step's) is made at least as strict and switched on with it instead. Keys are
kept in lower case; `manager` adds nothing and is dropped; another kind or word
is `bad_params`. A job already staged keeps the steps it has.
An engine whose hello carries the feature `factory.rules_approvers` answers
`factory.rules` with `rules.approvers`, the factory's default approver for each
person step a repository left to the job's person, and takes the same object as
`approvers` on `factory.rules_set`: `{"approve": "@release-owner", "*":
"operator"}`. Each key is a step name (an approve step or a gate) or `*` for
every such step without a key of its own; each value is `@handle` or
`operator`. An empty value is dropped, the object is absent when it holds
nothing, a key that is not a step name or a value that is not an approver word
is `bad_params`, and at most 40 keys are kept. Omitted on `factory.rules_set`
keeps the factory's approvers; `{}` clears them. IT ONLY TIGHTENS: a step that
names its own `who` keeps it, no person step is added or removed, and a named
approver is one neither Auto nor the manager passes for. Only the operator may
change them, as with the rest of the rules.

Under hello `factory.rules_at_budget`, `factory.rules` carries `rules.at_budget`
and `factory.rules_set` takes optional `at_budget` (`ask` or `stop`): what a job
does when its spend reaches its budget, on every repository. `stop` is kept as
`"stop"`; `ask` (the default) and `""` are kept as absent. Omitted on a write keeps
the factory's word. Only the operator may change it, as with every rule. Under
`stop`, a job on the factory's own runner whose spend reaches its budget after a
round stops instead of asking: its log says `budget of $1 reached · job total
$1.50 · stopped by the factory's rule`, and it is back in Backlog, stopped, with
no cap question. Jobs on leased runners still ask unless hello also carries
`factory.rules_at_budget_leased`: then a leased job the server finds at its budget,
when it is pulled or when its runner reports, is stopped the same way, with the
same log line, and its lease ends as a person's Stop ends it (the runner lets
go), even if its runner had parked on the cap question.
Hello feature `factory.rules_merge`: `factory.rules` carries `rules.merge:
{off?, approvals?, checks?, max_files?}`, the factory's conditions on merging by
itself, and `factory.rules_set` takes `merge` (omitted keeps them, `{}` clears
them; operator only, like the rest). They only tighten: they hold an automatic
merge a repository's pipeline turned on (`merge: auto`), never turn one on, and
never bind a person pressing Merge. `off` keeps auto-merge off on every
repository; `approvals` (0–10) is how many trusted approving reviews it waits
for, each reviewer's latest review counted once; `checks` (0–100) how many
passing checks; `max_files` (0–10000) the most changed files it takes, waiting
until the head's files are read. Zero asks nothing; `merge` is absent when it
asks nothing. A held automatic merge waits with the gate's words (for example
"the factory's rules: auto-merge waits for 2 approving reviews; 1 so far"), and
rules that cannot be read hold every automatic merge.

The job search bar's AI search (hello feature `factory.ai_search`) answers a
person's question in their own words with the jobs it is about.
`factory.ai_search_estimate {factory, question, jobs?}` asks no model and answers
`{factory, question, model, items, reused, reads, judge_most, usd_typical?,
usd_most?}`: `reads` screen reads of 40 items each, at most `judge_most` (60)
yes/no questions, `reused` items whose answers to this question are already
kept, and dollars only when the model's price is known. `factory.ai_search`
with the same params starts one run and answers `{run}` at once; the run reads
the caller's own queue (issue jobs, not dropped), or only `jobs` (at most 5000
ids) when sent. `factory.ai_search_status {run}` answers `{run, factory,
question, words, phase, total, read, related, checked, over?, asked, reused?,
failed?, usd, model, matches: [{job, ref, title, repo, why, kept?}], error?}`
where `phase` is `screening`, `judging`, `done`, `failed` or `stopped`, and
`factory.ai_search_stop {run}` ends it. There is no event: a surface polls
status. A question is at most 300 characters; a leading `?` is dropped. Every
call is booked as `factory search`.

An engine whose hello carries the feature `factory.routes` serves
`factory.routes {factory}` and `factory.routes_set {factory, rules, expect?}`:
the factory's routing table, an ordered list where the first rule that
matches an arriving item decides it. A rule is
`{"name": "...", "when": {sources?, repos?, labels?, authors?, text?,
priority?}, "then": {repo?, pipeline?, priority?, start, run_on?}}`; every `when` list
matches when any entry does and an absent one matches anything; `start` is
`auto`, `ask` or `backlog`; priorities are `p0`..`p3`; repositories are
`owner/name`. The reply is `{"factory": "...", "rules": [...], "changed_by"?,
"changed_at"?}`, `rules` always present (`[]` for none). The read may
also carry `recorded_matches {rule_name: count}` and
`recorded_matches_by_repo {repo: {rule_name: count}}`. Counts are of readable,
retained jobs with a saved matching rule name. They include jobs on powered-off
repositories and combine assignments under the same name across rule revisions.
The per-repository map lists positive counts for up to 128 readable
repositories in name order. `recorded_matches_by_repo_truncated` marks a
partial or omitted map. If counters do not fit beside the original rules
within the 1 MiB Desk limit, the response omits the per-repository map first,
then the overall counts if needed (`recorded_matches_truncated`). Previewed, refused and duplicate
deliveries add no match on their own. `rules_set` replaces
the whole table; an omitted `rules` is `bad_params`, a bad rule is
`bad_params` naming it, only the operator may write (`forbidden`), and an
`expect` that is not what the factory keeps is `stale` with nothing written.
A rule's `when` may also carry `ask`, one yes/no question of at most 300
characters for the factory's judge; a rule with a question matches only on a
yes kept on the job. `factory.routes_test {factory, rules, limit?}` tries a
table (need not be the kept one) on the newest `limit` jobs the caller may see
(default 50, at most 200) and answers `{"factory": "...", "jobs": [{job, ref,
title, outcome, rule?, why?, reason?, trace?}]}`, newest first, where `outcome` is
`matched`, `pending` (a question with no answer kept yet), `refused` (the rule
matched, and the repository it sends the job to lists no pipeline of the name
it gives; `reason` is `routing rule <name>: <repo> has no pipeline <p>`) or
`none`. When present, `trace` has one status per submitted rule in that
same order. `no_match` means a deterministic predicate failed, `answer_no`
means a saved answer declined the rule, `pending` means a fresh answer was
unavailable, `matched` identifies the first match, and `not_reached` marks
rules skipped after a decision. The complete preview has a 1 MiB wire
budget. If traces exceed that budget, the response retains the base rows
and omits traces, with `trace_truncated: true` when the flag fits.
A matched rule can be refused when applied
as described above. It writes nothing and asks no model. `factory.routes_set` refuses, as
`bad_params` in that same sentence, a rule that names both a repository and a
pipeline that repository's file (or the factory's copy of it) does not list,
when the file can be read; one whose file cannot be read now is kept. A rule
refused while routing never fails the factory's pass: the job stays unrouted
and its activity gets one `routed` row in that sentence.

With the feature `factory.route_run_on`, a rule's `then` may name `run_on`,
`"<node>.<reasoner>"`: a job the rule matches is run by that AgentField
reasoner in place of the factory's steps, needs no repository, and runs as a
job filed with `run_on` does. Such a rule names no `pipeline` (`bad_params`).
On this machine's factory `factory.routes_set` checks every `run_on` against
the reasoners the control plane lists: one it does not have is `bad_params`
(`routing rule <name>: AgentField has no agent <node.reasoner>; pick one it
lists`), and a factory not connected to AgentField is `conflict`. A source in
`when.sources` written `agentfield:*` matches every AgentField source, as
`agentfield` does.

With the feature `factory.route_jira_projects`, a rule's `when` may name
`jira_projects`, a list of Jira project keys (`["BILL"]`). It holds for a job
filed from Jira whose own issue key is in one of them (`BILL-12`, not
`BILLING-3`), without regard to case, and never for a job from any other
source, whatever its labels or id. Keys are kept in capitals; an entry that is
not a project key (a letter, then letters, digits or underscores) is
`bad_params`.

With the feature `factory.route_jira_jql`, a rule's `when` may name
`jira_jql`, one JQL query of at most 1000 characters (`"project = BILL AND
priority = High"`; longer is `bad_params`). It holds for a job filed from Jira
whose ticket the factory's Jira read found with that query, and never for a job
from any other source. The read runs each distinct query of the table over the
tickets it has just read (`(<query>) AND key in (...)`), so a rule's query never
reads a ticket the connection's JQL does not, and records the result on the job;
the rule then decides on the job alone. A ticket's labels and words never say
it matched. A query Jira refuses finds nothing. A ticket read before the rule
existed matches once Jira changes it and the read takes it again. The query's
spacing does not matter.
With the feature `factory.route_team`, a rule's `then` may name `team`, a
team id: a verified ticket the rule matches (owner or collaborator trust, as
its source says) becomes one `factory.team_request` into that team's intake
workstream, owned by the team's receiver, with `came_from {kind: "factory",
name: <source>, issue: <source ref or URL>}`, and the job starts nothing. The
job then carries `TeamRequest {team, ws, task, at}` and is sent once. Such a
rule names no `repo`, `pipeline` or `run_on` (`bad_params`); on a team server
`factory.routes_set` refuses a team the organization does not keep
(`routing rule <name>: there is no team <id>`). A stranger's ticket is refused
on the job (`routing rule <name>: only a verified ticket is sent to a team`),
as is one whose team takes no requests or whose intake is full; the activity
row says `routing rule <name> · sent to <workstream>'s requests`.
With the feature `factory.route_questions_week`, `factory.routes` carries
`questions_week: {<rule>: {asked, yes, usd?}}`: for each current rule, the AI
answers kept in the last seven days on the jobs the caller may read, how many
said yes, and what those whose cost was recorded cost. A job keeps one answer
per rule, so a question asked again after the item's words changed counts
once. Answers kept before their cost was recorded add nothing to `usd`.

`factory.job_set_repo` in hello features says the engine serves
`factory.job_set_repo {factory, job, repo, expect?}`: giving a job that never
ran its repository (`owner/name`), the way out of Backlog for outside work
that arrived with none. The factory sets the job's repository and places,
stamps that repository's steps, keeps that a person chose it (a routing rule's
repository never moves it again), clears the rule that routed it and routes it
again at once. It replies `FactoryJobActed` with `action: "set_repo"`. Only
the operator or the job's person may (`forbidden`); a job that has started is
`conflict` "This job has already started, so it keeps its repository.", and a
GitHub issue's job is `conflict` too. A Backlog job with no repository reads
`state_presentation {kind: "backlog", title: "Waiting for a repository",
detail: "Say which repository the work is on, or add a routing rule that sends
it to one."}`, and `factory.job_start` on it is `conflict` "say which
repository the work is on". `factory.job_start {pipeline}` is taken by a job
queued and not yet taken: its steps are replaced and its run laid out again
on them; only a job that ran is `conflict` "This job has already run, so it
keeps its steps."

Suggested projects for a team (hello `org.teams.suggested_projects`, FL6).
`factory.org_team_suggested_projects {connection, team}` (GET
`/v1/teams/{id}/suggested-projects`) answers `{team, projects: [{id, name,
purpose?, members, evidence: [{handle, as, role?}]}]}`: projects the team's own
people already work in (as `owner`, `steward`, `creator` or `shared` with a
role) that the team neither owns nor is shared, most team members first, at
most 10. It reads what is kept, never a model, and lists only projects the
caller may see; Space and archived projects are left out.

Pipeline starters (hello `factory.pipeline_starters`, EF3). An engine that
keeps a factory pipeline library also answers `factory.pipeline_starters`
`{factory}` with `{starters: [{name, title, about, steps[], edit}]}`: the
pipelines codeaf suggests (`bugfix`, `feature`, `docs-update`), each made of
shipped steps only. `edit` is the `add_pipeline` edit to send in
`factory.library_preview`'s `edits`; adding it stays `factory.library_set`,
the operator's. The built-in `issue` pipeline is always there and is not a
starter. The method reads nothing and asks no one.

An engine whose hello carries the feature `factory.library` serves the
factory's PIPELINE LIBRARY: named pipelines and the step definitions they use,
kept by the factory (not by one Mac, not in any repository) for every
repository it works on, in the same YAML as a repository's
`.codeaf/factory.yaml`, `pipeline:` and `steps:` only.
`factory.library {factory}` answers `{"factory": "...", "text": "...",
"version": 3, "pipelines": [{name, from: "library", steps}], "can": {"change":
bool}, "changed_by"?, "changed_at"?}` (`GET /v1/pipeline-library`); `text` is
`""` for an empty library and `version` starts at 1. Everyone signed in may
read it. `factory.library_set {factory, text, expect: {version}}` replaces it
whole (`PUT /v1/pipeline-library`): `text` is required (`""` empties it), it is
parsed by the factory's own parser and kept as its encoder writes it, which
writes only what the text wrote; a key other than `pipeline` and `steps`, a
pipeline named `pr` or `ci`, a problem in the file or a step the runner would
skip is `bad_params`; only the operator may write (`forbidden`); an `expect`
that is not the kept version is `stale` with nothing written.
Under hello `factory.library_pipeline_changes`, each of `pipelines` may carry
`changed {changed_by, changed_at}`: who last wrote a change to that pipeline's
steps (its step list, or a step it uses) and when. A write stamps only the
pipelines it changed; one it leaves as it was keeps its own; a pipeline last
changed before the library kept this has no `changed` until it changes again.
`factory.library_preview {factory, base_text, edits}` applies the same edits
as `factory.pipeline_preview` (only the verbs that touch `pipeline:` and
`steps:`: `set_step`, `add_step`, `remove_step`, `move_step`, `rename_step`,
`set_approver`, `add_pipeline`, `remove_pipeline`, `rename_pipeline`) to a
library (`base_text` `""` is an empty one) and answers `{factory, text,
changed, steps, structure?}`, `text` being exactly what `library_set` would
keep. It writes nothing and asks the factory nothing.

Under hello `factory.library_step_rename`, `factory.library_step_rename
{factory, name, to, expect: {version}}` renames one library step and saves the
library in the same call. Its definition (with its words and `who`) and every
library pipeline that runs it take the new name. A step the library defines is
renamed even when no pipeline runs it yet. The new name is checked as every new
step name is, under the same `rename_step` checks: spelled as a step, a stage
the runner can run, not a step the library already has, and neither `approve`
nor proof, from or into. A refusal answers as `factory.library_preview`'s does.
The save is `factory.library_set`'s: only the operator may write (`forbidden`),
and an `expect` that is not the kept version is `stale` with nothing written. It
answers the saved `FactoryLibrary`. A job that already started keeps the stage
names it started with.

Under hello `factory.pipeline_about`, a repository's pipeline file and the
library take `about:`, a map of pipeline name to ONE LINE saying what that
pipeline is for (at most 160 bytes, no line break), and every pipeline choice
(`factory.library`'s `pipelines[]` and `factory.pipeline`'s
`pipeline.pipelines[]`) carries `about`, the line its own layer says: the
repository file's for a repository pipeline, the library's for a library one.
It is absent when that layer says none; a repository pipeline that overrides a
library one never shows the library's line. An `about` for a pipeline the file
does not name, or one that is not one line, is a problem the file reports, and
the library refuses it as it refuses any problem. `rename_pipeline` carries a
pipeline's line to its new name and `remove_pipeline` drops it.

Under hello `factory.approver_paths` (announced beside
`factory.pipeline_edit_approvers`), an approve step or a gate names
PER-PATH APPROVERS: `who_paths: [{path, who}]`, in a repository's pipeline
file and in a library step definition alike. `path` is a path rule read as a
protected path is (a trailing `/` is the folder, a bare name the file or the
folder, a glob as written; at most 200 bytes, one line, no `..`), `who` is an
approver word as `who` takes, a step names at most 32, and one path at most
once. While a job waits at the step, it waits on the `who` of the MOST SPECIFIC
path its files touch (the plan's files, and the pull request's files when that
list is about its head): more literal segments first, then the longer rule,
then the first listed. No path touched, or files not yet known, waits on the
step's own `who`. The resolved name is waited on exactly as a `who` is: who may
answer it does not change. `set_approver {name, path, who}` sets that path's
approver (a new path goes last) and `set_approver {name, path}` with no `who`
takes it off, leaving the step's own `who` alone. An `add_step` of kind gate
with `path` and `who` adds the gate with that one per-path approver and no
default. `path` on any other op is `bad_op`. `who_paths` is a runtime key, so a
preview takes it only for a file its factory attested. A pipeline source's
`steps[].who_paths` and a job's `steps[].who_paths` carry them; both are absent
when the step names none.
An engine whose hello carries the feature `factory.library_steps` adds
`steps` to every `factory.library` and `factory.library_set` answer: each step
the library's pipelines run, once, in first-use order, as `{name, label?,
from, kind, effort?, who?, pass?, max?, pipelines}`. `from` is `library` when
the library writes the step's definition and `built_in` when it runs the step
codeaf ships; `kind` is the stage kind (`chat`, `check`, `gate`, `post`,
`agentfield`); `effort` is the crew word whose model the step runs on (absent
for the default); `who` and `pass` are an approve step's approver words;
`pipelines` names the library pipelines that run it. A job may pick the
model per step, and job reads carry what it ran on as `steps[].runs_on`.
`steps` is absent for an empty library. An engine whose hello also carries
`factory.library_step_model` adds `model` to each `steps[]` row: the model
id the library's pipeline file pins that step to (`model:` on the step),
absent when it pins none.

A JOB'S PIPELINE NAME RESOLVES IN ONE ORDER, for `factory.job_start
{pipeline}`, `factory.job_create {pipeline}`, a routing rule's
`then.pipeline` and a job's own kind: the repository's file as the factory
runs it (its own copy when it keeps one, else main's file), then the library,
then the built-in steps (which name only `issue`). A repository pipeline of
the same name overrides the library's. A name found nowhere keeps the
refusals it always had. Behind the same feature `factory.pipeline` carries
`pipeline.pipelines`, every pipeline a job on that repository can run, each
`{name, from, steps, over?}` where `from` is `repo`, `factory_copy`,
`library` or `built_in` and `over` names the lower layers it overrides:
what "Pick the pipeline" offers. A library pipeline also appears in
`pipeline.by_kind`.

An engine whose hello carries the feature `factory.pipeline_edit_pipelines`
(beside `factory.pipeline_edit_structure`) previews three more edits in
`factory.pipeline_preview`: `add_pipeline {name, steps}` or `{name, from}`
makes a named pipeline (each step one the file or codeaf defines, or
`approve`; `from` copies a pipeline the file holds), `remove_pipeline {name}`
takes one out (its steps' definitions stay) and `rename_pipeline {name, to}`
renames one. A name is spelled as a step is (2 to 32 lowercase letters, digits
and inner hyphens); `pr`, `ci` and `issue` are refused as `locked`. A step not
yet defined is added after `add_pipeline` with `add_step` naming the new
pipeline, in the same preview. The answer's `structure.pipelines` lists every
pipeline made, removed or renamed as `{op, pipeline, to?, steps?}`, and the new
list is in `structure.order`. The pull request route and
`factory.pipeline_copy_set` take the resulting text as any other.

An engine whose hello carries `factory.repo_facts` serves
`factory.repo_facts {factory, repo, days?, months?}`: one repository's facts
counted by the factory over every job it keeps (`GET
/v1/repos/{owner}/{repo}/facts`), as `{repo, as_of, time_zone?, days, months,
facts, truncated?}`. Each fact is `{id, kind, value, phrase, about?, source}`
with `source` beginning `engine:`: jobs finished and pull requests merged in
the last `days` (1 to 366, default 30) and this month, spend for each of the
last `months` calendar months (1 to 12, default 3) by the rule of
`factory.spend_by_repo`, jobs, rounds and questions by area by the rule of
`factory.job_area`, and jobs stuck on one step for a day or more. At most 20
areas and 20 stuck steps are answered, busiest first (at most 97 facts);
`truncated` counts the rest. A repository the caller cannot read is not found.

An engine whose hello carries `factory.repo_issues` and whose capabilities
answer `repo_issues: true` serves `factory.repo_issues {factory, repo, since?,
page?}`. `repo` is `owner/name`, `since` is RFC 3339 (absent means no lower
bound), and `page` is 1–10, default 1. It reads only `GET
/v1/repos/{owner}/{repo}/issues?since=&page=` through the caller's Factory
connection. The route accepts only those two query keys, once each, and uses
the caller's GitHub sign-in, or a solo Factory's own profile.

The result is `{factory, repo, issues, rows, newest?}`. `issues` contains at
most 50 entries, oldest update first, in every state: `{id, number, title,
body, url, state, created_at, updated_at, body_cut?, recommended_pipeline?}`. `id` is GitHub's int64
issue identity, `url` is its HTML URL, and `state` is `open` or `closed`.
`body` is cut at 8,192 bytes on a rune boundary; `body_cut: true` marks a
cut. Pull requests are excluded from `issues`, but `rows` counts all rows
GitHub returned (0–50) and `newest` is their latest `updated_at`, including
pull requests. An empty result has `issues: []`, `rows: 0` and no `newest`.
`recommended_pipeline` is the same-repository pipeline explicitly named by
the first matching saved routing rule for an open issue with no readable
imported job in this repository. It uses the issue fields already returned
by GitHub and the stored rule table, with the same 6,000-character body
cap used by GitHub intake. A rule that needs an AI answer stops
evaluation and leaves the recommendation absent. A recommendation reflects
the rule and carries no pipeline availability guarantee.

Invalid params are `bad_params` before any request. A repository the caller
cannot see, or GitHub's repository 404, is `not_found`. A spent GitHub rate
limit on the visibility check or issues request is `busy` with
`detail.retry_at` in RFC 3339: GitHub's `Retry-After` hint, or its
`X-RateLimit-Reset` when `X-RateLimit-Remaining` is `0` or absent, the later
of the two when both apply. A secondary limit, which leaves requests
remaining, therefore never waits for the primary window's reset.
Every GitHub HTTP 429 is a rate limit, even without headers; a 403 is a
rate limit only with `X-RateLimit-Remaining: 0` or `Retry-After`.
A rate-limited visibility check is not cached as a repository denial.
Until `retry_at`, and for at most the ten-minute visibility cache life, the
Factory answers that GitHub token's uncached repository checks as the same
rate limit without asking GitHub; the next check after that asks again.
Without a usable reset or retry hint, `detail.retry_at` is one minute after
the Factory's clock.
A sign-in the Factory accepts but that has no GitHub access the route can use
(a pasted access token with no GitHub sign-in, or a solo Factory whose host
has no GitHub profile) gets HTTP 401 with reason `github_expired` and no
bearer challenge. The engine answers `github_expired` for it, and for any 401
from this route without a `WWW-Authenticate` challenge, and keeps the sign-in.
Only the Factory's sign-in gate refusing the bearer, which always challenges,
is `signed_out`; that forgets a restored sign-in as every read does.
A Factory missing the route is `conflict` with
`detail.reason: "factory_too_old"`; its own
"repository not found" remains `not_found`. An engine without the reader
answers `unknown_method`.
The route itself stores nothing and appends no activity; the Factory's
ordinary per-request housekeeping runs as it does for every authenticated request.

An engine whose hello carries the feature `factory.pipeline_pr_update` (and
capabilities `pipeline_pr_update: true`) lets `factory.pipeline_pr` take `pr`,
the number of an open pull request from a branch of the same repository into
its default branch, and optionally `expected_head_sha`. The file is committed
onto that pull request's head branch: `outcome` is `updated` (`pr.head_sha` is
the new commit) or `unchanged` (`pr` is the pull request as it stands), and a
refusal before any write names stage `head`. `branch`, `body` and
`expected_base_sha` are refused with `pr`. An engine without the feature refuses
`pr` as an unknown field.

An engine whose hello carries the feature `factory.pipeline_source_ref` (and
capabilities `pipeline_source_ref: true`) lets `factory.pipeline_source` take
`ref`, one string: an open pull request's number in decimal (`"42"`), resolved
to its head when the read is made, or the 40-hex commit at its head. The pull
request must be open, from a branch of the same repository into its default
branch, and change only the pipeline file; anything else is `conflict`. The
answer is that file at that head, with `base_sha` the head and `ref` and `pr`
saying what was read; `factory.pipeline_preview` takes that `base_sha`, and
`factory.pipeline_pr` takes it as `expected_head_sha` with `pr`. A read without
`ref` answers no `ref` or `pr`. An engine without the feature refuses `ref` as
an unknown field; a factory older than the read refuses it, and the engine says
the factory cannot read a pull request.

An engine whose hello carries the feature `factory.pipeline_last_change` serves
`factory.pipeline_last_change {factory, repo}` (F08a, the Pipelines Changed
column): who last changed the repository's `.codeaf/factory.yaml` on its default
branch, and when. The factory reads the newest commit GitHub lists for that one
path, once, with the caller's own GitHub credential
(`GET /v1/repos/{owner}/{repo}/pipeline/last-change`), and writes nothing. The
answer is `{factory, repo, path, state, sha?, by?, by_name?, at?}`: `state`
`file` carries the 40-hex `sha`, `by` (the author's GitHub login when GitHub
links one), `by_name` (the commit's author name, one line) and `at`; `missing`
says the default branch never held the file and carries nothing else. Failures
are edit-source's: `github_expired`, `not_found`, `forbidden` or `engine`.
An engine whose hello carries the feature `factory.repo_read` (and
`FactoryCapabilities.repo_read`) serves `factory.repo_read {factory, repo, op,
path?, pattern?, from?, to?, job?}`: one read-only look at the factory's own
checkout (`GET /v1/repos/{owner}/{repo}/read`), from git's object store at the
default branch's tip, or at job `job`'s head commit when the checkout has it.
`op` is `tree` (a folder's children: `entries` of `{path, type, size?}`, at most
500), `grep` (lines matching the RE2 `pattern`, at most 256 bytes: `hits` of
`{path, line, text}`, at most 50, searched for at most 5 seconds) or `read`
(lines `from`..`to` of one file: `text`, at most 400 lines and 32 KiB, with
`size` and `eof`). `truncated` says a bound stopped the answer. `untrusted` is
always true: the text is the repository's own and is data, never
instructions. Credential-looking paths (`.env*`, `*.pem`, `*.key`, `id_*`,
`.git/`, `.npmrc`, `.netrc`, `.pypirc`, `credentials*`, `*secret*`, `*.p12`,
`*.pfx`, `.aws/`, `.ssh/`, `.docker/config.json`, `kubeconfig`) are absent from
`tree` and `grep`, and naming one is `forbidden` with the message `denied`; a
binary file is `unreadable` with `binary`; a repository with no checkout on the
factory's machine is `not_cloned`; one the caller cannot see is `not_found`. A
factory older than the route is `conflict`.

### Saved Factory queue and runner facts

`factory.queue {factory}` may include these fields on `jobs[]`:

- `queue_position` is the one-based order of queued, unpaused jobs on active
  repositories, using the scheduler's marked, priority, creation and ID
  ordering. It is computed before search and omitted when the caller cannot
  see the whole floor. Worker admission also checks ownership, leases,
  compatibility, caps and other conditions.
- `unassigned_intake: true` marks an unworked Backlog forge or external
  source job with no recorded person or source assignees.
- `route_refusal` is a routing refusal still saved on that readable job.

The complete queue has an 8 MiB wire budget. The response drops optional
performance, job-level facts, and then other saved queue facts as needed
to preserve the established response.

Queue-level optional fields are computed before search:

- `desk.sources[].tried` is when the source's latest poll completed,
  including a failed poll. `polled` is still its last successful poll.
  The source row follows its existing freshness rule. The attempt timestamp
  is omitted for a caller with a narrower floor view.
- `pipeline_performance[] {repo?, pipeline, runs, duration_ms, spent_usd,
  median_duration_ms, median_spent_usd, stops_by_step?}` summarizes readable
  latest finished runs by repository and
  explicitly saved pipeline name on active repositories, including shipped
  runs whose PR is still open. `runs` is the sample size. `stops_by_step`
  counts saved failures by step in that sample. The response includes up to
  128 pipeline rows and keeps the most frequent step failures within the
  pipeline step limit. `pipeline_performance_truncated` marks omitted rows
  or step counts, including when the optional 128 KiB budget is exhausted.
  With hello `factory.pipeline_outcomes`, each row also carries `merged`,
  the runs in the sample whose pull request merged, `proved`, the runs whose
  `proof` step finished done, and `median_proof_ms`, the median of that
  step's last round from start to end over the proved runs (absent when
  none). Merged percent is `merged / runs`. A row from an older factory
  carries neither count.
- `week_job_spend {from, to, total_usd}` covers the current Monday through
  today in the factory's local calendar, including when a date skips midnight. It includes all retained jobs, including
  those with no repository or a powered-off repository, using the existing
  job placement rule. It places each job's lifetime and cleared spend on
  its latest run start day, or its creation day without a run. Spend outside
  jobs, including intake reads, is outside this total. Only a whole-floor
  viewer receives it.
- `has_recorded_runs: true` means at least one readable job on an active
  repository has a saved run start. Absence leaves prior run history unknown.
  `setup_claim {login, claimed_at}` is the saved team operator claim,
  available in a whole-floor view.
- Under hello `factory.run_history`, a whole-floor view also carries the
  factory's lifetime run fact, kept beside its jobs so clearing or forgetting
  jobs never forgets it: `first_run_at` and `first_run_job`, the earliest job
  run start it knows, and `never_run: true` when it has certainly never
  started a job (its history began before its first job, none has started
  since, and no readable job shows a run). A factory whose jobs predate its
  history names the earliest run they still showed and never says
  `never_run`. All three absent is "not known".

ORGANIZATION RUNNERS (engine hello `factory.runner_org`, factory feature
`org_runners`, team factories only). `factory.runner_org {factory, runner, org}`
sends `PUT /v1/org/runners/{runner} {org}` once: the operator makes one of their
own runners the organization's (`org: true`) or theirs again (`false`). Anyone
else is `forbidden`; a runner the caller does not own is `not_found`; an
unconfirmed outcome is `uncertain`. The answer repeats `{factory, runner, org}`.
`factory.runners` then carries `runners[].org_owned: true` and `org_name` (the
factory's name, absent when it has none) on that runner; `owner` still names who
enrolled it. A new attach of the same person's same computer keeps it. It
changes whose name the roster shows and nothing else: the runner takes the same
jobs (its person's, and unassigned work in repositories it consented to), runs
as the same sign-in, and is listed to the same people.

`factory.runners {factory}` may carry `runners[].active_slots[] {id, job}`
for visible jobs held by the caller's own runner slots. `id` is the recorded
worker identity. Worker credentials, idle slot identities and availability
forecasts are absent.

Under hello `factory.runner_machine`, each `factory.runners` row carries `os`
and `cores`: the operating system (Go's word, such as `linux` or `darwin`) and
the CPU core count its worker said at its newest attach (`POST
/v1/runners/attach {os, cores}`), each absent when it said nothing; a worker
saying more than 4096 cores is refused at attach (422). The engine's own
workers say both.

Under hello `factory.runner_model`, a `factory.runners` row also carries
`model`: the one model its worker said at its newest attach that every factory
step runs on (`POST /v1/runners/attach {model}`), which the engine's own
worker says when its person's Task models policy pins one model. It is absent
when the worker routes each role itself; the factory never infers it. A model
that is not one line of at most 200 bytes is refused at attach (422).

Under hello `factory.job_runner_slot` (the factory says `job_runner_slot`), a job
read (`factory.job`, and jobs in `factory.queue`) carries `runner_slot` beside
`runner`: which slot of that computer holds the job, one-based ("Runs on build-02 ·
slot 3"). Workers send their slot in the `X-Codeaf-Worker-Slot` header on
`POST /v1/workers/attach` so older factories can still accept the attach.
The endpoint also accepts the existing `slot` JSON field. Either form takes
1 to 100 (0 or absent says nothing, more is 422). The hold records the slot.
`runner_slot` is shown and withheld exactly with `runner`; it is absent for a job
held by a worker that never said, and for an AgentField job, which has no runner
slot here.

A job read (`factory.job`, and jobs in `factory.queue`) carries
`start_rules {ask_first, never, unread?, unread_why?, unread_file?, unread_line?}` after it starts.
`unread: true` means the repository's `.codeaf/factory.yaml` could not be read.
A person's Start still succeeds, using the factory's rules; a job without its
own budget receives the built-in default job budget. Its plan holds for a
person, including in Auto. Activity says `Started with the repository's rules
unread; its plan will wait for you`. `unread_why` names the file, the parser's
line when available, and a safe explanation (one line, under 160 characters).
`unread_file` is the repository-relative path (`.codeaf/factory.yaml` today);
`unread_line` is the parser's positive line number, omitted when unknown.
The plan approval question includes `unread_why`; no build step starts until
a person approves, including in Auto. These fields survive worker reports.
It carries no raw transport errors, absolute paths or credentials. Fix the
named file before reviewing the plan. A clean read without a positive default
budget still refuses a job without its own budget. Unread factory rules still
refuse Start and leave the job new. These are additive job fields under the
existing factory features; method parameters and replies otherwise stay the
same.
A job's `steps[].rounds[]` carries the engine's optional `result` word:
`done`, `not done`, `clean`, `not clean`, `green`, `not green`, `proven`,
`not proven`, or `blocked` for a reported result. When a retry closes a step
that ended on a recorded failure, failure code `stopped` sends
`result: "stopped"`, and `machine_lost` (including a runner lost across an
engine restart) sends `result: "interrupted"`. Both have `rejected: false`
(the false field may be omitted). Other step errors send `result: "failed"`
and `rejected: true`. Display an explicit result word when present;
otherwise `rejected: true` can read as "didn't pass". Only rejected rounds
with a later round warrant "fixing them". Summary text never classifies an
outcome. Existing saved lines are not migrated.

Under hello `factory.job_step_rerun_from`, `factory.job_step_rerun` takes an
optional `from`: `"round"` (This round, the default) or `"start"` (From round
1). Both keep the earlier steps, their spend and the step's own round history,
and number the new try after the earlier ones. From round 1, the new try carries
nothing the step's earlier tries left for it: no last result and no carried
conversation. Any other value is `bad_params`, and so is a `from` on
`factory.job_step_stop`. A factory that serves the scopes lists them on each job
it reads as `rerun_from: ["round", "start"]`. Offer the choice only when that
list is present; an older factory lists none and is refused `from` with
`factory_too_old`.

Under hello `factory.round_sent_back_by`, a line in `steps[].rounds[]` also
carries `sent_back_by`: the name of the step that sent that try's work back
for another round. That is an approve step answered no (by the person, or by
the out-of-attempts or stuck choice), or a failing check that sent the work
back to the conversation before it. It is absent on a try nothing sent back
and on tries recorded before the factory kept it; never infer it from
`summary`. A worker reports the field only to a factory that admits it on the
pulled job (`round_sent_back_by`), so an older factory still gets the report
it reads.

Under hello `factory.round_tests`, a line in `steps[].rounds[]` also carries
`tests: {command?, passed?, failed?, skipped?}`: the counts that try's check
command reported, so each round shows its own ("unit 162 · integration 38 (2
rounds)"). It is absent when the try's command named no individual outcomes
and on tries recorded before the factory kept it; never parse it out of
`summary`. The step's `tests` in the job's change stays the latest try's. The
factory keeps it from the result it folds; a worker's report never carries it.
A fanned-out step's copies carry no counts of their own yet.

Under hello `factory.round_test_cases`, a line in `steps[].rounds[]` also
carries `cases: [{package?, name, verdict, seconds?, where?}]`: each test that
try's check command named, as its own output said it (Go verbose or JSON, and
TAP). `verdict` is `passed`, `failed` or `skipped`; `seconds` is present when
the output timed the test; `where` is a failure's first reported `file:line`,
only on a failed case. A try keeps at most 200 cases, failures first, in run
order; `tests` keeps the whole totals. It is absent when the output named no
test and on tries recorded before the factory kept it. The factory keeps it
from the step result it folds; a worker sends that result's `cases` only to a
factory that admits them on the pulled job (`test_cases`). A step whose agent
ran the tests itself keeps the cases of the measured `go test` whose counts
it reports (a failure's `where` comes from that command's own output); a
fanned-out step's copies carry no cases yet.

Under hello `factory.round_model_costs`, a line in `steps[].rounds[]` also
carries `model_costs: [{model, usd}]`: what each model that answered a priced
call in that try cost, dearest first (then by name). The factory keeps it per
step and round as the worker books each call, so it is real spend, never an
estimate. The models can sum to less than the try's share of the step's
`cost`: spend whose answering model is not known (a check command's, or a
receipt with no model) is in `cost` only. It is absent on a try with no priced
call and on tries recorded before the factory kept it. A worker sends the table
as `steps[].round_model_costs` only to a factory that admits it on the pulled
job (`round_model_costs`); report lines never carry it.

An engine whose hello carries the feature `factory.rerun_model_estimate`
serves `factory.step_model_estimates {factory, repo, step}`, read once from
the factory's `GET /v1/repos/{owner}/{repo}/step-estimates?step=S` (factory
feature `step_model_estimates`). It answers `{factory, repo, step, models}`:
for each model that answered priced calls in finished tries of step `step` on
the repository's jobs, `{model, estimate: {usd, estimate: true, basis:
{rounds, since}}}`, by model name. `usd` is the median of that model's cost in
one finished try (`steps[].rounds[].model_costs`); `basis.rounds` is how many
tries it read and `since` the first one's end. It is an estimate from history,
never a quote, so the rerun menu labels it so. Only finished tries of jobs the
caller can see count; a try still running does not. A model with no such try
is absent, and `models` is `[]` when the step has none. The repository must be
one the caller can see (`not_found` otherwise); `repo` must be `owner/name`
and `step` a name of at most 200 bytes, or the read is `bad_params` and never
sent. An attached factory older than the route answers `not_found`.

Under hello `factory.step_copies`, a step in `steps[]` carries `copies:
{done, total}` while it fans out (a step whose `fanout` is `per-file`,
`per-finding` or `per-claim`): of the copies the step's conversation handed
out as tasks in its latest round, `total` it handed out and `done` have
finished, however each ended (done, failed or unverified; an interrupted copy
has not finished). The runner records it as copies start and end, so a step
reads `test ×4 · 3 of 4` as `copies: {done: 3, total: 4}`. It is absent on a
step that handed out no copy yet, on a step that does not fan out, and on
steps recorded before the factory kept it; a new round starts without it. A
worker reports it only to a factory that admits it on the pulled job
(`step_copies`).

Under hello `factory.copy_tests`, `copies` also carries `each: [{title, state,
tests?}]`: every copy in the order the conversation handed them out, its title,
`state` in the plain words its task row says (`working`, `finishing`, `done`,
`incomplete`, `your call`, …), and `tests: [{command, passed?, failed?,
skipped?}]`, one per test command the copy's last worker ran, from that
command's latest run as its own output stated the outcomes (Go verbose or
JSON, TAP, a pytest summary; the same reading a check step's `tests` uses).
A run whose output was cut counts only when its whole output was read back;
a copy that ran no test that stated outcomes has no `tests`. They are the
copy's receipts from its own working copy, never a verdict, so a desk says
`unit 162 · integration 38` per copy beside the step's own checks. Absent on
copies recorded before the factory kept them. A worker sends `each` only to a
factory that admits it on the pulled job (`copy_tests`); one that admits
`step_copies` alone is sent `{done, total}`.

A done step's `passed` says who passed it. On an approve step it is
`{by: "manager" | "person", handle?, why?}` as before. Under hello
`factory.step_passed_any` it covers every step kind: a step whose own until
rule was met when it finished carries `{by: "rule", rule}`, where `rule` is
the until word the factory's judge read (`done`, `clean`, `green`, `proven`
or `no new failures`); a step taken as it stands at the accept door carries
`{by: "person" | "manager", handle?, why?, accepted: true}`. No model and no
person decided a `rule` pass. `passed` is absent on a step that is not done,
on a step nothing recorded a pass for (such as one finished before the
factory kept it), and on an acceptance recorded before codeaf kept who
accepted. A worker's copy records the rule pass itself; the factory records
it again from the worker's report, so no report field carries it.

This corrects outcomes carried by the existing `factory.job` and
`factory.queue` replies; method parameters, hello features and error codes
are unchanged. Round numbering and limits are unchanged: an explicit rerun
advances the round and grants the step's configured allowance anew; automatic
recovery still consumes its separate bounded retry allowance. Result words
and the rejected flag do not determine those allowances.

An engine whose hello carries `factory.job_area` sends `area` on each job of
`factory.queue` and on `factory.job`: the part of the repository the job's
change touched most, the repository's declared area or else the top-level
directory with a trailing slash (`"cli/"`). Under a container directory (`src`,
`internal`, `pkg`, `lib`, `app`, `apps`, `packages`, `crates`, `cmd`) it is the
first two segments (`"internal/factory/"`), and a file directly inside one is
the container (`"internal/"`). Every response that carries the job says the
same area. It is absent when the job changed no file or only files at the root.

### Factory job facts (`factory.job_source`, `factory.job_steps`, `factory.job_runs_on`, `factory.job_merge_offered`, `factory.job_approver_path`, `factory.job_runner_time`)
An engine whose hello carries `factory.source_reads` sends `reads` on each
`factory.queue` source and on `factory.jira_status`. These are the source's
newest completed reads, newest first, with at most 20 kept: `{at, count, new,
trouble?}`. `count` is how many entries the read listed. `new` is how many of
them were jobs the factory did not hold before. `trouble` holds the failure's
few words for a read that failed. A source with no recorded read has no
`reads`.

Hello `factory.jira_write_back` adds `write_back:{pr_link, merged}` to a
connected `factory.jira_status`. It also adds `factory.jira_write_back
{factory, pr_link?, merged?}`, which turns on or off the ticket comment for a
job's pull request link and the comment for its merge. Omitted fields keep
their current values. Both comments start on. A reconnect keeps both settings.
Questions and stuck notices are still posted.

An engine whose hello carries `factory.runner_machine` sends `os` (`darwin`,
`linux` or `windows`) and `cores` (logical CPUs) on each runner row, as the
runner's newest attach reported them. A worker sends its cores in the
`X-Codeaf-Worker-Cores` header, so an older factory ignores them. Absent means
unknown.

An engine whose hello carries `factory.repo_language` sends `language` on each
`factory.repos` `available` row: GitHub's primary language for that repository
(`TypeScript`). Absent when GitHub names none or an older factory did not say.

An engine whose hello carries `factory.source_week` sends `week` on the same
rows: `{start, reads, listed, jobs, waiting}` for the UTC week that starts on
Monday. `reads` and `listed` count the completed reads and the entries they
listed. `jobs` counts the jobs this source filed this week. `waiting` counts
those jobs that wait on a person now. The factory has no duplicate count.
`week` is absent when the week has no read and no job.

An engine whose hello carries `factory.claim_round` sends `round` on each row
of a job's `claims`: the round of the step that reported the claim, from 1.
The sheet keeps one row per claim; a later round that reports the same claim
replaces the row and its round, so a client can fold earlier rounds' rows. A
row without `round` was recorded before rounds were kept.

### Factory job facts (`factory.job_source`, `factory.job_steps`, `factory.job_runs_on`, `factory.job_merge_offered`, `factory.step_model`)

Each fact below is computed once in the engine (`internal/factory`) and sent on
every job of `factory.queue` and on `factory.job`; a client draws it and never
derives it again. All are additive; an engine without the word sends none of
them, which reads as unknown.

- `factory.job_source`:
  - `source: {name, ref?, url?}` on every job that says where it came from.
    `name` is `github`, a connector (`jira`), a trigger (`inbox:ops`), or
    `terminal`/`chat` for a typed job. `ref` is the job's key there in the
    source's spelling (`owner/repo#147`, `ENG-142`, `A1`); `url` is its address
    there when the source sent one.
  - `repo_url`: the repository's address, read off an address the forge gave
    for it (the job's pull request, then its GitHub issue) so a non-github.com
    host is kept; `https://github.com/<owner>/<name>` only when neither exists;
    absent when the job names no `owner/name`. Clients stop building it from
    `repo`.
  - `route: {rule, answer?: {yes, why, model?}}`: the routing rule that decided
    the job, and the AI's answer when that rule asked one. Absent when no rule
    matched.
  - `route_declined: [{rule, why, model?}]`: every other rule whose AI question
    was answered no about this job, in rule-name order. A job no rule started
    says why with it. Absent when there is none.
- `factory.job_author_handle`: `author_handle` on a job filed from Slack whose
  author is a member with a confirmed `org.identity_links` link to the Slack
  account that posted it (Slack's verified workspace and user id, recorded at
  intake; no sender can set it). It is read from the links at each answer, so a
  revoked link stops naming the member at once. `desk.author` stays Slack's
  own. Absent when no confirmed link names the author and on jobs filed before
  the factory recorded the account.
- `factory.job_started_by`: `started_by: {kind, handle?, name?}`, who or what
  started the job. `person` with `handle` (the person who started it), else
  `trigger` with the AgentField trigger's `name`, else `rule` with the routing
  rule's `name`, else `source` with the source's `name` (`github`, `jira`).
  Never the issue's author. Absent when none is known.
- `factory.job_steps`: `steps_done` and `steps_total`, always present, THE ONE
  STEP COUNT. The run's steps, then switched-on steps it has not reached; a
  skipped step counts for neither side. The Brief's `steps_done`/`steps_total`
  read the same function, and `step.index`/`step.count` stay the run's
  position, never an "N of M".
- `factory.job_runs_on`: `runs_on: {model, from}` on a read job (its current
  conversation step's model, else its next one's, else its default) and on each
  conversation step that has not finished. It is the resolution the runner
  opens the step on. `from` names the rung: `step` (a person's pick for the
  step), `job` (for the job), `one_model` (the runner runs every task on one
  model), `effort` (the model the step's effort word runs on), `factory` (the
  factory's default), `worker` (the person's worker model on the runner) or
  `runner` (the runner's launch model). Absent where this factory cannot know
  it (no pick, no default, its runner elsewhere). `model` keeps meaning the
  person's pick for the job, `factory_model` the default it was queued under,
  and `step.model` the model a step ran on; a worker's report never carries
  `runs_on`.
- `factory.step_model`: a pipeline file's chat step may pin its model with
  `model: <id>` (one id, no spaces, at most 200 characters; a check, post,
  agentfield or person step takes none and the file says so). The job's steps
  carry it as `pipeline_model`, and `runs_on.from` is `pipeline` when it chose
  the model: below a person's pick for the step or the job and a one-model
  runner, above the effort word and every default.
- `factory.job_merge_offered`: `merge_offered_at` (RFC 3339) is when the job's
  manager last offered the person the merge of its open pull request again
  (`factory_answer` action `offer_merge`, through `POST
  /v1/jobs/{id}/offer_merge`), which it does when the person asks to merge or
  whether the job is ready to, and only while the merge gate offers Merge. A
  client brings the job's Merge card up again, as it stands now, when the value
  moves. Absent when never re-offered. It merges nothing.
- `factory.job_approver_path`: `needs_you.approver_path` is, beside
  `needs_you.approver`, the step's `who_paths` path (as the step lists it)
  whose approver the wait names: the most specific path the job's files touch
  (`factory.approver_paths`). The desk says "waiting on @priya for ledger/"
  from it and never matches paths itself. Absent when the step's own `who`
  applies, and whenever `approver` is absent.
- `factory.job_runner_time`: `runner_time: [{machine?, seconds}]` is the wall
  time runners held the job, one row per runner machine (`machine` as it
  registered, absent when it gave none). Each hold counts once it ends, from
  when it began to when it ended, or, for a hold that lapsed, to when its
  runner was last recorded as heard; a hold still running is not counted yet,
  and a stop-only hold counts nothing. Absent for a job none of whose holds
  has ended since the factory began recording it. A client never multiplies
  it by a rate of its own: under `factory.runner_prices` a row also carries
  `usd` and `priced_seconds`, what the priced part of that time cost at the
  operator's price for the machine in force when each hold ended, and how
  many of its `seconds` that covers. Both are absent for a machine that was
  never priced; a machine priced after some of its time was counted carries an
  amount for the rest only, and a later price change rewrites nothing.
- `factory.merge_rules` (the factory says `merge_rules`): NAMED MERGE RULES. A
  pipeline file's `merge:` may list `rules: [{name, max_size?, paths?}]` (at
  most 16; `name` one line of at most 80 bytes, unique ignoring case;
  `max_size` one of `xs`, `s`, `m`, `l`, `xl`; `paths` path rules read as a
  protected path is). A rule only narrows auto-merge: with rules, an automatic
  merge still needs every fact auto-merge needs (green checks, every claim
  proven, the approved head) and one rule whose every condition holds;
  `max_size` reads a person's size label, else the forge's measured diff, and
  `paths` must cover every file the pull request changes at the head being
  merged. Unknown facts match no rule, and then the job waits for a person's
  Merge ("no merge rule matches this pull request"). The first rule that holds
  names the merge: `merge.run.rule` reads `rule: <name>` and
  `merge.run.rule_name` the name ("Merged by · rule: small and green"). A
  person's merge and an auto-merge with no rules carry no `rule_name`. The
  rules are pinned with the policy when the proof is approved and read as
  `merge.rules` on the job and `merge.rules` in a pipeline source. A personal
  file's `merge.rules` is ignored with a problem. `merge.rules` is a runtime key, so a
  preview takes it only for a file its factory attested: an older reader drops
  it and would auto-merge without the narrowing.

### Factory step check results (`factory.step_check_results`)

Under hello `factory.step_check_results`, a step in `steps[]` carries
`check_results: {passed, failed, checks?}`: the verification checks the
step's conversation ran and saw end in its latest round. `checks` is the
latest 16 of them, each `{id, purpose, outcome, ended_at}`, where `outcome`
is `passed`, `failed` or `instrumentation_error` (a check whose receipt
could not say how it ended); `passed` and `failed` count every ended check.
`verification.checks` stays the running checks only. `check_results` stays on
the step after it finishes, and a new round starts without it. It counts the
checks started since the step's conversation last began on its machine, so a
round resumed after a pause or a restart counts from the resume. It is absent
on a step that ended no check and on steps recorded before the factory kept
it. A worker reports it only to a factory that admits it on the pulled job
(`step_checks`).

### Factory job start (`factory.job_started_by`)

A job's desk carries `started_by: {by?, how, at}` under hello
`factory.job_started_by`, on `factory.job` and on the queue's rows: the job's
latest start. `how` is `hand` (a person's run or start-now press, or a job
created to start at once), `manager` (the job's manager starting it from its
chat), `rule` (the repository's start rules as the job came in), `routing` (a
routing rule that picked its pipeline), `allowance` (a go-ahead allowance) or
`schedule` (a person's scheduled start). `by` is the handle the start was
made for: the person who pressed it, the schedule's setter, or the owner a rule
or allowance started it as. It is absent when the start names nobody (a rule
start with no owner, or a manager's start). `at` is when the factory made the
start. `started_by` is kept apart from `starter`, which is ownership. It is
absent on a job not started since the factory began keeping it.

### Factory queue forecast (`factory.queue_forecast`)

`factory.queue` carries `forecast {next_approval?, next_release?}`, what the
floor will likely ask next, for the all-clear notice. NEITHER PART IS A FACT:
each carries `estimate: true` and its `basis`, and each is absent when it
cannot be reckoned; the whole object is absent when neither can.

- `next_approval: {job, step, approver?, steps_away, estimate, basis}` is the
  approve step a running or queued job of this view will reach first, fewest
  steps away (`steps_away` 1 is the step right after the current one; a
  queued job counts from its first step). `approver` is who it will wait on
  (`@handle`, `operator`, or the job's person; absent when the job has none).
  `basis` is `pipeline_order`: a step that turns out not to apply is skipped.
- `next_release: {job, machine?, from, to, n, estimate, basis}` is the running
  job likely to free its runner slot first: between `from` and `to` (RFC 3339;
  `from` is never before now), reckoned from `n` similar finished jobs' wall
  time from when its run began (`basis` `similar_jobs_wall_time`, the same
  figure as the job's `estimate.min_lo`/`min_hi`). `machine` is the runner
  machine it runs on, when known. A job already past what similar jobs took
  forecasts nothing, and a floor with too few finished jobs forecasts no
  release.

### Factory job page details

Each word below adds read facts to the jobs of `factory.queue` and to
`factory.job`. All are additive and read-only; an engine without the word
sends none of them, which reads as unknown. An absent value is unknown, never
zero.

- `factory.check_run_times`: each check in `pr.check_runs[]` (and
  `desk.check_runs[]`) carries `started_at` and `completed_at` (RFC 3339),
  when the forge says the check began and finished. Each is absent when the
  forge gave none: a commit status carries neither, and a check still running
  has no `completed_at`. A client shows a duration ("build 1m 12s") only when
  both are present, and never counts one from its own clock. A worker's report
  never sends them; the factory reads them from the forge.
- `factory.pr_forge_title`: `pr.forge_title` is the pull request's title as
  the forge showed it at the factory's last read, whoever wrote it ("Fix
  duplicate charge on retried webhooks"). `pr.title` keeps its meaning, a
  title a public act edited, which a later push keeps. Absent before the
  factory has read the pull request; a worker's report never sends it.
- `factory.step_whole`: each step that ran carries `whole: {rounds, cost?,
  wall_ms?}`, its rounds summed for the one line per step ("Build · 2 rounds ·
  $2.96 · 38m"). `rounds` is how many it ran. `cost` is every round's spend in
  this run, from the step's receipt table; absent on a step recorded before
  that table, whose `cost` is its last result's alone. `wall_ms` is the time
  its rounds took, start to finish, summed: absent while the step runs, and
  when any round's start or finish was not kept or a round fell out of the
  kept `rounds[]`. A client never adds `rounds[]` up itself. A worker's report
  never sends it.
- `factory.job_held_by_person`: a queued job a person holds (`held: true`)
  carries `held_by_person: {handle, since}`, who held it where it is
  (`factory.job_hold`) and when ("held by Lena"). It is a person's hold, apart
  from `held_by`, a computer's lease. Absent unless the job is held in the
  queue now and the factory kept who held it (a hold made before the word, or
  a pause no person made, names nobody); Resume and Start now take it down.
- `factory.job_plan_summary`: `plan_summary` is the one line the job's
  finished plan opens with, as the plan wrote it (a Markdown heading's marks
  taken off), at most 160 bytes, cut at a word with an ellipsis ("Stream in
  pages of 5k behind a cursor"). Absent exactly where `planned_files` is for
  want of a finished plan (no plan step, two of them, a plan sent back or not
  finished this round), and for a plan that wrote no words.
- `factory.pr_review_comments`: each review in `pr.reviews[]` carries
  `comments`, how many inline comments the reviewer left in that review that
  the factory reads as feedback ("Sam · commented · 2"); bare thanks, `+1` and
  the factory's own posts are not counted. Present, zero included, only once
  the pull request's feedback was read and GitHub named the review; absent is
  unknown. Each `pr.feedback_items[]` inline item also carries `ReviewID`, the
  review it was left in. A worker's report never sends either.
- `factory.job_workstream`: `factory.job` (the job's own read, not
  `factory.queue`) carries `workstream: {id, name, task?}`, the workstream the
  job belongs to (by membership, or the go-ahead group that started it) and
  its task id there, `job:<n>` as the workstream's tasks name it ("Task ·
  Billing v2 › Fix #412"). `task` is absent when the workstream hid that task.
  Absent for a job outside every workstream, one whose membership cannot be
  read, and one whose workstream the caller may not view.

Public acts (no hello word yet; the app does not read them in this phase). A
job carries `acts`, the public acts on its own pull request, oldest first:
those that wait for the person's yes, those the factory is carrying out with
the person's GitHub sign-in, and the last 20 that are over. Absent when the job
has none.

- Each act: `id`, `kind` (`edit_pr`, `change_base`, `reply`, `comment`,
  `resolve_thread`, `rerequest_review`, `rerun_checks`, `mark_ready`), the
  kind's own content (`title`, `body`, `base`, `thread`, `text`, `reviewers`),
  `by` (`main_agent` or `you`), `why`, `at`, `state` (`proposed`, `approved`,
  `running`, `done`, `failed`, `declined`), `approved_by`, and once it is over
  `result` (what it did, or the person's words on a decline), `error` (why it
  failed), `url` and `done_at`. `text` is a reply's or a comment's words
  exactly as they are posted, with the footer line "Posted by a WorkAF factory
  agent." already on. `after_push` is the commit whose push an approved act
  waits for.
- While acts are `proposed` the job's `wait` is `{who: "you", action:
  "approve_acts", words: "Approve: post 2 replies and change the base to
  dev?"}`, unless a narrower action of the person's is already waiting (a push
  to approve, a merge, the budget, a question): that wait stays and its `words`
  name the acts. `offers` then carries `acts_approve` and `acts_decline`.
- `POST /v1/jobs/{id}/act` with `{acts: [{kind, ...}], by, why?, expect?}`
  proposes acts; an act is approved at once when `by` may (the person, or the
  job's manager in Auto) and waits as `proposed` otherwise. `push`, `open_pr`
  and `merge` are accepted as kinds and never stored: a push presses or points
  at the waiting publish approval, and a merge only offers the merge card
  again. A proposal with one act the job refuses is refused whole.
- `POST /v1/jobs/{id}/acts_approve` with `{ids?, expect?}` is the person's one
  yes to every act that waits (`ids`, when sent, must be exactly the acts
  waiting, or the answer is 409); `POST /v1/jobs/{id}/acts_decline` with
  `{words?, expect?}` is their one no. Approving a waiting publish approval
  (`approve`) approves the waiting acts with it; they are carried out after
  that push has landed.
- All three answer `{factory, job, results: [{id?, kind, state, words}],
  waiting?, acts?, wait?}`. `expect` is the job's version as a number, or the
  usual `{version, state, step}` object.
- `pr.feedback_items[]` gains `Thread` (the review thread's node id),
  `CommentID`, `ReplyTo`, `By`, `Association` (GitHub's word for the author's
  standing) and `Untrusted` (anyone who is not an owner, member or
  collaborator); `pr.reviews[]` gains `association` and `untrusted`; `pr.title`
  is the pull request's title once an act has edited it.

An extra task (no hello word yet). `POST /v1/jobs/{id}/task` with `{words,
now?, by?, expect?}` sends a delegate into the job's checkout with `words` as
its instructions; `by` is `main_agent` or `you`. It answers `{factory, step,
runs}`: `step` is the step it runs as (`task`, `task2`, …, or `followpr` on a
job whose pull request is open) and `runs` is `now` or `after_round`. A
refusal is 409 with the reason in `error`. A task step is on the job's `steps`
with its instructions as `ask` and who asked as `by`; a task that waits for a
running Follow PR round is `follow_up.next`. `offers` carries `task` wherever
one is taken.

A stop the job's manager decides first (no hello word yet). A job that stops
on something its manager may decide (out of rounds, a step's question, a failed
step, results not saved, a failed publish that was approved, a Follow PR stop)
stores `wait: {who: "main_agent", what: <the action the person would be asked
for>, deadline}` and is read by the app as running, with `state_presentation`
`{kind: "running", title: "Running", detail: "The main agent is deciding what
to do."}` and no `needs_you`; `wait` and `offers` stay as stored. When the
manager's one turn has not moved the job, the job reads as it would have:
`needs_you`, and `wait.who` `you`. `POST /v1/jobs/{id}/manager_decide` with
`{decision, step?, words?}` is the manager's decision: `another_round`,
`send_back`, `rerun`, `accept`, `resume_pipeline`, `retry_publish`,
`wait_github` or `hand_to_person`. A decision that does not fit the stop, a
third time the manager puts one step back to work, and any stop that is the
person's alone (an approval of something public in Manual, the merge, the
budget, a take-over) are refused with 409 and a sentence in `error`.

An engine whose hello carries the feature `factory.estimate` reads an issue
with a complexity rubric and measures cost from its own finished jobs; a model
never writes a price. A job's `triage.rubric` is `{scope, clarity, coupling,
proof, novelty}`, each `{score 0..2, why?, low?}` (`low`: judged without the
repository), plus `from` (`read` or `scout`), `complexity` (0..10) and `band`
(`small` 0–3, `medium` 4–6, `large` 7–10), with `band_near` naming the
neighbouring band when the sum sits on an edge (3 or 4, 6 or 7) so the desk
shows both; `triage.est` is gone. An open job
carries `estimate {usd_lo, usd_hi, min_lo, min_hi, n, repo?, widened?, basis}`:
the 10th to the 90th percentile of `n` finished jobs (about eight in ten land
inside), in `repo` (absent: every repository). `basis` is `read` when they are
the nearest on the job's read, or `kind` when the job has no read or too few
similar read jobs and they are the latest finished jobs of the same kind, read
or not (the desk says `from 12 jobs in api, not read`). Every finished job
counts. The estimate is absent while fewer than five jobs finished on both
bases. A running job's `estimate.left {usd_lo, usd_hi, n}` is what similar
finished jobs spent past this job's spend so far, over the `n` that spent at
least that much (absent below five; a running job with `left` alone has `n` 0).
`queue.desk.estimates {jobs, hit, of, basis?}` is how many finished jobs the
figures see and how many of `of` backtested jobs spent inside their range;
`basis {read?: {hit, of}, kind?: {hit, of}}` is the same per basis, which is
backtested and widened on its own.

An engine whose hello carries the feature `factory.estimate_new` serves
`factory.estimate_new {factory, repo, kind}` (`GET
/v1/repos/{owner}/{repo}/estimate?kind=K`): what a job of that kind will
likely cost before it exists, for New job's Start now. It answers
`NewEstimate {factory, repo, kind, estimate?}`, where `factory` is the
factory itself (`{name, address, version}`, as in a queue) and `estimate` is the kind
pool's figure (basis `kind`, the repository first, then every repository),
from the finished jobs the caller can see, and is absent below five. The
repository dry run adds `cost_jobs`, that repository's finished jobs.

An engine whose hello carries the feature `factory.scout` serves
`factory.scout {factory, job, refresh?}` (`POST /v1/jobs/{id}/scout`): Look
closer. A model with `factory.repo_read`'s read-only tools on the factory's
own checkout reads the job's issue again, within at most 12 tool calls, one
minute and $0.10, and answers `ScoutLook {factory, job, cached, scout}`.
`scout` is `{files [{path, why}], plan [three steps], unknowns [questions],
tests [paths], rubric (from `scout`, each factor with `cite` "path:line"),
cited, dropped, calls, usd, model, took_ms, head, at, stale}`. Every path it
shows exists at `head`; `dropped` counts the paths the model named that did not
(`cited` is how many it named). The same issue text at the same head answers
the kept look free (`cached: true`); `stale` on a job's look says the issue
changed since (a moved head is found by the next look, which then runs anew),
and `refresh: true` asks for a new one. The look also lands on the job
(`job.scout`, its rubric replacing the read's), and its cost goes on the spend
ledger as `factory scout`. A new look is refused `limit` at the month's $10 of
factory looks ("Monthly limit for AI reached") or 20 looks a day in one
repository ("Daily limit for this repo reached"); a look with no answer within
its budget is `no_answer`; a repository with no checkout is `not_cloned`.
`queue.desk.scout_price` is what a typical look cost, absent before the first.

An engine whose hello carries the feature `factory.read_on_arrival` serves
`factory.read_on_arrival {factory, on?}` → `{on}`: "Read new issues as they
arrive", the factory's `read_on_arrival` in `GET /v1/settings`. Off (the
default: AI runs only on a person's click), the factory's AI reads
nothing by itself; on, each new issue gets the arrival read and a job the start
rules would start gets a look closer before it launches. Either way a read never
starts a job: size labels and the start rules decide; a read's rubric only places
the job among similar finished jobs, so its measured cost over `max_cost` asks
first. With `on` the operator changes
it (`PATCH /v1/settings`); anyone else is `forbidden`.

An engine whose hello carries the feature `factory.runner_prices` serves
`factory.runner_prices {factory, prices?}` → `{prices}`: the operator's price
per hour, in US dollars, of each runner machine by the name it registered
under, the factory's `runner_prices` in `GET /v1/settings` (absent there when
none is set; `{}` here). With `prices: {machine: usd}` the operator sets each
machine named (`PATCH /v1/settings {runner_prices}`): 0 takes a machine's
price off and machines not named keep theirs; a price is more than 0 and at
most 1000 an hour, a machine name one line of at most 255 bytes, at most 256
machines, and a change with any price out of bounds is refused whole
(`bad_params`). Anyone but the operator is `forbidden`. A price counts from
the next hold that ends on that machine (`factory.job_runner_time`).

An engine whose hello carries the feature `factory.read` serves `factory.read
{factory, jobs}` (`POST /v1/read`): the arrival read of exactly the chosen jobs,
now, whatever `read_on_arrival` says. It answers `ReadResult {read, skipped,
failed}`: jobs read now; jobs skipped (already read, not an issue job, not
visible to the caller, or past the first 20 read); jobs whose model call
failed, left unread to try again. A factory with no model key fails every job.
`queue.desk.last_read_cost` is what the last read cost, for "about $X".
Both read and scout bank each reported provider charge once on Spending,
including failed generations. Their methods, replies and hello features are unchanged.

An engine whose hello carries the feature `factory.repo_checkout` answers
`factory.queue` with `checkout_state` on each of `repos[]`: how a run of that
repository gets its folder on the factory's machine, in the words a job's own
`checkout` says and from the same check a start makes. It is `here` (a
checkout is known), `will_clone` (the runner clones it on the first job's
first step; the normal state of a repository no job has run on yet) or
`missing` (a start is refused 409 `needs_checkout`), and it never names a path.
It is absent on a factory that does not know its machine's checkouts and on an
attached factory older than the field, which says nothing rather than a guess.

An engine whose hello carries the feature `factory.repo_keeper` answers
`factory.queue` with `keeper: {by, at}` on each of `repos[]` the factory
keeps one for: the handle of the operator who last turned the repository on
(`factory.repo_set` with `on: true`, or a whole list that added it), and when.
It is absent on a repository turned on before the factory kept it.

An engine whose hello carries the feature `factory.repo_branch_prefix` answers
`factory.queue` with `branch_prefix` on each of `repos[]` whose operator set
one: how every new job branch on the repository starts (`"fx/"`, so a job's
branch is `fx/12-fix-login` instead of `<person>/12-fix-login` or
`factory/12-fix-login`). It is absent for the default and on an attached
factory older than the field (whose features lack `repo_branch_prefix`). The
same engine serves `factory.repo_branch_prefix_set {factory, repo, prefix}`,
carried once to `PUT /v1/repos/{owner}/{repo}/branch-prefix`. The HTTP receipt
carries `{factory, repo, prefix}`, and the app method returns `{repo, prefix}`.
`prefix` is required: one segment of
lower-case letters, digits and dashes, at most 32, not starting or ending with
a dash, with or without its slash (answered with it); `""` takes the repository
back to the default. Anything else is `bad_params` before it is sent; a
narrower rule than git's own on purpose, because a restarted worker finds a
job's branch again only under such a prefix. Only the factory's operator may
set it (403 otherwise), and the repository must be one they can see (404). A
job takes the prefix at its first start and keeps it for its life, so a prefix
changed later names only branches not made yet; a job whose branch is already
made or recorded keeps that branch, and a runner older than the prefix names
the branch as before.

An engine whose hello carries the feature `factory.repo_remove` serves
`factory.repo_remove {connection, repo}`, carried once to
`DELETE /v1/repos/{owner}/{repo}` and answered `{repo, removed: true}`. It
removes a connected repository from the factory: it leaves the watched list,
the settings the factory kept for it (keeper, branch prefix) are forgotten,
nothing works on it, and the operator's removal is recorded as `disconnected
repo`. Its finished jobs stay on `factory.queue` and readable by their own
read. GitHub's link, tokens and discovered list are not touched. Only the
operator may remove (403 otherwise); a repository with a job running, queued
or waiting on a person is refused as `conflict` naming them (the factory's 409
`has_running`), and one not connected is not found (404).

An engine whose hello carries the feature `factory.repo_read` (and
`FactoryCapabilities.repo_read`) serves `factory.repo_read {factory, repo, op,
path?, pattern?, from?, to?, job?}`: one read-only look at the factory's own
checkout (`GET /v1/repos/{owner}/{repo}/read`), from git's object store at the
default branch's tip, or at job `job`'s head commit when the checkout has it.
`op` is `tree` (a folder's children: `entries` of `{path, type, size?}`, at most
500), `grep` (lines matching the RE2 `pattern`, at most 256 bytes: `hits` of
`{path, line, text}`, at most 50, searched for at most 5 seconds) or `read`
(lines `from`..`to` of one file: `text`, at most 400 lines and 32 KiB, with
`size` and `eof`). `truncated` says a bound stopped the answer. `untrusted` is
always true: the text is the repository's own and is data, never
instructions. Credential-looking paths (`.env*`, `*.pem`, `*.key`, `id_*`,
`.git/`, `.npmrc`, `.netrc`, `.pypirc`, `credentials*`, `*secret*`, `*.p12`,
`*.pfx`, `.aws/`, `.ssh/`, `.docker/config.json`, `kubeconfig`) are absent from
`tree` and `grep`, and naming one is `forbidden` with the message `denied`; a
binary file is `unreadable` with `binary`; a repository with no checkout on the
factory's machine is `not_cloned`; one the caller cannot see is `not_found`. A
factory older than the route is `conflict`.

An engine whose hello carries the feature `factory.job_brief` serves
`factory.job_brief {factory, job, since?}`: the job's newest brief version as
its factory keeps it (`GET /v1/jobs/{id}/brief`). `status` is `ready`,
`generating`, `failed` (with `failure` and `failed_after`) or `stub`; a stub
(`brief.stub: true`, `rev: 0`) is made from engine data alone before the job
has a version: the issue's line, `steps_done` of `steps_total`, the facts and
no blocks. `brief.facts` are computed by the factory from the steps' structured
results (test counts or exit, findings, proof claims shown of total, rule
checks), never by a model; each names its `evidence {step, try, kind, ref?}`.
`changed_since_seen` lists the keys (`verdict`, a fact's `key`, a block's
`kind/heading`) changed after rev `since`, or by the newest version when
`since` is absent. A factory older than the route is `conflict`.

With hello feature `factory.job_brief_verdict_behind`, the reply also carries
`verdict_behind: bool`, including in `factory.job_brief_write.current`. The engine
compares the newest kept version's input hash with the current job input: a
changed state, approval, publication receipt or newer step makes it true until a
new version is kept. A failed write keeps the old verdict and its hash. The desk
shows that verdict as out of date when this flag is true. A stub is false; a kept
legacy version without an input hash is true until refreshed. Params and error
codes are unchanged.

An engine whose hello carries `factory.job_brief_writer` writes the briefs of
this machine's factory: after a step reports, when a step waits on its person,
when proof waits for publication approval, and at publication or the job's end.
Publication includes a PR opened or updated and a comment posted; end outcomes
include shipped, merged, closed without merge, stopped and failed runs, plus a
failed publication. Each job's news is taken as one after 10 seconds. Lifecycle
triggers come from committed store updates, separately from chat step metadata.
Auto's routine proof approval does not force an intermediate write; an exception
waiting on a person does. A normal manual job gets two additional forced writes:
at proof approval and after publication, folded when they share a burst. A
forced update that finds an earlier write generating remains in the debounce
until the writer is available. Stops before a round starts refresh too; they
need no failed-step record. The write is one errand
on the job's agent under the `brief` role (the small-work tier the small-jobs
model pins). The factory checks the answer against the job (`POST
/v1/jobs/{id}/brief/begin` and `/brief/keep`): the palette's limits, evidence
that names a step and try the job has, and every number in a claim found in its
evidence. The writer's input includes the job state in words, whether proof
approval waits, the approval kind and state, the PR number and state, publication
attempt and outcome, comment receipt and how the job ended. These facts enter the
input hash, so a lifecycle change cannot skip as unchanged. Evidence kind `pr`
refers to the published PR with no step and supports its number; an unrelated or
unsupported number is still rejected. The session books each provider call to the ledger and job's spend
once, including rejected drafts and calls whose keep request fails. Keeping a
version records its cost for the brief guard without charging the job again.
An app-side brief's charge remains on the factory when a remote worker reports
its additional spending. A failing verdict keeps the previous version and marks the brief `failed`. Without
a person's ask, a version is written only when the last one cost at most $0.03
and the brief's spend stays within 5% of the job's; an ask opening, the job's
end and a retry are written regardless, and unchanged inputs are never written
twice. `factory.job_brief_write {factory, job}` is the page's Retry: it answers
`{skip?, kept, drops: [{part, reason}], model?, cost_usd?, current:
FactoryJobBrief}`, with `skip` `writing` while another write is under way.

### Job references and jobs without a GitHub issue

`factory.job` and `factory.queue` return a job's `ref` as display text:
`api#87` for GitHub issue 87, or `job 21` when `num` is zero. A local
job id is never a GitHub issue number. Step briefs for such a job explicitly
say it has no GitHub issue, including Plan, Review and Proof.

The numeric `job_id` is the factory document id used as the `job` parameter
in app methods. The string `id` is an opaque compatibility key: it retains
its previous spelling (including `api#21` for a job with no issue). Use `ref`
for labels; never parse either identity into a GitHub link. Existing HTTP
reference lookups, worktree names and saved chat markers remain valid;
saved jobs need no migration. GitHub links come from the job's `url` and
actual issue `num`, never the local document id.

`factory.issue_comment {factory, job, body}` refuses a job with `num: 0`
with wire code `conflict`, typed outcome `refused`, and the message
"this job has no GitHub issue to comment on". It makes no GitHub call.
The existing `factory.remote` and `factory.issue_comment` hello features
continue to apply; no method, parameter or reply field is added.

## factory.job_context_set

Hello feature `factory.job_context` and capability `job_context` announce this
write. `factory.job_create` refuses `context` as an unknown field.

| Parameter | Rule |
| --- | --- |
| `factory`, `job` | One attached Factory and a positive job number. |
| `expect` | Required `expect.version` from the job read; stale versions answer `stale` without changing attachments. |
| `context` | Required list of at most 20 `{title, markdown, source?}` attachments. Title is 1–200 characters after trimming; markdown must contain more than whitespace (blank markdown is `bad_params` "context markdown must be non-empty"); source is at most 500 characters. Total markdown is at most 100,000 characters, separate from the 20,000-character `text` limit. `[]` clears attachments. |

The engine sends one `POST /v1/jobs/{id}/context` with `{context, expect}`.
The job must be in Backlog or queued with no run (no stream): before its first
run, or after Bring back cleared its last one, so its next run reads it. Caller rules
match model edits: solo callers, the job's person, or anyone when no person is
assigned. A begun job answers `conflict`: "The job has started; its steps
already read their context." Malformed attachments answer `bad_params` before
transport. The Factory validates again and records one activity per replacement.

Job, queue and `current` reads list `context: [{title, source?}]` only.
Worker admission carries full markdown. A non-skipped conversation `plan`,
otherwise the first non-skipped conversation, receives every attachment whole
after notes as reference material. Without a stream only eligible stages count.
Other steps receive none; attachments never enter a GitHub issue, PR or comment.

Reply: `FactoryJobActed` with `action: "context_set"`, `job`, optional `current`.
The mux's 404/405 (including "factory endpoint not found") means `conflict` with
`detail.reason: "factory_too_old"`; JSON "job not found" stays `not_found`.
A lost answer or 5xx is `uncertain`. The engine never re-sends the write.

## files methods

| method | params | result |
|---|---|---|
| `files.complete` | `{agent, limit, path}` | `PathCompletion` |
| `files.diff` | `{agent, base, path}` | `FileDiffResult` |
| `files.find` | `{agent, limit, query}` | `GroupsResult` |
| `files.read` | `{agent, limit, offset, path}` | `FileReadResult` |
| `files.stat` | `{agent, paths}` | `FilesResult` |

## harness methods

| method | params | result |
|---|---|---|
| `harness.list` | `{}` | `HarnessListResult` |

## health methods

| method | params | result |
|---|---|---|
| `health.check` | `{}` | `HealthResult` |

`health.check` answers plain facts an assistant can cite: `version` and
`build`, `started_at` and `uptime_s` for this engine process, `resume` when
this start carried on replies or tasks the last quit stopped (`at`,
`replies_resumed`, `replies`, `tasks`; absent when there was nothing),
`disks` with `free_bytes` and `total_bytes` for the filesystem of the work
folder (`work_folder`) and of codeaf's home (`codeaf_home`), each with an
`error` instead when it could not be read, and `factory`, the local factory's
status as `factory.local_status` shapes it. On every OS, the optional
`provider_key`, also returned by `setup.get`, is the launch-cached OpenRouter auth
reading: `state` is `ok`,
`invalid`, or `unknown`, `checked_at` is present after a probe finishes, and
`message` gives the reconnect hint for an invalid key. Starting the engine makes
no key-check request. codeaf checks it once in the background when setup or health
is first read, with a two-second deadline. Reads never wait for the auth probe;
until it completes they say `unknown`. A key handover also starts the check, and
the cache deduplicates later reads for the same key and address for this launch.
A real turn's 401 invalidates the matching cached credential. `codeaf doctor`
checks directly on every OS, only when explicitly invoked.

On Windows, optional `checks` contains the same machine readiness rows as doctor:
git availability,
`git config user.name` and `user.email`, gh availability and `gh auth status`,
and native Git Bash resolution on Windows. Each row has `name`, `state`
(`ok`, `error`, `info`, or `unknown`), `message` and `fix`. Missing gh is `info`.
Each command has a two-second timeout and inherits the user's normal environment;
the shell resolver bounds its git-shim lookup at three seconds. The method opens
no conversation. Linux and macOS omit `checks` and run no git or gh commands
on desk setup/health reads, avoiding gh login Keychain prompts. Explicit
`codeaf doctor` runs machine checks on every OS. Existing wire fields, events and
saved setup retain their meanings; new fields are optional and old payloads still
decode. Fresh setup on every OS proposes the CLI default without replacing a
saved model. Provider health is transient and is not saved in setup. hello says
`health.check`.

## inbox methods

| method | params | result |
|---|---|---|
| `inbox.answer` | `{id, option, scope, text, why}` | `UndoUntilResult` |
| `inbox.back` | `in.IDParams` | `Empty` |
| `inbox.dismiss` | `in.IDParams` | `Empty` |
| `inbox.later` | `in.IDParams` | `Empty` |
| `inbox.list` | `{list, query}` | `ItemsCountsResult` |
| `inbox.open` | `in.IDParams` | `AgentTaskResult` |
| `inbox.undo` | `in.IDParams` | `Empty` |

Hello says `inbox.dismiss` when the engine serves `inbox.dismiss`; a client offers
Dismiss only then.

## keys methods

| method | params | result |
|---|---|---|
| `keys.check` | `in.KeyParams` | `KeyCheck` |
| `keys.remove` | `in.ProviderParams` | `Empty` |
| `keys.set` | `in.KeyParams` | `Empty` |

A credential a door gives an app-run engine (a pasted GitHub token through
`factory.setup_connect`, a Jira token, an AgentField key and node secret through
`factory.agentfield_connect`) is held in memory and handed to the app to keep, BY
PULL, never on an event: the engine emits an empty `credentials.changed`, and the
app's core calls `credentials.take`, which answers each change once, the latest per
provider, as `{changes: [{provider, key}]}` or `{provider, removed: true}`; a change
not taken within 60 seconds is dropped. The core keeps the key in its secure store
under `provider` and hands it back at the next launch with `keys.set {provider, key}`,
which queues nothing. `keys.set` takes `github`, `jira`, `agentfield` and
`agentfield-node` this way, beside the model providers. Hello announces
`credentials.take` when the engine serves it.

| method | params | result |
|---|---|---|
| `credentials.take` | `Empty` | `CredentialsTaken` |
| `credentials.ready` | `Empty` | `Empty` |
| `credentials.confirm` | `{ticket, applied}` | `Empty` |

`credentials.ready` is also a hello feature. The native host calls it after its
secure-store hand-back is complete, including a successful read of an empty store.
Provider key sync stays idle until then. A provider change in `credentials.take`
has a nonzero `ticket` and an `expected_key` (empty when the store had no key).
The host compares the current stored key before persisting the proposed key or
removal, then calls `credentials.confirm` with the ticket and result. The engine
accepts a successful confirmation only while the captured local revision still
matches. Failed writes can retry for the ticket's remaining lifetime. A client
without these methods still uses the original `credentials.take` behavior for
credentials entered through factory doors.

## manual methods

| method | params | result |
|---|---|---|
| `manual.corpus.set` | `in.ManualCorpusParams` | `ManualCorpusResult` |

`manual.corpus.set` registers the app's own manual pages, replacing every page
an earlier call set. Each page is `{name, markdown}`: a lowercase slug and its non-empty
Markdown, at most 64 pages, 32 KiB a page and 512 KiB in all; an empty list
removes them. The engine keeps them in memory for its lifetime and the chat's
`manual` tool searches them beside codeaf's own pages, filed as
`workaf/<name>`. The answer lists those names. hello says `manual.corpus.set`.

## media methods

| method | params | result |
|---|---|---|
| `media.attach` | `{agent, source, version}` | `MediaAttachResult` |
| `media.attach_frame` | `{agent, at_ms, png, source, version}` | `MediaAttachResult` |
| `media.attach_range` | `{agent, from_ms, source, to_ms, version}` | `MediaAttachResult` |
| `media.get` | `{agent, source}` | `MediaResult` |
| `media.list` | `{agent, cursor, limit}` | `MediaPage` |
| `media.resolve` | `{agent, expect_version, path}` | `MediaResult` |

A media source may carry `task_id` (the recorded task reference, as in task reads) and `step_id`
(the producer's step ID). Both are present only when recorded together at the
task's tool invocation. In `media.list` and `media.get`, `task_title` and
`step_title` are display words read from the same conversation's task record.
`step_ordinal` is one-based. It accompanies `step_count` when the current
task record supplies the complete step sequence and names the recorded call.

## members methods

| method | params | result |
|---|---|---|
| `members.add` | `in.MemberAsk` | `MemberResult` |
| `members.brief` | `{agent, crew}` | `{brief}` |
| `members.brief.set` | `{agent, base, crew, text}` | `{brief}` |
| `members.cap` | `in.MemberAsk` | `MemberResult` |
| `members.handle` | `in.MemberAsk` | `MemberResult` |
| `members.home` | `in.MemberAsk` | `MemberResult` |
| `members.move` | `in.MemberAsk` | `MemberResult` |
| `members.pause` | `in.MemberAsk` | `MemberResult` |
| `members.remove` | `in.MemberAsk` | `MemberResult` |
| `members.resume` | `in.MemberAsk` | `MemberResult` |
| `members.role` | `in.MemberAsk` | `MemberResult` |
| `members.start` | `in.MemberAsk` | `MemberResult` |
| `members.stop` | `in.MemberAsk` | `MemberResult` |

## memory methods

| method | params | result |
|---|---|---|
| `memory.applies` | `in.MemoryAppliesAsk` | `MemoryScopeSnapshot` |
| `memory.forget` | `in.crewID` | `Empty` |
| `memory.list` | `{limit}` | `MemoriesResult` |
| `memory.remember` | `in.MemoryNoteParams` | `Memory` |
| `memory.note_edit` | `{id, rev, text}` | `{id, rev}` |
| `memory.note_forget` | `{id, rev}` | `Empty` |

`memory.remember {text}` is a direct Settings write under the profile's existing
`remember` permission. It stores a person-authored memory for the user everywhere
and returns the saved `Memory`, including the existing row if the note is already
saved. It requires no chat and runs no model.

Hello `memory.manual_notes` advertises revisioned manual note management.
`memory.list` and `memory.remember` include `rev` for editable personal notes.
`memory.note_edit` keeps the ID and returns the new revision. The profile's
`remember` permission also applies to edits. `memory.note_forget` removes
the note from the active list. Both require the read revision. A changed
note returns `stale`. A missing note or one outside this scope returns
`not_found`.

## models methods

`models.list` waits at most three seconds for discovery already in flight and
returns the models available then. When a pending catalog or provider listing
completes, the app emits `models.changed` with empty data (`{}`) and the usual
sequence number. Read `models.list` again to obtain the completed list. Repeated
reads do not start polling. Notices enter an ordered queue without holding the
backend lock while waiting for stdout. Close removes the completion subscription
and cancels and joins the initial catalog waiter and wire sender.

| method | params | result |
|---|---|---|
| `models.availability` | `{model, agent?}` | `ModelAvailability` |
| `pictures.chat_quote` | `{agent, prompt, model, style, aspect, size, variants, reference_attachment_ids, task_id?, step_id?}` | `{quote_id, model, provider?, estimated_usd, expires_at}` |
| `pictures.chat_ask` | `{agent, quote_id, client_id}` | `{request_id, entry_id}` |
| `models.list` | `{}` | `ModelsResult` |
| `models.pin` | `{ids}` | `SettingsResult` |

Each `Model` in `ModelsResult` carries `id`, `name`, `provider`, and, when
known, `provider_name`, `default`, `listed_at` (the catalog's listing time, Unix
seconds), `price_in_per_m` and `price_out_per_m` (US dollars per million input
and output tokens), `context_length` (tokens) and `arena_elo` (the best Design
Arena Elo the catalog carries). Every one of these facts is absent when nobody
published it. A price is never sent as `0` for an unknown price; a present `0`
is a model the catalog says is free. A model priced by the request has no
per-million figure, so both prices are absent, from a connected service as
from any other. Prices are rounded to a billionth of a dollar per million, so
$0.10 goes out as `0.1`.

A `Model` may also carry `limits`, a list of `ModelLimit` saying where the model
falls short of what the app asks of one. The engine reports the facts and the
app words the warning. `limits` is absent when nothing is known against the
model, and today only a model of an Ollama service (provider `ollama`) can carry
one: on each `models.list` the engine asks that server's own API, at the
service's address without its `/v1`, what it runs now (`GET /api/ps`) and what
it says about each of its listed models (`POST /api/show`). Each question waits
at most 300 ms, all of them 600 ms, inside the list's three seconds; a server
that is absent, refuses or answers in an unknown shape reports no limit.

| `kind` | sent when | other fields |
|---|---|---|
| `small_window` | a window the server is known to give the model is under `needs` | `window`, `needs`, `source`, and `most` when known |
| `no_tools` | the server lists the model's capabilities and `tools` is not among them | none |

`needs` is the window the app's prompts ask for, 32000 tokens (the engine's lean
threshold). `source` says how `window` is known: `loaded` (the server is running
the model with this window and its Modelfile sets no `num_ctx`), `modelfile`
(its Modelfile sets `num_ctx`, which overrides the server's own setting and is
what the app's next turn loads the model with, since the engine's requests set
no window; `window` is the Modelfile's figure whether or not the model is
loaded, because a running window may be another client's) or `last_loaded` (not
loaded, nothing sets it, and `window` is what this engine last saw the server
running the model with in `GET /api/ps`, at a list). A window of `needs` or more
is no limit; a Modelfile's figure is judged clamped to `most`, as the server
clamps it, so a Modelfile asking for more than the model can hold still has a
`small_window` when `most` is under `needs`. A model that is not loaded, sets no
`num_ctx` and has not been seen running has no `small_window`: the server
decides its default window when it loads a model, from the machine's memory or
the person's setting, and its API does not say what that will be. The engine
remembers each model's last window per service address for as long as it runs,
not on disk, and at most a few hundred models' windows, dropping the oldest.
`most` is the most the model itself can hold, when the server says. A model the
server only forwards to another machine has no `small_window`. A server that
sends no capability list has no `no_tools`, and a model whose capability list
lacks `completion` (an embedding model) has no limits at all. A list that runs out of time before
it can ask about a model repeats that model's limits from the last list that
could. Engines before `last_loaded` could send `source` `default` with no
`window`; an app reads it as nothing measured and shows no warning for it.

When a turn ends on an Ollama model the server was not running at the last
`models.list`, or one that list gave a `small_window` of a size other than the
one it had when a turn last raised such a notice, the engine emits
`models.changed` once for that turn: the turn loaded the model, or may have
reloaded it with a larger window after the person raised Ollama's setting, so
the next list reads the window the server really gave it. A small window that
stays the same raises one notice, not one per turn. A model the server lists as
running without a window is not counted as not running, and a model the list
after such a notice still finds not running raises no further notice for not
running until a list sees it running. A turn of a hosted chat, which runs on
its organisation's server, raises none.

## orders methods

| method | params | result |
|---|---|---|
| `orders.archive` | `in.OrderArchiveParams` | `OrderResult` |
| `orders.archive_preflight` | `in.IDParams` | `ArchivePreflight` |
| `orders.change` | `in.orderAt` | `OrderResult` |
| `orders.create` | `OrderCreate` | `OrderResult` |
| `orders.delete` | `in.orderAt` | `Empty` |
| `orders.estimate` | `OrderEstimateParams` | `OrderEstimate` |
| `orders.list` | `{agent}` | `OrdersResult` |
| `orders.made_in` | `in.OrdersMadeAsk` | `OrdersMadeResult` |
| `orders.not_now` | `in.orderAt` | `Empty` |
| `orders.pause` | `in.orderAt` | `OrderResult` |
| `orders.preview` | `{when}` | `OrderPreview` |
| `orders.ratify` | `in.orderAt` | `OrderResult` |
| `orders.resume` | `in.orderAt` | `OrderResult` |
| `orders.run` | `{id, run, verdict}` | `OrderResult` |
| `orders.runs` | `{id, limit}` | `RunsResult` |
| `orders.stop` | `in.orderAt` | `OrderResult` |

`orders.archive_preflight {id}` returns the order's revision as `rev`
and its running, queued and approval-waiting runs in the archive preflight
shape. A standing order can be the source of a workstream task. Those tasks
keep their existing person or everyone owner. `orders.archive {id, rev}`
checks the revision, retains the order and history, skips unstarted runs and
requests a stop for runs already in hand. The reply wraps the order in `{order}` with
`state: "stopped"` and the optional `archived_at` timestamp.

Under hello's `orders.delete`, `orders.delete {id}` takes the order away for
good, in any state, with its runs and their history, and says `order.removed`.
A proposal card still up is answered with the person's no, as `orders.not_now`
answers it. Unlike `orders.archive` nothing is kept. An unknown id is
`not_found`.

Under hello's `order_run_elapsed`, completed runs may include `elapsed_ms`.
It is the recorded finish time minus the recorded start time. Waiting runs
and runs without both timestamps leave it out.

Under hello's `order_run_references`, a finished Morning brief run with a
`detail` read through `orders.list` (its `last_run`) or `orders.runs` may
include `references: [{kind: "task", id, title, state}]`: the tasks of the
brief's Personal project that the text names by exact title or id, with the
title and state the project holds at the read. Only the rows the brief is
written from count (the project's undeleted tasks, newest 32); a title two
tasks share names neither, and a deleted or renamed task drops out. Events
(`order.changed`, `order.fired`) do not carry references; read the order.

### Orders that ask first: one waiting run, "Go, and stop asking", trust

A work order that is not yet trusted (`trust` `asks_first` or `earning`) parks each run
it starts as the Ask `order:<run>` "Run … now?" (`subkind` `order_run`) and starts it
only on the person's word. A reminder, and a watch that only looks, never ask.

**One run waits per order.** A slot that comes while a run of the order is waiting is
passed over with nothing queued, and the store itself refuses a second waiting run: one
that would wait beside another ends at once, `outcome` `skipped`, `result` `skipped`,
`line` "folded into the run already waiting for you", and the run that was waiting keeps
its id and the time it began to wait, so an answer already on its way to it still lands.
`asks.list` and the order's `asking` show exactly that one run, and a go runs the work
once: any other run of the order still waiting (an older engine could leave several) is
folded into the one answered. A run that was granted and is queued or running is not
waiting. A go given late works on what is true when it is given: the work, and a watch's
look, begin after the go.

**`orders.always`.** An engine whose hello carries `orders.always` also takes the verdict
`always`, "Go, and stop asking", on `orders.run {id, run?, verdict: "always"}` and as the
option `always` of `asks.answer` on `order:<run>`. It runs that run once, counts it as one
go, and sets the order `trusted`, so its next slots start without asking. The Ask's options
are then, in order, `go` "Go", `always` "Go, and stop asking", `skip` "Skip this one",
`not_right` "Not right". Against an engine without the feature the verdict is `bad_params`
("verdict is go, skip or not_right"); a surface draws the button only when hello names it.
Once the run has left, an answer given at another door reads `always` where the order is
now trusted with fewer than `trust_after` go's.

**Trust releases the waiting run.** When an order becomes `trusted` (`orders.change` or
`orders.ratify` with `edits {trust: "trusted"}`, or `always`) while a run of it is waiting,
that run starts as a go would start it, in the same write, without counting a go; no
trusted order is left with an open Ask. A paused order keeps its waiting run waiting.
`orders.ratify` with `edits {trust: "trusted"}` on a proposed work order saves it active
and trusted, and its first run starts with no Ask; `asks_first`, or no `trust`, keeps the
default, which asks first. `trust` `earning` is never set by an edit.

## ping methods

| method | params | result |
|---|---|---|
| `ping` | `{}` | `Empty` |

## pictures methods

| method | params | result |
|---|---|---|
| `pictures.makers` | `in.PictureMakersParams` | `PictureMakers` |
| `pictures.maker.set` | `in.PictureMakerSetParams` | `PictureMakers` |
| `pictures.quote` | `in.PictureQuoteParams` | `PictureQuote` |

The picture maker is the model that makes pictures, chosen at two reaches;
an engine that serves it says `pictures.makers` in the hello.
`pictures.makers {workspace?}` lists every model the catalogue says draws —
`price_per_picture_usd` (null when unpublished; `price_estimated` when it was
priced per megapixel or token and converted at a 1K picture), `reads_photos`,
`masks_edits`, `max_pictures`, `max_photos`, `shapes`, `transparent`,
`automatic` (Automatic may pick it) and `unavailable` with
`unavailable_reason` — and answers `everywhere` (the image slot; `variable`
names an environment variable that outranks it), `canvas` (only when
`workspace` was sent: the choice for the canvas whose working folder holds
it) and `resolved`, the model a picture made there would use now with its
`scope` and `reason`, or no model and a `message` a person can act on
(`no_provider`, `none_advertised`, `unconfirmed`, `model_required`).
`pictures.maker.set {scope: everywhere|canvas, workspace, model}` chooses; an
empty model is Automatic. A canvas is named by its working folder, the folder
its agents run in.

A picture's render (`render.get`, `render.list`) says `picked`: `chosen` or
`automatic`. Each request uses one model. A chosen model that fails to
answer records `refusal: chosen_not_answering` and may offer a model in
`options` for the person to choose on a new request. A chosen model that cannot read
a photo, asked to change one, is refused before anything is paid with
`refusal: cannot_read_photos`.

## ports methods

| method | params | result |
|---|---|---|
| `ports.inspect` | `{port}` | `PortInspection` |
| `ports.suggest` | `{after}` | `PortSuggestion` |

## power methods

| method | params | result |
|---|---|---|
| `power.sleep` | `{}` | `Empty` |
| `power.wake` | `{}` | `Empty` |

## processes methods

| method | params | result |
|---|---|---|
| `processes.actions` | `in.IDParams` | `ProcessActionsResult` |
| `processes.follow` | `in.IDParams` | `Empty` |
| `processes.list` | `in.AgentParams` | `ProcessesResult` |
| `processes.log` | `in.ProcessLogAsk` | `ProcessLogResult` |
| `processes.log_target` | `in.IDParams` | `ProcessLogTargetResult` |
| `processes.output` | `{from_line, id}` | `LinesNextLineResult` |
| `processes.page` | `in.ProcessPageAsk` | `ProcessPageResult` |
| `processes.rerun` | `in.IDParams` | `ProcessResult` |
| `processes.stop` | `in.IDParams` | `Empty` |
| `processes.stop_all` | `in.ProcessStopAllAsk` | `ProcessStopAllResult` |
| `processes.unfollow` | `in.IDParams` | `Empty` |

## providers methods

| method | params | result |
|---|---|---|
| `providers.balance` | `in.ProviderBalanceParams` | `ProviderBalance` |
| `providers.list` | `{}` | `ProvidersResult` |
| `providers.sign_in` | `in.ProviderParams` | `URLResult` |
| `providers.sign_in_cancel` | `in.providerCancelParams` | `Empty` |
| `providers.sign_in_start` | `in.ProviderParams` | `ProviderSignInStart` |

## queue methods

| method | params | result |
|---|---|---|
| `queue.edit` | `in.queueAt` | `queueResult` |
| `queue.move` | `in.queueAt` | `queueResult` |
| `queue.remove` | `in.queueAt` | `queueResult` |

## quick methods

| method | params | result |
|---|---|---|
| `quick.promote` | `in.IDParams` | `taskResult` |
| `quick.undo` | `in.IDParams` | `Empty` |

## render methods

| method | params | result |
|---|---|---|
| `render.cancel` | `{agent, id}` | `RenderCancel` |
| `render.get` | `{agent, id}` | `RenderResult` |
| `render.list` | `{agent, cursor, limit}` | `RenderPage` |

## me methods

| method | params | result |
|---|---|---|
| `me.get` | `{}` | `Me` |

Under hello `me.get`, `me.get {}` answers `{handle?, via?}`: the GitHub login
(lowercase, no `@`) of the token this computer's profile reads GitHub with, the
same one the local factory uses, and how it was found (`gh`, `token` or `env`).
A Personal window names the person's own sources `@handle` with it. Both are
absent when no token resolves; a token GitHub will not confirm is an
`unreachable` error, never a guessed handle. An answer stands for a minute.

## roles methods

| method | params | result |
|---|---|---|
| `roles.list` | `{}` | `RolesResult` |
| `roles.update` | `{id, instructions?, model?, name?, effort?, posture?, folder?, budget_usd?, skills?}` | `{role}` |
| `roles.create` | `{name, instructions, model?, effort?, posture?, folder?, budget_usd?, skills?}` | `{role}` |
| `roles.from_chat` | `{chat}` | `RoleCreate` as an unsaved draft of the chat’s setup |
| `roles.catalog` | `{}` | `{roles}`; engine-owned crew templates |
| `roles.share` | `{connection, id}` | shared role with `id`, `by`, and `made_at` |
| `roles.shared` | `{connection}` | `{roles}`; the organization's shared roles |
| `roles.start` | `{id, connection?, ask}` | `{agent}`; `ask` is a Personal `agents.create` request with a first message or attachment |
| `roles.spend` | `{id}` | `RoleSpend` |
| `roles.build.estimate` | `{brief, model?}` | `{model, provider?, input_tokens, max_output_tokens, estimated_usd?, id?, expires_at?}` |
| `roles.build` | `{estimate, approve: true}` | `{draft: {name, instructions}, model, served_model?, usage}` |
| `roles.like_count` | `{chat}` | `{chat, count, model?, workspace?}` |

Under hello `roles.spend`, `roles.spend {id}` answers `{role, from, to, chats,
calls, tokens_in, tokens_out, cost_usd?, unpriced_records?, budget_usd?}`: this
calendar month (local days) of the chats `roles.start` made from the role on this
computer, from the spend ledger. The engine records each start, so chats started
before this existed are not counted. `cost_usd` is absent when no line carried a
price. `budget_usd` is the role's per-chat cap. Whether a chat hit its cap is not
recorded.

Under hello `tasks.thinking_tokens`, a `tasks.get` page carries
`thinking_tokens`. It is the total that the task's finished model calls
reported as thinking, read from the task's own record. It is absent when no
call reported any. Thinking text itself is still live-only (`turn.thinking`).

Under hello `tasks.timeline`, a `tasks.get` page carries `timeline: [{phase, at, round?,
rounds?, text?}]`, oldest first: every life the task moved into, kept on disk beside
its pulse so a page opened later still has it. `working` is its worker starting (and
coming back after a check or round), `sizing` the planner's read of whether to divide
it, `checking` the checker's look, `repairing` a repair round (`round` of `rounds`,
`text` the check's finding in a person's words). The rounds a board counts are the
`repairing` entries; "waiting for your call" is the task's own `your_call` state.
Absent for a task that kept none (older rows, plan-store rows).

Under hello `tasks.runs_on`, a task row (tasks.list, tasks.get, task events) carries
`runs_on: {name, here?}`: the computer that took the task elsewhere (its executor's
name), else the paired computer it was placed on, else this engine's own computer
(`here: true`, the name `devices` shows). Absent when unknown. The worker DID stays
in `worker` and is never shown.

Under hello `role_skills` a saved role carries `skills: string[]` (names from
`skills.catalog`, at most 32, matched case-insensitively and stored in the catalog's
spelling; an unknown name is refused). `roles.update {skills: []}` clears them. Roles
read them back on `roles.list`, and `roles.start` turns each on in the new chat (as
`skills.set {on: true}`) before its first message; a skill removed since is passed
over.

Hello word `roles.library` announces the saved role methods. A role's
optional `effort`, `posture`, `folder`, and positive `budget_usd` are
saved setup for future starts. An empty effort, posture or folder, or a
zero budget in an update clears that saved field. The built-in catalog
marks each template with `built_in: true` and omits a creation date.
Starting a role applies its saved dials before the first turn. Its cap
uses the ordinary conversation budget and keeps any tighter folder,
profile, or request limit. The daily cap also applies.

Sharing publishes a portable copy through authenticated
`GET /v1/library/roles` and `POST /v1/library/roles` on the organization's
server. It carries the name, instructions, model and portable dials.
The local folder and crew assignments stay private. Repeating an
identical share returns the existing shared role. Pass `connection`
to start a Personal chat using a shared role.

Under hello `roles.posture_block`, a role's saved `posture` may also be `deny`
(Block): `roles.create` and `roles.update` take it, and `roles.start` sets the new
chat to it before the first turn, so every call the rules do not name is refused.
`agents.set_approval_posture` and `agents.create` still refuse `deny`.

Hello word `roles.build` announces the drafting flow. Estimating does
not send a model request. The router estimate uses its highest published
endpoint rates, including scheduled rates. When pricing is unavailable there is no
approval ID. An estimate expires after five minutes and covers one
request at the stated route. Review the draft before saving it with
`roles.create`.

Hello word `roles.like_count` (with `roles.library`) announces `roles.like_count`,
the count behind "used N times like this" on a chat's "Save as a role" offer: the
person's own chats on this computer with the same `model` in the same folder
(`workspace`), the given chat included and archived chats counted. Chats an agent,
an app or the factory started, and organization chats, are not counted. A chat with
no model yet counts 0. An unknown chat is `not_found`. It reads the chat list only.

## rules methods

| method | params | result |
|---|---|---|
| `rules.list` | `{}` | `RulesResult` |
| `rules.remove` | `in.crewID` | `Empty` |

`rules.list` includes `answered_at` on a saved permission answer when the answer's
UTC timestamp was recorded. Older rules without that fact omit it.

## search methods

| method | params | result |
|---|---|---|
| `search.all` | `{limit_per_group, query, connection?, workstream?, include_library?, task_crew_doer?}` | `GroupsResult2` |

With hello feature `search.all.searched`, a local `search.all` group carries
`searched`: how many objects of its kind the search read through, counted from
the same lists it searched. The `agent` group counts the listed conversations,
`crew` the crews, `task` the indexed tasks. `message`, `job` and every
organization group leave it out, because their counts are not known exactly.
A desk can name what an empty search covered ("Searched 42 chats and 13
tasks"); the count survives the reply's byte budget.

With hello feature `search.all.alternatives`, a local `search.all` that found
nothing answers `alternatives: [{query, count, capped?}]`, at most two near
queries that a real search found something for: the query with one word left
out (shortest word first), then a word of five or more letters without its
last two. At most four extra searches run. `count` is the hits that search
found, at most `per_group` in each group; `capped` says a group was full.
Organization searches carry none.

A message hit carries its stored `role` and carries `tool_name` if supplied by
the source. The conversation index continues to rank visible prose. Other
result kinds omit both fields.

Hits may carry `matches: [{field, start, end, section_start?}]` for
case-insensitive query occurrences in their returned `title` or `excerpt`.
Conversation excerpts use exact FTS matches when their source supplies them.
The half-open offsets count UTF-16 code units in that field. In Markdown,
`section_start` points to the enclosing heading line within the same field.
Each field returns up to 50 ranges. Use the hit id to open the result.

Organization search, people lookups and reference cards query bounded
saved projections under one revalidated connection. In these projections
an unavailable saved repository grant or unavailable live-only detail is
omitted. An answer with `truncated: true` has reached a count or encoded-byte
limit. Search applies its byte budget to the entire encoded result. It can omit
match ranges, excerpts or lower-ranked hits to fit the frame. Work title searches
and named mention recipients are filtered before their server limits are applied.
Exact title matches precede prefixes and substrings. A person hit omits
`open_asks` if the visible work projection is partial.

An exact person handle precedes display-name matches throughout ranking. Person cards look up
the handle directly. The saved Work projection selects matching owners, doers
and visible open Asks before applying its cap. The existing
`org.people.search` and `org.people.ask_summary` methods probe the passive
route and use the legacy Factory reads on an explicit missing-route receipt.
The request keeps the same captured credential across either path.
For a directly attached tokenless Factory, a fresh solo-mode confirmation
lets `org.people.search` return an empty directory. Its anonymous probe
uses only the reported mode. The Ask summary can include up to 50 eligible
Asks from the same task within the reply budget.


With the `search.org` feature, supplying a `connection` searches only that
organization's visible work. Results include `task`, `workstream` and `person`
groups. An optional `workstream` limits the matching work and related Asks.
A task hit carries `workstream` to identify its owning project. The person
group uses the same caller authority and directory as `org.people.search`. A person hit has their directory handle as `id` and
`open_asks`, the number of their open Asks addressed to the caller in scope.
When a connection is supplied, each returned hit also has a one-based
`rank` across groups. Exact titles or person handles rank first, then
prefix matches, then substrings, then remaining hits. People lead at equal
relevance, and remaining ties preserve the existing engine result order.

With an organization connection, `include_library: true` adds a
`library_page` group with offsets against the page's stored title and full
`body`. Read the body via `factory.org_library_page` with the hit id.
The organization host serves this read at
`GET /v1/library/search?query=…&limit=…&workstream=…` under the Library's
existing access rules and omits any private provenance the caller cannot see.

With hello feature `search.jobs`, `search.all` includes a `job` group alongside
`agent`, `crew`, `task` and `message`, including empty groups (`hits: []`).
Each job hit has `{kind: "job", id: "<factory>#<document_id>", title,
factory, document_id, repo?, number?, state?}`. `factory` is the connection id;
`document_id` is the queue job's document id; `number` is its issue or PR number
when known. The state is the factory's wire state. `agent` is absent. Older
clients must ignore unknown groups; existing hit kinds retain their JSON shape.

Search ignores case and matches words in titles, then queue request text
(`ask.text`, when carried), then repository names. Numbers match `12`, `#12`,
`repo#12` or `owner/repo#12`. Title and number matches precede request text,
which precedes repository-only matches; newest creation time wins within each
rank, with stable id breaking ties. `limit_per_group` bounds jobs across all
factories (default 8, allowed 1–50).

All connected factory queues are read concurrently under one 1.5-second total
job-search deadline, using the caller's existing authority and visibility.
Search never starts or resumes a local factory. A failed or timed-out factory
adds no hits and no error. Dismissed and dropped jobs are excluded; other closed
jobs are included only for the week they closed, and only with a known close
time. `search.all` retains its existing `bad_params` error for an empty query.


## services methods

| method | params | result |
|---|---|---|
| `services.get` | `in.IDParams` | `ProcessResult` |
| `services.list` | `{agent}` | `ProcessesResult` |
| `services.output` | `{from_line, id, max_lines}` | `OutputPage` |
| `services.policy` | `{id, policy}` | `ProcessResult` |
| `services.remove` | `in.IDParams` | `Empty` |
| `services.restart` | `in.IDParams` | `ProcessResult` |
| `services.start` | `in.IDParams` | `ProcessResult` |
| `services.stop` | `in.IDParams` | `ProcessResult` |
| `services.stop_all` | `{}` | `StopAllResult` |
| `services.tail` | `{id, lines}` | `OutputPage` |

## session methods

| method | params | result |
|---|---|---|
| `session.act` | `in.ActionAsk` | `ActionReceipt` |
| `session.action.get` | `in.ActionGetParams` | `ActionReceipt` |
| `session.actions` | `in.ActionsParams` | `ActionCapabilities` |

## settings methods

| method | params | result |
|---|---|---|
| `settings.crew.get` | `{}` | `CrewPolicy` |
| `settings.crew.set` | `in.CrewPolicyPatch` | `CrewPolicy` |
| `settings.get` | `{}` | `SettingsResult` |
| `settings.models.get` | `{}` | `TaskModelsResult` |
| `settings.models.list` | `in.TaskModelsListParams` | `TaskModelsPage` |
| `settings.models.set` | `in.TaskModelsPatchWire` | `TaskModelsResult` |
| `settings.set` | `in.SettingsPatchWire` | `SettingsResult` |

An engine whose hello carries `settings.memory` includes `memory` in Settings
(`settings.get`, `settings.set`, and `settings.changed`):
`{enabled: bool, source: "default"|"saved", cost_note: string}`. No saved choice
means off with source `default`. A saved word (`on`/`off`) or boolean is respected.
`settings.set` takes optional `memory_enabled: bool`; any non-boolean, including
null, is `bad_params`. Its reply and `settings.changed` carry the updated Settings.
The switch applies live at the next memory step. Off prevents automatic learning
calls; saved knowledge and explicit keeps remain available. Calls already in
flight finish and are billed. Terminal Build saves an explicit on.
`cost_note` is the shared `config.MemoryCostNote` disclosure, including the example
of one small DeepSeek V4.1 Flash job at 39% ($0.0124 of $0.0315).

An engine whose hello carries `settings.remote_control` includes
`remote_control: bool` in Settings (`settings.get`, `settings.set`, and
`settings.changed`), always, off as `false`, and `remote_control_pinned_by:
string` only when an environment variable fixes the value, which makes the
switch read only. It is the row the terminal's Settings > Devices tab writes, in
the engine's own profile. `settings.set` takes optional `remote_control: bool`;
any non-boolean, including null, is `bad_params`, and so is the field sent to an
engine without the feature (`settings has no field remote_control`), so a window
draws the switch only when the word is in the hello. A write the environment
pins is refused whole, before any other field of the patch lands, as
`bad_params` with `Remote control is set by CODEAF_REMOTE_CONTROL`. ON applies
to chats opened afterwards: the holder door starts with the next chat the
desktop opens, and chats already open stay as they were. `chats.live` and
`devices.permit` are announced in the hello, which is read once when the engine
starts, so they appear only after the engine restarts; a window that finds the
switch and `devices.permit` disagreeing says so and offers the restart. OFF
applies at once: the door stops handing chats out and every view another
computer has of a chat this desktop holds is ended (that computer reads it as the
chat closing); the desktop's own chats go on and keep what was said.

An engine whose hello carries `settings.afi_mail_triage` always includes
`afi_mail_triage: bool` in Settings (`settings.get`, `settings.set`, and
`settings.changed`). `afi_mail_triage_pinned_by: string` identifies the
environment pin when set. A valid `CODEAF_AFI_BRAIN` value (`1`, `on`, `true`,
`yes` or `0`, `off`, `false`, `no`) wins over the profile's saved choice, which
defaults to `false`. `settings.set` accepts optional `afi_mail_triage: bool`.
A non-boolean, including null, is `bad_params`. An engine without the feature
refuses the field with `settings has no field afi_mail_triage`. A pinned write
refuses the whole patch with `bad_params` and
`Afi mail triage is set by CODEAF_AFI_BRAIN`.

Enabling the switch starts live polling in the running engine. If Google is
disconnected, polling checks again on subsequent ticks. Disabling cancels
live polling immediately and keeps saved threads and memory. Shadow mode uses
the same switch. Replay uses its fixture independently of the saved switch.

With hello `settings.you`, `settings.get` carries `you: {name, source}`, the
person this engine runs for: the computer account's full name
(`source: "account_name"`), else its login (`source: "login"`). It is absent
when the account names nobody. It is read only; a personal-mode window uses
it for "Hi <name>" without a sign-in.

In `settings.models.get`, a task role can carry `eligible_price_range` with
`min` and `max`, each `{in_per_m, out_per_m}` in USD per million tokens.
The extrema are independent for input and output, across eligible, priced
provider routes for that role. `checked_results` is `{passed, sample}` for a
role with a readable checked-result history. The ledger currently attributes
checked work to the worker. Undone and unchecked work stay out of the sample.

An engine whose hello carries the feature `settings.models.auxiliary` adds a
fourth role to the task models: `roles.auxiliary` in `settings.models.get` (and
in `settings.changed`'s `task_models`) is `{pin, warning, eligible_count}` like
the other three, and `settings.models.set` takes `pins.auxiliary` as
`{id, provider?}` or `null`. It is the model the small jobs beside a
conversation run on: titles, route questions, captions and fold-ups. It is not
a task role and Auto never picks it; a `null` pin gives back the build's own
small-work model. A pin is checked as the other pins are: a model the provider
serves, and one the allowed models admit. An engine without the feature leaves
`roles.auxiliary` out and refuses `pins.auxiliary` as an unknown role.

An engine whose hello carries the feature `settings.models.insight` adds the page
AI's roles: `insight` and its overrides `insight_notes` (repository notes),
`insight_ask` (questions about a repository), `insight_themes` (backlog themes),
`insight_pipeline` (Build with AI on a pipeline), `insight_views` (a factory's
topic views), `insight_factory_read` (the read of what arrived in a factory) and
`insight_factory_scout` (a closer look at it). Each is a row under `roles` in
`settings.models.get` (and `settings.changed`),
`{pin, warning, eligible_count, default?, follows?, label}`, and
`settings.models.set` takes the same keys in `pins` as `{id, provider?}` or
`null`. `label` is the row's name in the person's words (`Page AI`, `Repo notes`,
`Repo ask`, `Repo themes`, `Build with AI`, `Topic views`, `Factory read`,
`Factory scout`), so a client can draw a role it does not know yet. They are
errand roles (`agents.errand` `role`), not task roles. The ladder is the role's
own pin, then the `insight` pin, then a small-work row the person wrote, then
the model the person chose. Since 2026-11-16 the engine has no default model for
`insight` (background seats follow the chosen model), so `default` is always
absent; the key stays in the shape for older clients. `follows: "insight"`
marks each override. Pins are stored in the `models.roles` row beside the other
role pins and checked as the other pins are.

`settings.models.set` also takes `pins.afi` as `{id, provider?}` or `null`: Afi's
brain, an errand role Auto never picks, stored in the same `models.roles` row.
It is checked as the other pins are and, beyond them, refused when the model
has no published price on that provider. `settings.models.get` carries no row
for it; `afi.brain.status` names the model it resolves to.

## setup methods

| method | params | result |
|---|---|---|
| `setup.get` | `{}` | `setupResult` |
| `setup.set` | `in.Setup` | `setupResult` |

## shutdown methods

| method | params | result |
|---|---|---|
| `shutdown` | `{}` | `{}` |

## skills methods

| method | params | result |
|---|---|---|
| `skills.list` | `in.SkillsParams` | `Row`[] |
| `skills.set` | `in.SkillSetParams` | `SkillState` |
| `skills.catalog` | `{}` | `[{name, description, source, plugin?, warning?}]`; user-scope installed skills |
| `skills.create` | `{name, description, markdown}` | `{name, description, source}`; creates a Personal `SKILL.md` |
| `skills.draft.estimate` | `{chat?, brief?, model?}` | `RoleBuildEstimate` for drafting a skill |
| `skills.draft` | `{estimate, approve}` | `SkillDraftResult` with the unsaved skill and usage |
| `skills.personal_scope_set` | `{name, new_chats, scripts}` | `SkillCatalogRow` with the saved defaults |

Hello word `skills.catalog` announces the Personal catalog and create
methods. No chat is needed. The catalog uses the existing user-scope
skill discovery order, including installed plugins and harness skills
that are present on disk. Creation writes the supplied Markdown as the
body beneath generated frontmatter. It refuses an existing Personal
folder of the same name. Attachment still uses `skills.set` in a chat.

## slash methods

| method | params | result |
|---|---|---|
| `slash.catalog` | `{}` | `SlashCatalogResult` |


## One engine on a home

`codeaf app` holds an OS lock on its home until it exits. A second `codeaf app` on that home waits before `hello`, starting no recovery, Factory work or clock, and starts as soon as the first ends. If the first is still there when the wait runs out, it exits with status 1 and its stderr says `another codeaf app is still closing this home`. A crash releases the lock. No method or feature changes.

If `codeaf phone serve` holds that home, `codeaf app` exits immediately with status 1 before `hello` and says `codeaf phone serve is running on this computer; stop it, then open the app again.` on stderr.

## spend methods

| method | params | result |
|---|---|---|
| `spend.calls.export` | `in.SpendCallsExportParams` | `SpendCallsExportResult` |
| `spend.export` | `{from, to}` | `PathResult` |
| `spend.ledger` | `in.SpendLedgerParams` | `SpendLedgerResult` |
| `spend.ledger.export` | `in.SpendLedgerExportParams` | `SpendLedgerExportResult` |
| `spend.report` | `in.SpendReportParams` | `SpendReportResult` |
| `spend.today` | `{}` | `SpendResult` |

`spend.report` cells may carry `library_activity`: `learning`, `answers`, or
`unspecified` for historical memory calls whose activity was not recorded.
Non-Library calls omit it. These cells are parts of the existing totals, never
additional charges. The report retains the same date, model and owner filters,
recorded model names, and unknown-price semantics. Older clients can ignore
this optional field; older engines provide no Library breakdown.

With hello `spend.report.provider`, each ledger line written by this engine
records `provider`, the account road that answered the call (its source id,
else its address's host, e.g. `openrouter.ai`), stamped by the transport per
attempt whether or not a billing kind was stated. `spend.report` cells are
then split by `provider` and carry it; lines written before, and mirrored or
remote rows that did not carry it, have none and their cells omit it.
`not_recorded` no longer lists `provider`. A provider card's month-to-date is
the sum of its cells' `cost_usd` over `from` = the 1st of this month to today.


## sync methods

| method | params | result |
|---|---|---|
| `sync.acknowledge` | `in.IDParams` | `Empty` |
| `sync.get` | `{}` | `SyncResult` |

When `sync.storage.live_transfer` is true, the paired computers can move a chat
by blind pass-through while both are running, with sync storage still off.
The field is optional and does not indicate that provider keys can sync.

## tasks methods

| method | params | result |
|---|---|---|
| `tasks.brief` | `{id, text}` | `Empty` |
| `tasks.decide` | `{id, text, verdict}` | `Empty` |
| `tasks.decline` | `in.IDParams` | `Empty` |
| `tasks.dismiss` | `in.IDParams` | `Empty` |
| `tasks.entries` | `{before, id, limit}` | `EntriesMoreResult` |
| `tasks.get` | `in.IDParams` | `PageResult` |
| `tasks.hold` | `in.IDParams` | `Empty` |
| `tasks.list` | `in.AgentParams` | `TasksResult` |
| `tasks.model` | `{id, model, state, version}` | `Empty` |
| `tasks.note` | `{client_id, id, text}` | `TaskNoteResult` |
| `tasks.pause` | `in.IDParams` | `Empty` |
| `tasks.program_actions` | `in.ProgramActionsParams` | `ProgramActionsResult` |
| `tasks.program_report` | `in.ProgramReportParams` | `ProgramReportResult` |
| `tasks.restore` | `in.IDParams` | `Empty` |
| `tasks.resume` | `in.IDParams` | `Empty` |
| `tasks.retry` | `in.IDParams` | `Empty` |
| `tasks.routing.act` | `in.TaskRoutingActWire` | `TaskRoutingActResult` |
| `tasks.rerun_part_estimate` | `in.TaskPartRetryParams` | `TaskPartRetryResult` |
| `tasks.rerun_part` | `in.TaskPartRetryParams` | `TaskPartRetryResult` |
| `tasks.routing.get` | `{changes, id}` | `TaskRoutingResult` |
| `tasks.routing.options` | `in.IDParams` | `TaskRoutingOptionsResult` |
| `tasks.since` | `{after, id}` | `Since` |
| `tasks.start` | `in.IDParams` | `Empty` |
| `tasks.stop` | `in.IDParams` | `Empty` |
| `tasks.typing` | `in.IDParams` | `Empty` |

## tools methods

| method | params | result |
|---|---|---|
| `tools.follow` | `in.toolCallParams` | `Empty` |
| `tools.output` | `in.toolCallParams` | `LinesNextLineTotalResult` |
| `tools.unfollow` | `in.toolCallParams` | `Empty` |

## work methods

| method | params | result |
|---|---|---|
| `work.graph` | `in.GraphRequest` | `GraphResult` |

## Transcript message totals (`agents.entries.totals`)

An engine whose hello carries `agents.entries.totals` sends
`messages {user, answer}` on every `agents.entries` page it reads from a
conversation's own journal on this computer. The totals count the whole
transcript, not the page, so the newest page of `limit: 1` is enough to draw
how many messages a conversation holds. `user` counts every message the person
sent, queued ones included; `answer` counts every final answer the agent gave.
An interim update between tool calls, a tool row, a notice and a summary are
not messages. A page read from another computer's saved head, a hosted chat or
a live view has no `messages`, because this engine does not hold that whole
transcript; a client shows no count rather than zero.

## Transcript entry author (`agents.entry_author`)

An engine whose hello carries `agents.entry_author` sends `author` on the
entries it reads from a conversation's transcript (`agents.entries` and
`entry.added`):

- `person`: a person's message;
- `engine`: codeaf's own words. These are a factory step's opening
  instructions (the step conversation's first message), a `[carry on]` nudge
  in the person's seat (such as a step's reminder to call `stage_result`), the
  factory runner's progress lines, and the session's quiet notes and
  compaction summaries;
- `agent`: the model's answers, updates and tool calls, and a crew's delivery.

A user entry the engine wrote keeps kind `user`, because it is what the model
reads in the person's seat; `author` says it is not the person's, so a client
folds it without reading its words. Absent on entries built outside the
transcript and from an older engine.

`agents.suggest_reply` never offers a draft addressed to the model. A draft
that names a tool of the conversation's belt (an underscored name such as
`stage_result`) or opens with `[carry on]` is dropped where drafts are made,
and the reply is empty.

## Answer thinking time (`agents.entry_thinking_ms`)

An engine whose hello carries `agents.entry_thinking_ms` sends `thinking_ms`
on an agent's `answer` and `update` entries, both live (`entry.added`) and read
back (`agents.entries`). It is how long the agent thought before that message,
in milliseconds, which a client can show as "Thinking · 14s".

The engine times the model's streamed reasoning. Live, the time runs from the
first reasoning delta to the moment the words or a tool call begin; the same
figure is the `seconds` of `turn.thinking_done`. Read back, the time runs from
the first reasoning delta to the last, as it is kept on the message's journal
line. An attempt that is retried starts the time over.

`thinking_ms` is absent when the model did not stream reasoning, on other entry
kinds, on a message whose only content was tool calls, and on messages recorded
before the engine kept it.

## Events

| event | data |
|---|---|
| `agent.changed` | `AgentChanged` |
| `ask.closed` | `AskClosed` |
| `ask.opened` | `AskOpened` |
| `chat.changed` | `ChatChanged` |
| `chat.removed` | `ChatRemoved` |
| `pair.changed` | `PairResult` |
| `collection.changed` | `CollectionChanged` |
| `inbox_marks.changed` | `InboxMarksChanged` |
| `compaction.ended` | `CompactionEnded` |
| `credentials.changed` | `Empty` |
| `crew.changed` | `CrewChanged` |
| `crew.item` | `CrewItemEvent` |
| `crew.log` | `CrewLogEvent` |
| `crew.proposal.delta` | `CrewProposalDelta` |
| `crew.removed` | `CrewRemoved` |
| `decision.changed` | `DecisionEvent` |
| `decision.opened` | `DecisionEvent` |
| `deliverable.changed` | `DeliverableChanged` |
| `devices.changed` | `DevicesResult` |
| `entry.added` | `EntryAdded` |
| `factory.foreman_changed` | `FactoryForemanChanged` |
| `factory.jobs_changed` | `FactoryJobsChanged` |
| `factory.org_changed` | `FactoryOrgChanged` |
| `factory.org_presence` | `FactoryOrgPresence` |
| `factory.org_workstream_agent` | `FactoryOrgWorkstreamAgent` |
| `factory.org_workstream_task_work` | `FactoryOrgTaskWork` |
| `factory.org_doc_awareness` | `FactoryOrgDocAwareness` |
| `factory.org_doc_closed` | `FactoryOrgDocClosed` |
| `factory.org_doc_update` | `FactoryOrgDocUpdate` |
| `factory.sessions_changed` | `Empty` |
| `factory.event` | `FactoryEvent` |
| `hello` | `Hello` |
| `inbox.added` | `InboxAddedEvent` |
| `inbox.counts` | `InboxCounts` |
| `inbox.resolved` | `InboxResolvedEvent` |
| `log` | `Log` |
| `media.changed` | `MediaSourceChanged` |
| `member.changed` | `MemberChanged` |
| `models.changed` | `Empty` |
| `note.changed` | `NoteChanged` |
| `order.asking` | `OrderFired` |
| `order.changed` | `OrderChanged` |
| `order.fired` | `OrderFired` |
| `order.missed` | `OrderChanged` |
| `order.removed` | `OrderRemoved` |
| `process.changed` | `ProcessChanged` |
| `process.output` | `ProcessOutput` |
| `provider.changed` | `ProviderChanged` |
| `queue.changed` | `QueueChanged` |
| `quick.changed` | `QuickChangedEvent` |
| `render.changed` | `RenderChanged` |
| `settings.changed` | `SettingsChanged` |
| `skills.changed` | `SkillsChanged` |
| `spend.changed` | `SpendChanged` |
| `sync.changed` | `SyncChanged` |
| `task.changed` | `TaskChanged` |
| `tool.output` | `ToolOutputEvent` |
| `turn.delta` | `TurnDelta` |
| `turn.done` | `TurnDone` |
| `turn.long` | `TurnLong` |
| `turn.retrying` | `TurnRetrying` |
| `turn.started` | `TurnStarted` |
| `turn.thinking` | `TurnThinking` |
| `turn.thinking_done` | `TurnThinkingDone` |
| `turn.tool` | `TurnTool` |

`turn.tool` optionally carries `spent_usd`, the conversation's live spend when
the step was said (the same meter as `agents.budget.get`'s `engine.spent_usd`,
which can be ahead of the saved `Agent.spent_usd`); zero or unknown readings and
history rows omit it, and absence means the engine did not say.

`turn.tool` carries `label`, the step in a person's words in the tense of
`phase` and `ok`: while the call runs (`phase: "begin"`) it is the running
words ("Checking Gmail", "Drafting an automation"); once it ended with `ok:
true` the past ("Checked Gmail"); once it ended otherwise the failure
("Couldn't check Gmail"). A connector's own tool is said by the connector's
display name ("Checked Notion"), and a tool with no words of its own is said
generically ("Working on a step", "Finished a step", "A step didn't finish"),
never by its id. Draw `label` as the step's line instead of naming the tool;
absence means an engine that does not say it.

Hello feature `turn_tool_meaning` says `turn.tool` rows, and saved tool
entries from `agents.entries`, carry the step's meaning beside `label`. Every
part is read from the call's own tool, arguments and answer by fixed engine
rules (`internal/session/stepmeaning.go`), never by a model, and each is
omitted when those rules cannot read it:

- `source` `{kind, id?, name?}`: the person's thing the step looks at or acts
  in, drawn as a chip. `kind` is `connector`, `project`, `task`, `file`,
  `chat`, `person` (name `@handle`) or `automation`. A connector's `id` is the
  account's `plugins.*` id (`google`, `notion`), its `name` the one a person
  knows ("Gmail").
- `found`: on an end row that went well, a short plain line of what a looking
  step found, from the tool's own count line or list length: `2 messages
  match "venue"`, `No tasks`, `3 matches`.
- `effect` `{kind, words, target?, undo?, undo_rev?, approval?}`: what the
  step does for the person; `kind` is `send`, `create`, `change` or `delete`,
  and `words` says it in one plain line in the step's tense ("Creating a task:
  Book the venue", "Sent an email to venue@example.com"). On a begin row it is
  what the step will do (target from its arguments); on an end row that went
  well, what it did (target from its answer, with the made thing's id).
  `undo` is the id of the object the step made and `undo_rev` its revision:
  take it back with `afi.turn.undo` `{ws, chat, turn, objects: [{id: undo,
  rev: undo_rev}]}` for the turn the step ran in (Afi's tasks, files, projects
  and automations); `afi.turn.effects` says whether that undo is still open.
  `approval: true` says the person was asked first. A failed step carries no
  `effect`: it did nothing. Every tool with step words declares its effect
  kind (`none` included) in one table, held by a law test.
- `failure` `{reason, fix?}`: on a failed end row, `reason` is
  `not_connected`, `no_access`, `not_found`, `timed_out` or `other`; `fix`
  `{action: "connect", connector, label}` is offered for `not_connected` when
  the connector is known ("Notion isn't connected — answering without it ·
  Connect Notion"; `plugins.describe` says how to connect it).
- `intent`: the turn's action restated in one line from the
  arguments of the turn's first step that acts for the person ("Send an
  email to venue@example.com: Dates", "Set up a reminder: Call the venue,
  tomorrow at 9"), on every row of that step, and on that step's saved
  entry. Absent on a turn that only looks. A client draws it once at the head
  of the turn.

An organization's own Afi says the same: its conversation's `step` lines
(`factory.org_workstream_agent` entries, live events and saved pages, and
the organization set-up chat) carry `source`, `found`, `effect`, `failure`
and `intent` beside `text`, read by the same rules on the server from each
call's tool, arguments and answer. The server lists `turn_tool_meaning` in
its `/v1/features`, so a client checks it per connection. A creation's
`effect.undo` and `undo_rev` go to `afi.turn.undo {ws, chat, turn}` with the
line's own `turn` and the conversation's `chat`. A task's run keeps its own
log and carries none yet.

Hello feature `turn.usage` advertises optional `turn.done.usage`, with
`input_tokens`, `output_tokens` and `cost_usd`. The figures sum the usage
reported by completed stretches of that live turn. A figure with no reading
is absent. The receipt is an event and has no transcript replay guarantee.
Hello feature `turn.caveat` advertises optional `caveat: {kind: "partial_result",
entry}` on `turn.done` and on the associated error or stop transcript receipt.
The entry id names the retained answer from that unsuccessful turn.
Hello feature `turns.client_id` advertises optional `client_id` on `turn.done`:
the `client_id` of the message that started the turn, on every ending (done,
failed, stopped, refused by the day cap or stopped before it started), absent
when that message carried none. A client that hands one conversation one piece
of work under its own id settles that work by this id when the turn ends.
Hello feature `tasks.waiting` advertises optional `waiting` on a task in
`tasks.list`, `tasks.get` and `task.changed`: why a task that has not ended is
held before it starts, as a person reads it, naming the setting that moves the
hold when there is one (`task.max_load`, `task.min_free_mb`). It is absent when
nothing holds the task and once the task has ended.
Hello feature `tasks.retried_as` advertises optional `retried_as` on a task in
`tasks.list`, `tasks.get` and `task.changed`: the id of the task that took this
one's work on when the person retried it. Retry on a handed-over run that failed
or stopped starts the same instructions as a new task; the old task keeps its
ending, names the new one here, and is no longer `retryable`. `retryable` and
`retried_as` agree on all three methods.

## Slash catalogue commands and forms

`slash.catalog` lists the shared terminal vocabulary; the table is 54 commands, 93 rows, 31 aliases.
Each canonical command occurs once on the wire with all its forms and aliases.
These rows describe terminal commands; listing a command does not execute it.
Installed programs can add rows with `source: "program"`; shared rows have
`source: "table"`. The reply supplies limits, host availability and any skipped
programs. A client uses the available engine methods for its own actions.

| command | aliases | forms |
|---|---|---|
| `/always` | none | `/always`; `/always <text>` |
| `/atlas` | none | `/atlas <map>` |
| `/attach` | `/upload` | `/attach`; `/attach <path>` |
| `/automations` | none | `/automations`; `/automations add <title> …` |
| `/autonomy` | none | `/autonomy`; `/autonomy <kind> <ask\|recommend DURATION\|decide>` |
| `/budget` | `/limits` | `/budget`; `/budget <amount>`; `/budget <row> <amount>` |
| `/cache` | none | `/cache`; `/cache clean`; `/cache clean now` |
| `/compact` | none | `/compact` |
| `/connect` | `/connections` | `/connect` |
| `/copy` | none | `/copy` |
| `/cost` | `/usage`, `/tokens` | `/cost` |
| `/crew` | none | `/crew`; `/crew pin <seat> <model[@provider]>`; `/crew unpin <seat\|all>`; `/crew models <rule>`; `/crew cap <dollars\|off>`; `/crew cap task <dollars>` |
| `/debug` | none | `/debug` |
| `/delete` | none | `/delete` |
| `/devices` | none | `/devices` |
| `/dismiss` | none | `/dismiss`; `/dismiss undo` |
| `/drafts` | none | `/drafts` |
| `/effort` | `/think`, `/thinking` | `/effort`; `/effort <rung>` |
| `/export` | `/save` | `/export`; `/export <path>` |
| `/files` | none | `/files`; `/files <path>` |
| `/folder` | `/place`, `/dir` | `/folder`; `/folder <path>` |
| `/harness` | `/harnesses` | `/harness` |
| `/help` | `/?` | `/help` |
| `/helpers` | none | `/helpers`; `/helpers <what to ask the manager>` |
| `/history` | none | `/history` |
| `/home` | none | `/home` |
| `/land` | none | `/land`; `/land now`; `/land <folder>` |
| `/manual` | none | `/manual`; `/manual <question>` |
| `/memories` | none | `/memories`; `/memories <words>` |
| `/memory` | none | `/memory`; `/memory <words>` |
| `/model` | none | `/model`; `/model <slug>` |
| `/new` | `/clear`, `/clean`, `/reset` | `/new` |
| `/pair` | `/sync`, `/link`, `/laptop` | `/pair`; `/pair <code>`; `/pair <link>`; `/pair <code> --replace` |
| `/permissions` | `/perms` | `/permissions` |
| `/processes` | none | `/processes` |
| `/project` | none | `/project`; `/project <path>` |
| `/quit` | `/exit`, `/q` | `/quit` |
| `/redo` | none | `/redo`; `/redo stronger` |
| `/remember` | none | `/remember <text>` |
| `/resume` | `/sessions` | `/resume` |
| `/rewind` | `/undo`, `/back` | `/rewind` |
| `/select` | none | `/select` |
| `/settings` | `/set`, `/config` | `/settings` |
| `/setup` | none | `/setup`; `/setup now` |
| `/skill` | `/skills` | `/skill` |
| `/spend` | none | `/spend` |
| `/status` | `/info`, `/context` | `/status`; `/status --json` |
| `/stop` | none | `/stop` |
| `/subharness` | `/sub` | `/subharness`; `/subharness <name>` |
| `/task` | none | `/task`; `/task <brief>`; `/task solo <brief>`; `/task --best <brief>`; `/task --cheap <brief>` |
| `/teams` | none | `/teams` |
| `/update` | `/upgrade` | `/update`; `/update <channel or tag>` |
| `/wall` | none | `/wall` |
| `/workspace` | none | `/workspace`; `/workspace <path>` |

## Relay, pairing and cross-computer chats

`devices.pair` advertises all four pairing modes: `offer_code`, `use_code`,
`request_link` and `approve_link`. It is absent when the native engine is
unavailable. `pair.start` starts one operation; a concurrent start is `busy`.
Questions carry engine text and explicit options; copy their ids to
`pair.answer`. `pair.cancel` waits for cleanup. `pair.get` without an id returns
this process's current or last finished operation. Every snapshot has a lines
array, including when empty. Final states emit exactly once. Joining with live
work is `busy`. A join refuses what this computer already holds, and changes
nothing: chats that already sync with other computers, or chats of its own. It
refuses before the other computer is asked whenever this computer's directory
says so, and otherwise after the approval; either way the failure's `error.code`
is `cannot_join`, because a new code or link would end the same way. The engine
no longer asks `replace_own_chats` (the kind stays for older engines). The
computer that showed the code finishes `done` only once the joining computer
says it kept what it was sent; without that word it fails, with a message that
names the other computer, including when the person cancels after answering yes. While `offer_code` shows a code, a computer that has
never paired keeps Sync and Devices in mode `quiet`: they turn `on` only when a
person answers yes and its identity is sent, and stay `on` after that even if
the pairing then fails (both are emitted again before that failure). A code that
is cancelled, runs out, is answered no or is used up by a wrong code leaves them
`quiet`. A join that changes this computer's shared keys finishes with
`restart:true`: restart the engine before sending work. Device and sync
snapshots precede done.

`sync.relay` advertises `Sync.relay`: resolved URL, source (`environment`,
`paired`, `default`, `none`) and `off`. The source follows CODEAF_SYNC_URL, the
saved pairing URL, then the hosted default. Off omits the URL.

`Sync.unshared` counts this computer's chats that the other computers cannot
list yet, because no directory record names them: `{total, waiting, failing,
kept_here}`, where `total` is the sum of the rest. `waiting` chats are queued,
uploading, or older chats still to be copied; `failing` chats failed their last
upload and are retried; `kept_here` are older chats a rule keeps local: last
used over 30 days ago, which opening on this computer shares, or working in the
home folder, which stays on this computer. It is present only in mode `on`,
after the first count, and a change emits `sync.changed`. One process per home
publishes existing chats (the engine or a terminal, whichever holds the home's
sharing lock); it counts and writes its count beside the lock, and the other
process reports that count. The count describes this computer only; other
computers' backlogs are not on the wire.

`chats.take` advertises inventory, events and conditional continuation even
when sync is off or unavailable; in those modes `chats.list` returns `[]`.
Never-paired homes also return `[]` without contacting a relay. The first
inventory read starts one shared Sync.Follow subscription; later version
changes reread and diff rows. Presence changes update cached online facts
without a directory read. While live transfer is active, the follower also
refreshes cached titles from paired holders over the encrypted files door.
The titles are never added to directory records. Kept branches are
outside this v1 inventory. Rows read from this computer's own cells carry crew facts
behind `chats.crew` (below); relay rows carry no crew membership, so the local
Agent keeps its existing crews.

`chats.list` returns a fresh inventory without emitting `chat.changed` or
`chat.removed`. The follower compares with its last emitted rows, including
when a list has already read a newer version. Identical content at the same
version is never emitted again; changed presence can update that version.
An unset presence reading omits `online`, rather than implying `false`.
The `off` status describes an expired chat hold, independently of computer
presence. Only a known `online:false` permits an offline sentence.
`saved_at`, when known, is the sealed head's turn time. The directory stores
that fact separately from its `durable_at` publication clock; older records
without a known turn time omit it. The desktop formats it locally. The
`takeover_line` contains only holder or pending-work facts, with no date or age.
Directory clients send the optional turn time only after the relay advertises
`Codeaf-Saved-Turn-Times: 1`; older relays keep the compatible publication wire
and rows omit the unknown time. Existing records are not backfilled by startup.

`local_agent` is the app's saved/open folder id, resolved independently from
`cell`. Remote-only chats have no local agent. Cell locations include the
observed computer, fence and optional saved `head` in opaque `seen`, plus `can_take` and the engine's
`takeover_line` when known. `taking` is true while `agents.take` runs for that
chat, including while it waits behind another take, so a row that says the chat
is here can still say it; a followed inventory emits the row again when the take
starts and when it ends without moving the chat. Once a take has acquired the
chat, rows that still show it elsewhere keep `taking:true` until a row says the
chat is here or a later take holds it, even when opening the moved chat fails.
`chats.preview` in `hello` advertises a read of the selected saved conversation.
The optional row field `can_preview` says a saved head appears readable. The
result contains short text excerpts, with either field omitted when empty.
The read uses store frames or the holder’s encrypted files door. It takes no
lease and installs no local copy of the chat or its workspace.

A client that stopped waiting for a take reads `taking:false`
on a chat still elsewhere as a take that did not move it.

`chats.move` advertises move progress, outcomes and `agents.take_cancel`.
Moves run one at a time. While `agents.take` runs, its row carries
`move:{state, step, done, total}`: `state` is `queued` while it waits behind
another move, then `moving`; `step` is `preparing`, `copying` (bytes are
arriving) or `opening` (the chat is acquired and is being put in place);
`done` is the bytes copied here so far and `total` the bytes the chat's record
says a copy takes, absent when unknown, when this computer already holds most
of the chat, or once more than that has arrived. A running move emits its row
at most four times a second. A move that waits 2 minutes on the relay with
nothing coming through stops; local work between requests does not count.
When a move ends without moving the chat, the row that clears `taking` carries
`move_ended:{outcome, line, detail}` (`stopped`, `failed` or `cancelled`), and
every later row keeps it until the chat is here or another move of it starts,
so a client that stopped waiting always learns how the move ended. `line` is
the person's sentence (also `agents.take`'s error message) and `detail` the
error text for "Copy details". `agents.take_cancel {cell}` cancels a running or
queued move of that chat and answers `cancelled:false` when there was none; the
cancelled `agents.take` answers `engine` with the cancelled sentence. A lease
the move had already acquired is handed back. A second `agents.take` of a chat
already moving answers `busy` ("This chat is already moving to this
computer."); the first keeps its Cancel and its outcome.

`sharing:{pending, sent, total}` is on a row whose holder (another computer)
has `pending` sealed turns it has not finished sharing; a move now would copy
the chat without them. `sent` of `total` bytes is how far the holder's upload
had got at its last beat (every 30 seconds while it changes), absent when the
holder or the relay did not say. While a known computer (`online` present)
holds such a chat, `can_take` is false; a holder whose presence is unknown or
that was removed never finishes, so its chat stays takeable. Directory beats
carry `upload_sent`/`upload_total` only to a relay that answers
`Codeaf-Upload-Progress: 1`, which keeps them on the lease until the next
publish, release or acquire. The record's `size`, set by publishers since
this change, is the bytes of the frames its plan names (`0`: unknown); a move
shows it as `move.total`. A chat shared in the background gets the bytes its
upload attempts put.

`working:true` is on a `running` row whose holder said at its last beat that a
turn is running there; absent while the chat is merely open there, and never
on any other status. The holder beats as soon as a turn starts, and as soon as
the ended turn's last saves are published, so a take on seeing the flag drop
names the newest save. `chats.working` in `hello` says rows can carry
it. Directory beats carry `working` only to a relay that answers
`Codeaf-Working-Beats: 1`; the lease keeps it through publishes until the next
beat, and a release or an acquire clears it. Behind a relay that does not keep
it, rows never say `working`, so a client says "open there", not "idle there".
It is display only: `agents.take` does not consult it.

`chats.send {cell, text, client_id?}` leaves a message for whichever computer
holds the chat; `chats.send` in `hello` says it exists, and it is absent while
the account's hosted sync storage is off, because a waiting message is sealed
text kept on the relay (a send that arrives anyway is refused with "Sync storage
is off for this account, so a message can't wait for another computer. Bring the
chat here to write to it." and leaves nothing there; a self-hosted relay and an
approved account always have it). The message travels in
this device's own directory record (`outbox`, sealed under the metadata key,
at most 8 messages of at most 2000 bytes), only to a relay that answers
`Codeaf-Chat-Notes: 1`; a relay that does not is refused with "This sync
service can't carry a message to another computer yet." The engine holding the
chat reads it with the chat list, puts it in that chat's queue (`agents.queue`,
client id `note:<id>`), so it is sent when the turn there ends or at once when
none runs, and lists the id in its own record's `took`; the sender then drops
it. The sender's row carries it in `notes [{id, text, at, state}]`: `waiting`
while it is in the outbox, then `delivered` once taken, kept while that engine
runs (20 per chat) and dropped once the chat is here. The
chat, not the computer, is the address: a message not yet taken goes to
whichever computer holds the chat when it is read, including the sender after a
move. Only an engine that keeps the chat list (the app) takes messages.

Older entries count (hello `agents.entries_older`). `agents.entries` on a
conversation this computer reads answers `older`: how many of its own entries
(messages, tool rows, formed rows) sit before the page, for "Show 44 earlier
messages". Service notices are not counted. A remote, hosted or live page
leaves `older` absent; `more` stays the signal that a page exists.

`chats.read {cell, before?, limit?}` answers `{entries, more, before?, head,
sealed_at_ms?, fetched_bytes}`: one page of the transcript of a chat another
computer holds, as that computer last sealed it, without taking the chat. A
turn running there now is not on it. `entries` are the same `Entry`
`agents.entries` answers for a local chat, oldest to newest within the page;
the first call (no `before`) is the newest page, and `before` from a page is
the opaque cursor of the next older one, read at the same `head` even after
newer turns land. `more` is false once a page reaches the start. A page holds
at least `limit` entries (default 50) unless it reaches the start, and never
splits a turn, so it can hold more. Entry ids are unique within a page read;
a client replaces its pages when `head` changes. Turn footers, notices and tool
output facts are local records and are not on a remote page. `fetched_bytes`
is what the call pulled from the relay (0 when every byte was held). It fetches
only the transcript's own objects and the chunks under the page, into the
store a later `agents.take` of the chat fetches into, so continuing the chat
afterwards copies only the rest. No lease is taken, nothing is restored, no
agent is opened. `chats.read.paged` in `hello` says the method exists: only
when a relay is configured and the engine's furrow can read one path of a
snapshot. It is a word of its own. The older `chats.read` word means something
else and is advertised on its own terms: that `agents.entries` on a remote row
follows a saved remote head without taking the chat. An engine may say either,
both or neither, so a client checks `chats.read.paged` before calling the
`chats.read` method and `chats.read` before relying on `agents.entries` for a
chat held elsewhere. The `chats.read` method and the older `chats.read` hello word
are different things that share a name: the method reads a page, and the word only
says `agents.entries` follows a saved remote head.

`chats.crew` in `hello` says every `chats.list` row and `chat.changed` row
carries the crew its chat belongs to on its holder, additively: `crew` (the
crew id), `crew_name`, `crew_manager:true` for the crew's manager chat (the one
to `chats.send` to), and `crew_kind:"factory"` for a factory item's crew (absent
for an ordinary crew). All four are absent for a chat in no crew. A chat this
computer's teams store lists (one here, or a member that moved away) takes its
crew from that store; a chat held elsewhere takes it from what its holder sealed
into the chat's directory record at its last saved turn (`Codeaf-Chat-Crews: 1`;
publishers send the sealed crew only to a relay that answers it), so it stays
while the holder is offline, and a rename or removal there arrives with that
chat's next saved turn. An older holder or relay says nothing, and the row is
loose. A chat is shown under one crew: the one it manages, else the one it
reports into, never `All teams`. A crew held elsewhere is read-only here in
this version: `crews.list` and `crews.get` do not list it, no crew verb acts on
it, and `agents.take` still moves one member as a single chat.
Example row: `{"cell":"01M7H89T8KA9W804DZX67NFAAT","title":"Todo CLI in
Python","here":false,"status":"running","crew":"da48d479ea82","crew_name":"Todo
crew","crew_manager":true,...}`.

Starting on a paired computer. `chats.start {destination, text, model, folder?, attachments?}`
returns `{estimate: {usd, approval, expires_at}}` before any chat runs. The estimate
covers one model exchange using the destination catalog's prices (8,000 input
tokens for context and tools plus the message, and 2,000 output tokens). The
estimate reserves additional input for the optional folder and attachment
context. The initiating engine advertises `chats.start_context`; the destination
must support the same context fields. The destination resolves the folder using its ordinary workspace
resolution. Attachments use the same source shape as `agents.create`. Picked
file paths are absolute on the origin, and regular files (up to 32 KiB combined)
are sent as bytes and saved under the destination chat's attachments directory.
Links and pasted text travel with the same request. The paired request size
limit still applies. Approval binds the resolved folder and the file contents.
Actual
charges depend on usage and the destination's usual spending limits apply. Send
the identical request with `approval` after the user approves. The destination
rechecks Type and creates the chat using its own workspace and approval policy.
The result is `{cell}`. Read `chats.list` for the chat's holder and lease fence.
Retry an uncertain result with the same approval while it is valid.
A client can remember a destination and use the identical `chats.create` route
for the next chat. The engine rechecks the destination each time. Omit the
remote route and use `agents.create` for a chat on this computer.
`devices.list` can include `grants_type` for an online peer whose door answered.
It is that peer's current Type grant to this computer. Unknown grants are absent.
Hello `devices.self_versions` adds `os_version` ("macOS 15.2", "Ubuntu 24.04.1
LTS") and `engine` (the build identity) to this computer's own `devices.list`
row. Other computers' rows do not carry them. An unreadable OS version is
absent.

Afi answers in `agents.entries`, `entry.added` and the organization agent
read and event payloads may carry `references: [{kind, id, title}]`. Kinds
are `task`, `workstream`, `file` and `decision`. The engine includes only
rows returned by a supported work tool in that turn and identified by the
reply. A title shared by multiple rows requires an explicit ID. Render
references as tokens using the supplied title.

Remote control (a live view). `chats.live` in `hello` says `chats.open_live
{cell}` and `chats.live_keyboard {agent, take?}` exist and rows may carry
`can_live:true`. It is absent unless the engine can dial the live door AND the
person turned Remote control on, so a client that never sees it must never send
either call. `can_live` is true on a row whose chat another computer holds and
runs while that computer is online. `chats.open_live` opens that chat WITHOUT
moving it and answers an `agent`, a local-looking one: its `location` carries
`here:false`, the chat's `cell`, `holder`, `can_take` and `seen` as for any held
chat (so `agents.take` still works from it) plus `live`. Everything the app does
in a chat is the agent's own call: a live send is `agents.send` on that agent,
never `chats.send`; steer, queue, stop, close and `asks.answer` likewise; older
messages are `agents.entries {before, limit}`. Opening it again is how a view
that detached or went offline is repaired, and answers the same agent id. It
refuses with `not_found` (the chat is not listed), `unreachable` (the computer
is not on, is not running that chat, or needs a restart, each in its own
sentence), or `conflict` (that computer does not share its chats with this one,
or this computer was removed). Every refusal carries the sentence a person
reads and `detail:{kind:"live_refused", reason}` with the closed reason.

`location.live` is `{state, driver?, road?, seen_at?, permit?}`. `state` is
`live`, `reconnecting`, `offline`, `idle` (the view detached after ten quiet
minutes and sent nothing first) or `watching` (the holder allows reading and not
typing, or its daily allowance is used). `driver` is `{yours?, machine?, here?}`
and is present only when another window holds the keyboard; `chats.live_keyboard
{agent, take:true}` asks for it and answers `{driver}`. `road` is `relay`.
`seen_at` is RFC 3339. `permit` is `{watch, drive, reason?}`; `reason` is the
finished sentence for why typing is off, shown verbatim. Every change to any of
these arrives as one `agent.changed` carrying the whole agent; there is no new
event and no field on `turn.delta` or `turn.thinking`. A live agent is left out
of `agents.list`.

`location.keyboard` is `{yours?, machine?, here?}`, the same three words as a
live view's `driver`, on a chat THIS computer holds and runs when another window
than the one drawing it has the keyboard: another of the person's computers that
took it, or another window here. It rides on the existing `agent.changed` of
that agent and nowhere else, with Remote control on (`chats.live` in `hello`);
absent says the window drawing the chat holds the keyboard, which is every chat
nobody else has joined, and with Remote control off no agent ever carries it. A
window that sees it draws who is typing and offers one button, which is
`chats.live_keyboard {agent, take:true}` on the held agent itself (not a live
one): it asks the engine for the keyboard and answers `{driver}` as it does for
a live view. A held agent whose chat is not open to other computers answers
`conflict` as before.

`devices.permit {id, watch?, drive?}` edits ONLY this computer's own book of what
a paired computer may do in chats here (`devices.permit` in `hello`, absent while
Remote control is off); a switch left out keeps what it was. Each device row
then carries `permit:{watch, drive}` (absent on this computer's own row and on a
removed one). The answer is `{device?, line?}` and `devices.changed` follows
with the whole roster. A permit edited by the terminal's `codeaf devices permit`
arrives the same way.

Before a move, a row says what it would copy: `folder` is the name of the
folder the chat works in on its holder (absent for a chat in its own private
folder, from older publishers, or from a relay that does not answer
`Codeaf-Chat-Folders: 1`; publishers send the sealed name only then), and
`size` is the record's size, absent when unknown or when this computer already
has a copy of the chat (a move then copies only what changed). The desktop asks
before moving a chat whose `size` is over 100 MB; the terminal's continue card
says it.
Older chats working in the home folder stay local.
Copy `cell` and `seen` verbatim to `agents.take`; never open an agent using the
remote cell id. It returns the adopted local Agent through the normal open path.
Stale observations answer `conflict`, `detail:{kind:"holder_changed"}` and the
engine's lost-race sentence; there is no automatic retry. Ownership changes
also update an idle open agent's location. Unknown online facts are absent.
A newer fence from the same holder is accepted when `seen.head` still matches;
a different holder or saved head conflicts. The relay advertises atomic head
checks with `Codeaf-Head-Takes: 1`; older relays retain exact-fence requests.
Watch reconnects retain fresh presence, last-seen times never regress, and an
unchanged row emits no chat event. Device events wait for the complete roster
and compare the full last-emitted value across every emitter.

`agents.open` keeps the conversation open until explicit close, including while
its tab is hidden. Its idle relay hold renews through heartbeats with the same
fence, without release/acquire or `chat.changed` for unchanged content. Calls that
read the open agent keep using that conversation. Conversations opened only for
background work retain the ten-minute idle release, checked every 30 seconds;
new work reopens through existing admission. Running turns, unanswered questions,
established open crew holds and kept services retain their conversations.
`warm` marks a window's guess at a view (a hover's prefetch): a warm open of an
agent in Closed or the archive is refused with `conflict` and the mark stays.
Only an open without `warm` (the person's own, Reopen) takes it out.

## Saved agent spend

`Agent.spent_usd` is the conversation's cumulative spend saved in `meta.json`.
`agents.list` carries its disk row's saved figure. `agents.open` reads the saved
figure from disk, including while the engine holds or is opening the conversation.
Every `agent.changed` reads it in the same step that sends the event, and
`agents.take` answers through `agents.open` and carries it too. Other method
answers omit `spent_usd`, so the window keeps its last figure. A zero
figure is omitted.
Turn-end saves and late recovered receipts update it; a save sends one
`agent.changed` if the saved figure differs from the figure last said. Duplicate
or delayed news sends nothing when that figure has already been said.
An answer dressed before an event may reach the window after it, as for every
other field of an answer. `agents.budget.get` keeps the live meter in
`engine.spent_usd`, which can include calls not yet saved to metadata.

## Unread

Every Agent carries `unread: bool`: it said something new to the person after
the last time they saw it. New output is an answer a turn ended on (a harness
run's report included), or a question put to the person; tool steps and
thinking alone never set it, nor does a partial reply a stop cut short or a
checkpoint's hand-over note. The answer's time is the conversation's own
`lastReplyAt` on its meta.json, stamped when the turn seals; a question's is
its own record's: a crew proposal's time, a crew decision's raising, when an
order run began to wait (its slot, for a run an older build parked), or its
presence file's `asked`, so a question asked again after a restart keeps its
time. A question counts from before the window is told of it, so a mark sent
once the window has it covers it. A question counts only while it is open: once
answered, wherever it was answered (its chat, the Inbox, another window, the
terminal), or gone with an agent that was closed or let go, needs-you clears without
turning into unread, and output after it still counts. A copied conversation
starts read. Output another process says (a turn sealed, a question put or
answered there) is said live for an agent this engine last saw working or
waiting in that process, with its state as `agents.list` reads it; one it last
saw idle is said at the next `agents.list`. A restart reads the agent the same
way.

`agents.mark_seen {id}` records "seen up to now" for that agent in the app's
state file (`seen`), so it survives restarts, and clears `unread`. The mark is
never ahead of the engine's clock: output the person saw that was stamped
ahead of it, by a device whose clock runs ahead, reads seen by its own instant
(`seen_ahead_at`), so the dot clears. Each answer and question is judged by
its own instant, so a question put after the mark still counts whatever the
stamps beside it. While the engine runs, a conversation's answer stamped ahead
stays its last answer, so a later answer stamped below it reads seen until a
restart reads the conversation's new stamp. It only
writes the mark: it never opens or warms the agent, and a Closed or archived
agent stays where it is. An unknown id answers `not_found`. The engine cannot
know which agent is on screen, so a window calls it when it shows an agent and
again when output lands while it is shown. `agent.changed` is sent when
`unread` turns true and when it turns false, `agents.mark_seen` included,
against what the window was last told; a mark never says the agent's state
otherwise. Each `agent.changed` works its `unread` out as it is sent, one at a
time, so the last one the window gets says what `agents.list` would. The
Agent that `agents.rename`, `agents.set_model` and `agents.set_effort` answer
carries `unread` too, and `agents.list` works it out only for the agents it
returns. An agent with no
mark is read up to the moment the engine first kept unread (`unread_from` in
the state file), so on upgrade every agent starts read, and a new agent starts
read because it has said nothing. Engines that serve it announce
`agents.mark_seen` in `hello.features`.

## Errands (`agents.errand`)

An errand is one short, detached, metered model call with the app's own prompt
on a named agent's door. It is never a turn: no tools, no journal entry, no
message in the conversation, no event besides the usual spend receipts. It uses
the agent's admission, provider and keys, one-model mode, job budget and
lifetime, and its usage is booked on the agent's auxiliary ledger under
`purpose`. The engine never branches on `purpose`; it is a ledger label and the
key of the one-in-flight slot. `agents.suggest_reply` runs on the same core with
codeaf's own fixed prompt (purpose `reply_suggestion`, the conversation's model as
the naming role's floor; every answer the model gave is cached, a failed request is
asked again).

The hello carries features `agents.errand` and `agents.errand.models` and an
`errand` object with the limits: `{v, roles[], model, efforts[], json,
json_schema, images, max_input_bytes, max_messages, max_schema_bytes,
max_cache_key, max_tokens, default_tokens, default_deadline_ms,
max_deadline_ms, stall_ms}`. Read the limits from there, never from this page. `images` is
false in v1; image parts will be added behind it.

Request (`v` is 1; absent means 1; a higher `v` is `bad_params`; unknown fields
are ignored):

- `agent` (required): whose door, ledger and job budget pay. The agent must be
  held by this engine (`agents.open` first); otherwise `reason: "not_open"`.
- `purpose` (required): `^[a-z][a-z0-9_]{1,31}$`.
- Route: `role` (any name in `caps.roles`; default `title`, the naming role,
  first rung only, the conversation's model as floor) or `model` (an explicit
  id). A model must be one `agents.errand.models` lists; under one-model mode
  only the agent's own model is allowed. A role or model outside that is
  `model_not_allowed` with a sentence naming why. `effort` is `low`, `medium`,
  `high`, `xhigh` or `max` and is sent only where the route accepts it.
- `system` text and `messages[]` of `{role: "user" | "assistant", text}`, the
  last one the user's, 1 to `max_messages`, together at most `max_input_bytes`
  of UTF-8.
- Output: text by default; `json: true` asks for one JSON object and
  `json_schema` (an object, at most `max_schema_bytes`) for one of that schema,
  sent unstrict, and dropped by the provider for a route that refuses it. The
  engine checks that the answer is one JSON object (a single code fence is
  unwrapped); one that does not parse gets one repair call guided by the
  caller's schema, and only then is `reason: "invalid_json"`.
- AN ERRAND IS NEVER SIZED. `max_tokens` and `deadline_ms` are accepted and
  ignored (`max_tokens`/`default_tokens` read 0): the call carries no output
  bound, so the answer has the model's own room, and money (the person's budget
  or an approved estimate) is the only guard. An answer the model's limit cut
  (finish `length`) is continued on the same model up to 3 times and stitched;
  every call's usage is in `usage`. The wait follows progress: a call still
  producing tokens is never cut; one with no progress for `stall_ms` (45000) is
  asked once more, and a second stall is `reason: "deadline"`.
  `default_deadline_ms`/`max_deadline_ms` are the errand's wall (30 minutes), a
  backstop for a lost link; a client waits that long plus its own hop. `cache` (at most `max_cache_key` bytes) reuses
  the answer to an identical ask with the same key, `cached: true`; 32 answers
  per agent are kept, unusable answers included; a failure or refusal is not
  kept and is asked again.

Response: `{text, model, provider, role, usage: {in, out, cost_usd?}, ms,
cached?}`. `model` is the model that answered, as the provider named it. When
`text` is `""`, `reason` says why: `closed`, `stopped`, `over_budget`, `busy`,
`deadline`, `cancelled`, `model_failed`, `invalid_json`, `no_answer` (the call was made and billed and said nothing; its usage is kept and it is not cached), `not_open` or
`unavailable` (an owner without the errand door). One errand per (agent,
purpose) runs at a time; a second answers `busy` at once and never queues.
Closing or stopping the agent, or its job running out of money, cancels one in
flight.

`agents.errand.models {agent?}` answers `{caps, one_model?, roles: [{role,
model, provider?, effort?, json?}], models: [{id, provider, provider_name?,
json?, json_schema?, price_in_per_m?, price_out_per_m?, context_length?}]}`
from this engine's live configuration (the same rows and catalog facts as `models.list`): `roles` is where
each role's errand goes now on that agent (or on the profile, with no agent),
`models` is every model an errand may name, and `json`/`json_schema` are absent
when no catalog knows. Under one-model mode `one_model` names the only model.

Remote owners answer errands over their own connection when they advertise it;
older ones answer `unavailable`.

### Open a pull request from a folder job

Hello feature `factory.job_open_pr` advertises the optional method of the same
name. Params are `{factory, job, expect}`. It sends one
`POST /v1/jobs/{id}/open_pr` and returns `FactoryJobActed` with
`action: "open_pr"` and the current job. Only a Personal factory serves it, for a
job made on a folder on its own computer (create's `folder`) that finished on
its local branch. Job reads offer `can.open_pr` only while the folder's `origin`
is on GitHub, GitHub is connected and no pull request was opened from it. It
pushes the job's branch (never forced, the checkout untouched) and opens a draft
pull request; the job's `folder.pr` then names it. A folder with no GitHub
remote, or GitHub not connected, is `conflict`.

### Mark a job pull request ready

Hello feature `factory.job_pr_ready` advertises the optional method of the same
name. Params are `{factory, job, expect}`; `expect.version` is required as for
Merge. It sends one `POST /v1/jobs/{id}/pr-ready` with `{expect}` and returns
`FactoryJobActed` with `action: "pr_ready"`, the record event and the current job.
Job reads offer `can.pr_ready` to a signed-in person allowed to merge this job
while its published PR is open and draft. The job's own GitHub repository and
the caller's credential are used, with no model call or automatic retry.

A confirmed mutation stores `pr.draft: false` immediately; no follow read is
needed. Merge still applies every other gate. Another person is `forbidden`,
a changed expected version is `stale`, and no PR or an already ready PR is
`conflict`. An unconfirmed outcome is `uncertain`: read the job before deciding
whether to try again. Ready has no Undo window and never merges the PR.

### Job note receipts and pull request comments

A manager's `factory_item` note remains saved on the job after all steps finish.
The tool result is computed from the saved job: it names the next remaining
conversation step that reads notes, or says no remaining step will read the note and it is not in the pull
request. The approval question is `save a note on the job?`. A running round
already has its brief; a subsequent round can read the note if it runs again.
Deterministic checks, publication steps and approval gates are not note readers.

No app method, parameters, reply fields, hello feature or error codes change.
`factory.issue_comment` still targets the source issue, not the job's created
pull request. The note receipt directs the person to comment on the PR in
GitHub, using its saved URL when present; it does not claim that a manager has
a PR comment tool. No comment or PR body edit is performed by saving a note.
## Stop spending after this step

Hello feature `factory.job_stop_after_step` enables
`factory.job_stop_after_step {factory, job, on: bool, expect?}`. It returns
`FactoryJobActed` with action `stop_after_step`. The write is
`POST /v1/jobs/{id}/stop-after-step {on, expect?}`. The job read carries
`stop_after_step: true` while armed, and `can.stop_after_step` grants the owner
this toggle on a running or queued job. Missing or nonboolean `on` is
`bad_params`; another owner is `forbidden`, a stale guard is `stale`, and an
inactive job is refused. An unconfirmed write is `uncertain` and is never retried.

The current step finishes. Before the next step, or before landing when there
is no next step, the job waits in `needs_you`, question kind `spend_stopped`:
"Stopped spending after <Step> as you asked · $<spent> so far. Carry on?"
Hello advertises `factory.job_spend_answer` exactly when it advertises
`factory.job_stop_after_step`. The narrow door is
`factory.job_spend_answer {factory, job, carry_on: bool, expect}` and returns
`FactoryJobActed` with action `spend_answer`. It sends one
`POST /v1/jobs/{id}/spend_answer {carry_on, expect}`. Missing or nonboolean
`carry_on`, or missing `expect.version`, is `bad_params`. Under the revision
lock the factory requires the current question to be `spend_stopped` and the
caller to own the job: another question is `conflict`, a changed revision is
`stale`, and another owner is `forbidden`. Refusals record nothing.
`can.spend_answer` is true only for the owner while that question waits.
`carry_on: true` behaves like yes on `/answer`, clearing the flag and continuing
at the next step; false behaves like no, stopping as the person's stop. Both
keep the same `answered` event and saved answer as `/answer`. An unconfirmed
write is `uncertain` and is never retried. This door cannot answer another
question, approve a plan or decline a start. Off before the boundary
withdraws the hold. A step's own question or failure comes first and leaves
the flag armed. A queued job without a started step runs its first step before
holding. Landing and any automatic publication remain behind the hold.

Each accepted toggle records `stop_after_step_changed`, the person's identity,
and `stop_after_step=true` or `stop_after_step=false`. Workers read the saved
choice at every step boundary through their own live lease:
`GET /v1/workers/leases/{lease}/stop-after-step` returns `{on: bool}`.
An unreadable choice falls back to the last value the runner saved; the next boundary reads it again.

### Run an ended job as a new job

Hello feature `factory.job_run_as_new` adds
`factory.job_run_as_new {factory, job, assignee?, expect?}`. When supplied,
`expect.version` must be positive and guards the source job. The engine
sends one `POST /v1/jobs/{id}/run-as-new {assignee?, expect?}`. The factory
applies the same ownership and repository guards as `run_again`, and accepts
failed, stopped, closed and done jobs, and a job whose run a change of
assignee or an unassign cut. Running work is refused.

The reply is `FactoryJobActed` with `action: "run_as_new"` and `job` naming the
NEW job; `current` reads that job. The HTTP answer is `{factory, id}` with the
new document ID. Job reads add `can.run_as_new`, `from_job` (the original job's
document ID) and `source_issue` (an optional reference URL). Both jobs' records
carry `run_as_new` receipts with the actor and both document IDs.

The factory copies repo, title, Body and Ask.Text verbatim, autonomy, Cap,
Stages, the decided pipeline and model choices. It creates an ordinary issue
pipeline job with `number: 0` and a fresh run. The forge merge index uses repo,
kind and issue number, so retaining the source's number would claim its
identity. `source_issue` carries only the reference, never that identity.
Omitting assignee uses the caller as starter; an explicit assignee names the
new job's person. A person's ordinary Start queues it under the usual capacity
limits. The original document is never changed.

Errors follow other job writes: `bad_params` for malformed requests,
`forbidden` for ownership, `stale` for a changed source, `conflict` for ongoing
work or start refusals (`repo_off` or `needs_checkout` in refusal.reason),
`not_found` for a missing job, and `uncertain` when the outcome is unconfirmed.
A start refusal removes a provisional copy; its allocated document ID is not
reused. Storage or receipt failures after a successful start remain uncertain;
the engine never repeats the write automatically.

`factory.job`'s `desk.run.log[]` carries optional `kind: "tool"` for tool
captions; `text` remains readable, with one tool name and home paths replaced
by `~` before a 240-character limit. Other lines omit `kind`. Worker reports
retain their existing body shape, carrying tool identity in `tone: "tool"`;
no hello feature or new error code is needed.

## Factory job first message and empty agent compatibility

The hello feature `factory.job_send` announces first-message creation. With this
feature, `factory.job_chats` returns `agent: ""` when no manager exists, preserving
existing step chats. A client must render a composer even without an agent and
send `factory.job_send` with `factory`, `job`, `text` and optional `client_id`.
The result contains `agent` and `turn`; later messages can use `agents.send`.
Reads do not count as a person's touch. Storage and lifecycle maintenance remain.

Older desktops reject an empty agent in `jobChatsOf`, so the Run view has no
manager chat or composer (and discards the returned step chats). They require a
desktop update before pairing with this engine for jobs without a manager.
The hello feature is capability advertisement, not client negotiation; it does
not by itself make those older desktops compatible.

## Factory step conversations kept on the factory

A step's chat is a file on the runner that ran it, so an organization's
factory had only the manager's thread (`GET /v1/jobs/{id}/thread`). A factory
that keeps step conversations admits them on the job it hands a worker
(`step_conversations: true`, worker admission only). Such a worker's report
then carries `step_conversations: [{step, round, entries, cut?}]`, at most 2
per report: each finished round of a step (a round with a line on its step),
read from that round's chat once it ended. An entry is `{at?, role, text,
tool?, clipped?}`; `role` is `user` (the brief and every message put to the
step), `agent` (the step's replies), `tool` (one call, `tool` naming it and
`text` its caption) or `aside` (a line the session wrote). A round keeps its
newest 400 entries and counts the rest in `cut`; a text longer than 4,000
bytes is shortened and marked `clipped`. `at` is absent where the chat kept no
clock. A worker never sends them to a factory that did not admit them, so an
older factory still reads its report. A report with more than 2, or one that
names no step or round or carries an unknown role, is refused (400).

The factory keeps each round by job, step and round in its own store, never on
the job, so `factory.job` and the queue are unchanged. Only the lease holder's
report is kept, only for a step the job has in a round it reached, and not for
a round whose execution the factory refused. A round sent again replaces
itself. Dropping a job, or bringing it back fresh, deletes them with its other
conversations.

Under hello `factory.job_step_conversation`, the desk reads a kept round with
`factory.job_step_conversation {factory, job, step, round?, cursor?}`. It
answers `{factory, job, step, round, rounds, entries, cut?, cursor, next?}`:
`rounds` is every kept round of the step, oldest first; `round` is the one read
(the newest when `round` is absent); `entries` are at most 100 lines from
`cursor`; `next` is the following page's cursor, absent at the round's end;
`cut` is as kept. It works for any factory the desk is attached to, wherever
the step ran, and is carried to the factory's
`GET /v1/jobs/{id}/steps/{step}/conversation?round=&cursor=`. The factory
answers it under the job read's own rule, exactly as the job's thread: a caller
who may not see the job is told it does not exist. A step or round with nothing
kept (a step that has not finished a round, or a factory too old to keep them)
is `not_found`. A missing step, a job below 1, or a negative round or cursor is
`bad_params`; an engine that does not serve it answers `unknown_method`.
`factory.job_chats` still opens the step's live chat on the machine that ran
it.

Under hello `factory.job_step_message`, `factory.job_step_message {factory,
job, step, text}` is the step composer for a job on any attached factory. It
answers `{factory, job, step, id}`. The factory keeps the message on the job
as pending and hands it to the runner holding the job on its next heartbeat
(signal `step_message` with `id`, `step`, `words`, `by`); that runner gives it
to the step's running conversation, where it then appears as a line put to
the step. The runner's report says `step_messages: [{id, state, why?}]` with
`state` `delivered` or `undelivered`, sent only to a factory that admits it on
the pulled job (`step_messages`). A message still pending when its round ends
is closed `undelivered` with `why`; a late `delivered` receipt still wins. The
factory takes a message only for the step running now: any other step is
`conflict`. Who may send is who may reply to the job's manager (its person, an
editor of its workstream, the operator), under the job's chat rule; a job
waits on at most 8 messages at once, and text is at most 16 KiB. Empty text,
a missing step or a job below 1 is `bad_params`. Under the same hello,
`factory.job_step_conversation` also answers `messages: [{id, step, round,
from, text, at, state, why?}]`, every message sent to that step, oldest
first; a step with messages but no kept round answers `round: 0`, `rounds:
[]` and no entries rather than `not_found`. Dropping a job, or bringing it
back fresh, forgets its step messages.

Under hello `factory.claim_files`, a claim's `evidence` (on `factory.job`'s
`claims[]` and in a step's report) may carry `files: [{id, name, media, size,
width?, height?}]`: the files the claim's evidence produced, such as a proof
step's screenshot or a log. `id` is the sha256 of the bytes in hex, `name` the
file's base name, `media` the MIME type sniffed from the bytes (never the
extension), `size` in bytes, and `width` and `height` an image's, from its
header, absent when unknown. A claim carries at most 6 files of at most 8 MB
each. `factory.claim_file {factory, job, file}` reads one by its `id` and
answers `{name, media, size, data}`, `data` being the bytes in base64. It is
carried to the factory's `GET /v1/jobs/{id}/files/{file}` under the job read's
own rule. Only a file that job's claims name is answered; any other id, and a
job the caller may not see, is `not_found`. A file id that is not 64 hex
characters, or a job below 1, is `bad_params`. Every file listed opens: a
runner hands each file's bytes to the factory before the report that names it
(`PUT /v1/workers/leases/{lease}/claim-files/{id}`), wherever the runner is,
and a file the factory never received is left off the claim. Dropping a job
deletes its claims' files.

## The factory's own manager (`factory.foreman_open`)

The hello feature `factory.foreman_open` announces the factory-wide manager,
titled "Factory manager" (the method keeps its `foreman` name, and its team
handle stays `@foreman`). `factory.foreman_open {factory}` answers `{factory, agent}`: `agent` is
an agent id the desk opens and sends to like any conversation (`agents.send`).
The first call makes the conversation; every later call answers the same one.
Only the factory this engine serves is accepted; any other is `not_found`, as
`factory.job_chats` refuses it.

The Factory manager reads only the floor of the factory home it belongs to, through
`factory_floor`: `ask` is `running`, `queue` (not started, most urgent then
oldest), `waiting`, `needs_you` (waiting on the person now, longest wait
first), `shipped` (shipped today, with pull requests and changes),
`risky`, `cheapest`, `oldest`, `all` or `item`. Every row says the job's stored
wait and the actions it offers the person (the job's `wait` and `offers`). When the person asks, `start`
starts one job and `priority` (`p0`–`p3`, with `item`) sets one job's priority,
each through the same factory verb the job page's own Start and priority send,
as the person. `press` (with `item`) sends, as the person, the job verb of one
action the job offers them now (approve, answer, merge, pr-ready, acts_approve,
task and the rest), and `tell` (with `item`) gives the job's main agent one turn
of its own conversation with the person's words. Both are refused on a turn
that carries no words of the person's own. No new wire method or event is
involved: the desk sees the job change as it does after its own buttons. It
never stops or drops a job. `repos` lists every
repository with its jobs counted by state, `shipped` takes `days` (1 is today
and the default, at most 90) and counts the pull requests merged, and every
answer but `item` and `repos` says the whole factory's counts by state on its
first line. One read or act waits a bounded time on the factory (20 s to read,
60 s to act) and then answers that the factory did not, so a floor that never
answers cannot hold the turn open.

The open is the person's own: a Factory manager they closed or archived is
taken out of Closed and answered open. Opens are answered one at a time, so two
asks at once are answered the same manager.

The Factory manager's conversation is the factory's on disk (a mark beside its
journal), so `agents.open` and every other reading answer it `factory_owned`
after a relaunch too, and it is left out of `agents.list`. A manager made
before the mark existed takes it when the factory starts or when it is next
opened, and an app that had already read it as an ordinary chat is sent
`agent.changed` with `factory_owned: true`.

A manager whose conversation works in a folder the factory refuses for its
chats (the codeaf home, a folder above it, or a folder inside it outside the
factory's own areas; one made by a build that gave it the engine's own folder)
is made again in `<floor>/chats/foreman`. This happens as the factory on this
machine starts, and on `factory.foreman_open` if it had not happened yet, so a
tab the app brings back never writes to the old one as the manager. The
conversation it replaces is stopped and archived after the new one is
answered, on a best effort, and is no longer the factory's: it reads
`factory_owned: false`, as one of the person's own chats in Archived, titled
"Factory manager (earlier)" when its title was still the manager's own.

Whenever the engine replaces the manager (here, by `factory.foreman_fresh`, or
when a start or open finishes retiring an earlier manager left behind by an
interrupted replacement)
it sends the event `factory.foreman_changed {factory, agent, replaced}`:
`agent` is the manager now and `replaced` the conversation that no longer is.
A window showing `replaced` swaps it for `agent`; without the event a tab the
app brought back went on showing the old conversation under the manager's name.

### Starting the Factory manager over (`factory.foreman_fresh`)

The hello feature `factory.foreman_fresh` announces the app's Clear for the
Factory manager. `factory.foreman_fresh {factory}` answers `{factory, agent}`
as the open does, but `agent` is a NEW conversation with only the manager's
brief in it; it takes the manager's place (every later `factory.foreman_open`
answers it) and its `@foreman` handle. It opens on the default model and
settings, not the old conversation's. The conversation it replaces is stopped
and archived after the new one is answered, on a best effort: its history
stays on disk, and it is one of the person's own chats from then on
(`factory_owned: false`). A manager has this where another conversation has
Archive, because it is the factory's one conversation with one door: archived,
that door opened a chat nobody could write to. Only the factory this engine
serves is accepted.
### factory.job_publish_anyway

Hello feature `factory.publish_anyway` advertises this person action. Params:
`factory`, `job`, and `expect.version`. The result is `FactoryJobActed` with
`action: "publish_anyway"` and the current job. The desk shows **Publish anyway**
only when `can.publish_anyway` is true.

The factory requires an authenticated person allowed to publish the job. Only
correctly skipped conditional checks under the every-check policy qualify.
Failed, pending or unmeasured checks refuse. Stale versions return `stale`
without recording consent. Auto mode and automatic answers cannot grant it.

The job's `publish_anyway` uses the existing approval shape. Its `matched`
identity hashes the reported head, change, files and skipped-check set. The
existing approved ledger event records the person and time. A held worker
receives this decision on the existing answer signal and validates the identity
before resuming. Its `words` carries the server-minted approval trailer; a post
checks its head and person before using it without a local copy of the ledger.
Skipped checks stay unmeasured and the PR lists each reason and the person decision.

### factory.job_accept_step

Hello feature `factory.accept_step` advertises this person action. Params:
`factory`, `job`, and `expect.version`. With
`factory.accept_step.question_id`, send the displayed `needs_you.question.id`
as `question_id`. The result is `FactoryJobActed` with `action: "accept_step"`
and the current job. The desk shows **Accept** on a stuck step only when
`can.accept_step` is true.

It is the answer `accept` to an `out_of_rounds` wait: the step counts as
finished as it stands and the run goes on. The factory offers it only on a step
that judges the work and reported what it found (Test, Review, Proof), before
anything is published. A step that makes the work, one that never reported, a
check the machine could not finish and every wait after publish refuse it.

Each check that was still failing is kept on the step's result as accepted. A
later step is not blocked by the same check failing in the same words, a new or
different failure still blocks, and the pull request lists what was accepted.
Only the person who may answer the job can accept; a manager cannot.

### factory.job_reapprove

Hello feature `factory.job_reapprove` advertises this owner action. Params:
`factory`, `job`, `step` and `expect.version`. The result is `FactoryJobActed`
with `action: "reapprove"` and the current job. The desk shows **Approve
acceptance** on a step whose `needs_reapproval` is true, and the job offers
`reapprove`.

A landed job can rest on an acceptance that is not its owner's: the main
agent's, or one kept before the factory recorded who accepted. Neither counts,
and the job waits for the owner. Re-approving writes the owner's acceptance on
that step as it stands. The factory decides inside its write: the caller must
be the job's recorded person, the job must have landed and the step must still
wait for it. A job with no person, another caller, an agent and a step run
again since are refused, and nothing is written.

### factory.job_schedule_start

Hello feature `factory.job_scheduled_start` advertises this action and the
`scheduled_start {at, label?, by}` a Backlog job carries while a start waits
(`by` with @). Params: `factory`, `job`, `at?` (RFC 3339), `label?` and
`expect`. With `at` it sets the job's start in advance; without `at` it takes
it off. `at` must be later than now and within a year (`bad_params`); `label`
is the setter's own words ("weekly tidy"), one line of at most 80 bytes, and
the factory repeats nothing by it. The result is `FactoryJobActed` with
`action: "schedule_start"`.

The factory decides inside its write: only who may start the job sets one (its
person, or anyone while it has none; `forbidden` otherwise), and only on a
Backlog job that never ran and that nobody stopped (`conflict`). When it is
due, the factory's go-ahead pass starts the job as the setter would have,
once: the job takes its file's steps and rules and its own budget, becomes the
setter's when it has no person, and is recorded as `auto_started` with detail
`scheduled start`. The factory's spend caps hold at the pull as for any start.
A job that ran, was stopped, or became someone else's by then is not started,
and its schedule is spent either way. A start the runner side refuses is not
tried again.

## plugins methods

The optional `plugins` hello feature enables these methods. They use
`internal/connect`, the same account and capability stores as terminal
`/connect`. Provider connection methods and the `Provider` type stay unchanged.

| method | params | result |
|---|---|---|
| `plugins.list` | `{}` | `PluginsResult` |
| `plugins.mcp_list` | `{}` | `MCPServers` |
| `plugins.mcp_add` | `in.MCPServerSpec` | `MCPServer` |
| `plugins.mcp_update` | `in.MCPServerUpdate` | `MCPServer` |
| `plugins.describe` | `in.PluginID` | `PluginDescription` |
| `plugins.connect_browser` | `in.PluginBrowserParams` | `PluginBrowserResult` |
| `plugins.cancel` | `in.PluginID` | `Empty` |
| `plugins.connect_key` | `in.PluginKeyParams` | `PluginKeyResult` |
| `plugins.connect_local` | `in.PluginID` | `PluginKeyResult` |
| `plugins.set_capability` | `in.PluginCapabilityParams` | `Empty` |
| `plugins.disconnect` | `in.PluginDisconnectParams` | `Empty` |
| `plugins.google_day` | `in.PluginsGoogleDayParams` | `GoogleDayData` |

### Key reads

Hello's `plugins.key_reads` adds `reads` to a `plugins.list` row: the named
reads a connected key proved when it was connected, as a sorted string list,
absent when none passed or the service has none. A key is not one permission —
a restricted Stripe key can be good for customers and refused on invoices — so
a service with a read worth offering on its own carries one cheap GET probe,
run with the key at `plugins.connect_key` time. Only a 2xx answer counts;
anything else is refused and the connection still stands. Reconnecting the key
probes again. Today: Stripe `invoices` (`GET /v1/invoices?limit=1`).

A proved read arms one read-only agent tool, judged as the service's `read`
capability (never `act`, so it never reaches the approval floor):
`stripe_list_invoices` (`limit` 1–100, default 10; optional `status`
draft/open/paid/uncollectible/void; optional `customer`). Without the proved
read the tool is not on the belt.

### Custom MCP connections

Hello's `plugins.mcp_connections` adds four methods to saved MCP settings.

| method | params | result |
|---|---|---|
| `plugins.mcp_connect` | `in.CustomMCPConfig` | `CustomMCPServer` |
| `plugins.mcp_tools` | `in.PluginID` | `MCPToolsResult` |
| `plugins.mcp_set_tool` | `in.MCPToolSet` | `CustomMCPServer` |
| `plugins.mcp_remove` | `in.MCPRemove` | `Empty` |

Save HTTP settings with the existing address field. Save stdio settings with
`transport: "stdio"` and an empty address. To connect, send `{id, rev}` with
`headers?` for HTTP or `command, args?, env?` for stdio. For reconnecting the
same saved revision, also send its `connection_rev`. Connection replies and
the optional `connections` in `plugins.mcp_list` carry only
`{id, rev, connection_rev}`. Transport settings passed to connect are write-only.
A settings edit requires a fresh connection for the new revision.

`plugins.mcp_tools {id}` fetches the live MCP list and returns
`{tools: [{name, enabled}]}`. New connections start with every tool disabled.
Set one tool with `{id, connection_rev, tool, enabled}` and use the returned
connection revision for the next write. Custom tools are classified as acts, so the saved Yes, Ask first or Off
choice goes through the usual acts approval gate. Off blocks connections from discovering or calling tools.
`plugins.mcp_remove {id, rev}` clears the saved server and its credentials.

`plugins.list` returns `{plugins, providers, featured, featured_words}`.

Saved MCP server settings are profile-local. `plugins.mcp_list` returns
`{servers: [{id, rev, name, address, access}]}`. Add supplies `name`,
`address` and `access` (`yes`, `ask` or `off`) and returns the saved server.
Update supplies those same choices with `id` and the read `rev`. An address
is HTTPS or loopback HTTP without URL credentials, query or fragment. Saving
records configuration and access without contacting the server or arming tools.
Each plugin has `id, name, kind, category, blurb, connected, key_checkable`, and optionally
`account, key_env, expired, connected_at, key_saved_at, ask: {label, answers?},
key_hint: {words, url?}, also_key, local_login: {account, source}`.
`also_key: true` marks a `browser` plugin that ALSO accepts `plugins.connect_key`.
`local_login` is present when a login already on this computer can be adopted
with `plugins.connect_local`; `source` is `gh`.
Kind is `browser`, `key` or `server`. Category uses the catalog's spelling.
`key_checkable` is true only for key connectors with a catalog probe.
Blurb shortens the existing catalog words. Counts come from the returned
catalog. `featured` contains ordered ids; `featured_words[id]` contains
`{what, does}`.

Plugin dates are UTC RFC 3339 instants saved in the existing credential store.
`connected_at` records the first saved connection; replacing a key preserves it
and updates `key_saved_at`. Browser token refresh does not change either date.
Older entries retain absent dates; disconnect removes them.
`ask.label` is the catalog's short field label (for example, "Workspace"),
not the terminal's instruction to paste the fact and key together. The protocol
accepts the fact in `answer` and the credential in `key` or `key_env` separately.

Only `plugins.list` extends each existing provider view with optional
`account, key_env, connected_at, running, plan_paused: {resets_at?}`.
`providers.list` is unchanged. Account comes from ChatGPT's stored email;
key_env names the environment variable actually supplying the credential.
Provider connection dates have no stored source and remain absent.

`running` is only for loopback Ollama addresses. A background GET to `/api/tags`
has a 200 ms deadline, accepts an Ollama model-list response and follows no
redirects. The list returns immediately; `running` is absent until the first
probe finishes, then true or false, cached for five seconds. Remote Ollama
addresses leave it absent. Fetch the list again to read a completed probe.

`plan_paused` comes from subscription refusal phase news, identified by source.
`resets_at` preserves the vendor's reset value, including readable clock text;
it is absent when the vendor gives none. The refusal is remembered for this
engine connection, expires when its reset instant can be parsed, and clears
when the plan answers again. Metered overflow does not clear a paused plan.
A generic quota/rate limit is not evidence of a paused subscription. No account
quota polling or durable pause history is added.

`plugins.describe {id}` returns
`{capabilities, scopes_words, tools?, notes?, accounts?, key_note?}`.
Capabilities contain `{id, phrase, covers, acts, state, tools}`. State is
`yes`, `ask` or `off`; the same `SetCapabilityState` store serves chat's
Always answer and `plugins.set_capability {id, capability, state}`.
Off removes that capability's tools when the next session builds its tools.
Connected servers' `tools` come from the existing MCP listing, as
`{name, title, read_only}`. Tool names grouped under a capability also form
its `covers` text.

`plugins.connect_browser {id, answer?}` answers
`{state: "waiting", link, code?}`. The desk opens `link` in the browser.
`code` is a device sign-in's one-time code (GitHub's): the sheet shows it
with a copy control and an open-the-page button, and does not open `link`
before the code is on screen.
Completion emits `plugins.changed`; `error` carries a safe sign-in failure.
`plugins.cancel {id}` abandons an unfinished attempt. Closing the engine
also cancels pending attempts.

`plugins.connect_key {id, key?, key_env?, answer?}` accepts one key or one
environment variable name. `answer` supplies the workspace when needed.
It returns `{checked: bool, account?}` on success, or
`{checked: false, error: "shape"|"refused"|"no_answer", words}` as a successful wire answer.
`checked` is true only when a probe ran and passed; a key saved without a
catalog probe returns false and is first tested on real use.
A shape failure reaches no vendor, a refusal retains at most 120 characters,
and a missing answer saves nothing. Key values never appear in replies.
`plugins.connect_local {id}` adopts the login named by `local_login` and
answers in `connect_key`'s shape: `{checked: true, account}`, or
`{checked: false, error, words}`.
`plugins.disconnect {id, account?}` uses the existing disconnect path.
The optional account must match the stored account.

### GitHub

The `plugins_github` hello feature says this engine lists `github` and serves
`plugins.connect_local`; an engine without it does not list GitHub at all.
GitHub is featured first, category `developer`. Its `kind` is `browser` with
`also_key: true` when the build names the GitHub OAuth app (device flow,
scope `repo`), and `key` when it does not. `key_hint.url` is
`https://github.com/settings/tokens/new?scopes=repo&description=codeaf`.
`local_login` appears when `gh auth status` reports a login GitHub accepts;
codeaf reads gh's token only after `plugins.connect_local`.

`plugins.connect_browser {id: "github"}` answers
`{state: "waiting", link: "https://github.com/login/device", code}`. The
engine polls GitHub at its pace; approval emits `plugins.changed {id}`, and an
expired or declined code emits `plugins.changed {id, error}` with a sentence
("The code expired before it was approved. Start again for a new code." or
"GitHub sign-in was declined, so nothing was connected."). `plugins.cancel`
stops polling. `plugins.connect_key` checks a pasted token with `GET /user`;
a refused token is `refused`, an unanswered check `no_answer`.

THERE IS ONE GITHUB TOKEN. Every way in keeps it where the Factory keeps its
GitHub connection (the profile's `github_token` or the yes to gh, and in app
mode the app's keychain through `credentials.changed`), so connecting in Factory
setup shows GitHub connected here, a setup connect also emits
`plugins.changed {id: "github"}`, and `plugins.disconnect {id: "github"}`
disconnects the Factory too. `plugins.describe` reads capabilities from
GitHub's hosted tool server (`https://api.githubcopilot.com/mcp/`, with the
token as a bearer): reads default to yes, acts to ask. `accounts` is the
GitHub login, and `notes` says the Factory uses this connection while this
app serves or joins the local Factory.

`settings.set` accepts `when_plan_paused: {[provider]: policy}`, where policy
is `wait` or `use pay-as-you-go`. It changes the existing persisted source
rows. `settings.get` and `settings.changed` return the map in
`settings.when_plan_paused`. An unknown provider is refused.

| event | data |
|---|---|
| `plugins.changed` | `PluginsChanged`: `{id, error?}` |
| `plugins.needed` | `PluginsNeeded`: `{agent, plugin, why, ask_id}` |
| `plugins.needed_done` | `PluginsNeededDone`: `{ask_id}` |

A connect question reaches the app on the existing `WatchQuestions` lane.
`plugins.needed` identifies that same question, also listed by `asks.list`.
After connecting through the plugin methods, the desk calls
`asks.answer {agent, id: ask_id, option: "1"}` to continue the turn without
a second sign-in. `option: "2"` means Not now and saves no refusal.
Answering in either chat or Inbox resolves the same question.
An answer or withdrawal emits `plugins.needed_done`.

The current account store holds one account per plugin, including Slack.
It has no plugin call history; a Lately section remains absent.

## Library

Hello feature `knowledge` exposes the same opt-in profile vault as Memory → Knowledge.
Errors contain no source text or credentials. Stale mutations return `conflict`.

Hello feature `knowledge.search_files` exposes one hit per kept file,
`{id, title, folder, snippet, file: {workstream, id, name?}}`. Search matches
the saved words before compilation and visible citations after compilation.
The outer ID identifies the captured source. Open the original using the
nested file locator and its ordinary workstream access checks.
Hello feature `knowledge.next_run` exposes optional `build.next_run_at` in
`knowledge.snapshot`. This is the local worker’s currently armed timer while
learning is enabled. A wake can bring the next pass forward.
A stopped build's `build.error` says why in words for the person. The Library
builds only through OpenRouter: with no OpenRouter connection (a home with a
local model only) a pass that has to call a model stops with `phase: "failed"`
and an error naming what is missing, and `knowledge.build` answers
`model_unavailable` with the same words instead of starting a pass that could
only fail.

| method | params | result |
|---|---|---|
| `knowledge.snapshot` | `{}` | revision, enabled, build counters, pending, model, page heads |
| `knowledge.read` | `{id}` | current Page including sections, evidence and links |
| `knowledge.search` | `{query, limit?}` | full-text page hits; no model call |
| `knowledge.search_files` | `{query, limit?}` | saved workstream file hits; no model call |
| `knowledge.recall_estimate` | `{question, scope:{space:"personal", pages:[id]}}` | `{quote, model, usd, expires_at}` |
| `knowledge.recall` | Same question and scope, with `{quote, approve:true}` | `{answer, abstain, citations:[{page, section_id, section, quote, source?, role?, ts?, origin?, origin_kind?, origin_title?}], model}` |
| `org.library.recall_estimate` | `{connection, question, scope:{space:"organization", pages:[id]}}` | `{quote, model, usd, expires_at}` |
| `org.library.recall` | Same organization question and scope, with `{quote, approve:true}` | `{answer, abstain, citations:[{page, section_id, section, quote, by?}], model}` |
| `knowledge.edit` | `{id, revision, markdown}` | new revision |
| `knowledge.rename` | `{id, revision, title}` | new revision; changes only the label, retaining page identity, scope, links and generated learning |
| `knowledge.delete` | `{id, revision}` | `{}` |
| `knowledge.build` | `{}` | starts the process-owned build with the profile knowledge model |
| `knowledge.build_estimate` | `{}` | `KnowledgeBuildEstimate` for the next Personal Library build |
| `knowledge.exclude` | `{chat, exclude}` | `KnowledgeExclusion` listing chats excluded from future learning |
| `knowledge.hold` | `{on}` | `{on}` after setting whether learned pages wait for review |
| `org.library.learning` | `{connection}` | `api.OrgLearning` with the organization’s learning policy |
| `org.library.learning.set` | `{connection, on, sources, workstreams?, drive_folder?}` | `api.OrgLearning` with the saved policy |
| `org.library.learning.quote` | `{connection}` | `api.OrgLearningQuote` for one pass over admitted inputs |
| `org.library.learning.run` | `{connection, quote, cap_usd}` | `api.OrgLearningRun` started under the approved quote and cap |
| `org.library.review` | `{connection, page, decision}` | The accepted page or `{dropped: true}` for a rejected page |
| `knowledge.collections.create` | `{title}` | `{id, title}`; creates a Personal collection or returns the existing collection of that name |
| `knowledge.pages.create` | `{collection, title, markdown?, draft?}` | `{id, revision}`; writes a source-free Personal page |
| `knowledge.pages.publish` | `{id, revision}` | `{id, revision}`; publishes a saved draft with a nonempty body |
| `knowledge.pages.move` | `{id, revision, collection}` | `{id, revision}`; puts a page in another collection, keeping its id, words, history and published state (a learned page is moved, not rewritten) |
| `knowledge.topics.update` | `{collection, revision, rename?: {from, to}, moves?: [{id, revision, topic}]}` | `{revision}`; updates a collection's topic map in one transaction |
| `knowledge.review` | `{decision, pages?: [{id, revision}], all?, revision?}` | `{revision, pages: [{id, revision}]}`; records an atomic editorial decision |

A recall citation says where its words came from; the model never writes
these fields. On `knowledge.recall` they are the source behind the cited
paragraph (`source`, `role`, `ts`) and its place: `origin_kind` is `chat`,
`job` or `file`, `origin` the chat or job id, and `origin_title` its title
as this engine knows it (a file's recorded name). On `org.library.recall`
`by` is the handle of the person who added the cited page. A Personal
citation has no `by`: its person is the Library's own. On `knowledge.read`
each `sources` entry adds `kind?` (`chat`, `job`, `file`) and `title?` (a
file's name), and each conflict adds `sides: [{claim, text, value?}]` in
`claims` order, where `value` is the few words where two accounts differ
("72 hours" and "24 hours"), absent when they differ in more than that.

Hello feature `org.library.recall_whole`: `org.library.recall_estimate` and
`org.library.recall` take `pages:[]` as the whole Library. The organization's
server reads the published pages whose title or words best meet the question,
at most eight within the payload bound, never a learned page still waiting for
review; the same question over the same Library chooses the same pages, so the
approved estimate binds the answer. `read` names the pages chosen. A question
no page's words meet is refused (422) before any estimate.

A learned organization Library page (`learned: true`) carries
`learned_from: [string]` to the operator only: the headings of the records the
learning call that wrote it read ("<project> / <chat or job>", "Drive /
<file>"), at most eight. Learning never rewrites a published page, so a page
waiting in Review is always new.

`org.library.questions` lists the organization's shared questions newest
first, at most `limit` (1 to 50, default 50) after `before` (the last page's
`next`). `total` is how many match, `today` how many were asked today in
`timezone` (an IANA name, UTC by default) and `earlier` how many come after
the page. A question whose asker is no longer in People is neither listed
nor counted.
Hello feature `knowledge.link_counts` adds `links` to each `knowledge.snapshot`
page head: how many pages that page links to (its outgoing links). Hello word
`org_library_links` adds `links` to each `factory.org_library` and
`factory.org_library_page` page: how many Markdown links (`[words](target)` and
`[[page]]`) its words make, counted where they are written, in a list too.
Hello word `org_library_folders` files org Library pages: each page carries
`folder` (`[]` unfiled, else a collection then at most one topic, each name 1–80
characters), `factory.org_library_add` and `factory.org_library_set` take
`folder` (`[]` unfiles), and `factory.org_library` adds `collections: [{title,
pages}]` (titles matched without case) and `pending` (always 0: nothing is
learned into an organization's Library, so it has no review, conflicts or
changed pages, and every page has a person as `by`).

Hello feature `knowledge.also_from_chats` adds `also_from_chats: [{id, title,
review_pending?}]` to `knowledge.read`: every other page that cites a source from
one of the same chats as this page (its sources' `session`), pages waiting in
Review first, then by title, at most 20. Absent when there are none.

Hello feature `knowledge.also_from_chats_lessons` adds `lessons: [{id, text}]` to
each `also_from_chats` page: the claims on that page whose evidence comes from one
of the same chats, page-level claims first then paragraph claims, at most 3. The
desk shows them as "Also learned from this chat" across pages. Absent when none.

Hello feature `knowledge.edit_accept`: `knowledge.edit` takes `accept: true`
(Edit, then accept). The edit is saved first; then the saved page is accepted in
Review, and the answer says `accepted: true` with the page's revision after
both. If the edit left the page outside Review (in conflict, or no longer
learned), the edit still stands, and the answer has no `accepted` and the saved
revision.

Hello feature `knowledge.model_effort` (desktop engine): the knowledge row takes
`model:effort` like the planner row, with effort `low`, `medium` or `high`, set
through `settings.set {knowledge_model: "vendor/model:medium"}`. `knowledge.snapshot`
keeps `model` as the bare model id and adds `model_effort`, absent when the row
names no effort (the model's own default) or follows the chosen model. A personal
`knowledge.recall` asks for that effort; reasoning still fits inside the same
quoted answer cap, so the estimate does not change. Building the Library ignores
the effort and always asks for no thinking.

Hello feature `knowledge.recall_short_of`: an abstained `knowledge.recall` or
`org.library.recall` answer may carry `short_of: {page, why}`, the chosen page
that came closest and one sentence (at most 240 characters) on what it lacks for
the question. The same quoted model call writes it, with no extra charge. It is
kept only when `page` is one of the chosen pages; otherwise it is absent.

Hello feature `knowledge.recall_spans` adds an optional `span:{start, end, text}`
to each `knowledge.recall` and `org.library.recall` citation. The span covers the
answer words that the citation supports. `start` and `end` count UTF-16 code
units, and `end` is exclusive. The model names those words, and the engine keeps
the span only when the words occur in the answer. A citation with no span gives no
claim start, so the desk keeps its sentence-mark fallback.

Hello feature `knowledge.recall_pages_read` adds `pages_read` to each
`knowledge.recall` and `org.library.recall` answer: how many distinct pages the
model was given to read, whether it answered or abstained ("Read 46 pages").
Hello feature `knowledge.learned_at` adds optional `learned_at` to each
`knowledge.snapshot` page head and to `knowledge.read`: when a publication last
changed what learning wrote on the page (UTC RFC 3339, fixed width). Publishing
the same words keeps it; a person's edit does not move it. Absent on pages no
chat taught and on pages unchanged since the engine started recording it. A page
marked Not right in Review is `review.decision: "not_right"` (the board's
"reported").

Review takes `decision: "accepted" | "not_right"` and the revisions of selected
learned pages. Accept all takes `all: true`, `decision: "accepted"`, and the
snapshot `revision`. It applies to pending learned pages without unresolved
conflicts. Page heads and detail add optional `review_pending` and
`review: {decision, reviewed_revision, at}`. Changes to reviewed learned
content reopen review. Review records an outcome and preserves the sources
and published article.

The topic map takes the snapshot revision and each explicitly moved page's
revision. A topic is a name within the collection. An empty move destination
removes membership. A supplied rename applies first, then explicit moves.
The map preserves source provenance and the page's retrieval scope.

Hello word `knowledge.personal_pages` announces these methods. The snapshot adds
optional `collections: [{id, title}]`. Page heads and detail add optional
`collection` and `draft`. Drafts are visible in snapshot and read, but excluded
from search, recall and published backlinks. Save with `knowledge.edit`; publish
with the returned revision. Published pages need a nonempty body up to 128 KiB.
These writes do not invoke a model or change learning consent.


| event | data |
|---|---|
| `knowledge.changed` | `{revision}`; refresh the snapshot |

| method | params | result |
|---|---|---|
| `knowledge.settle` | `{id, revision, conflict, keep?, keep_claims?, note?}` | `{revision}`; keeps the chosen accounts and replacement history |
| `knowledge.source` | `{id, source}` | `{chat, message}`; exact message locator, or `not_found` |

| method | params | result |
|---|---|---|
| `knowledge.capture` | `{chat, message, text}` | admits a bounded passage from an actual saved agent reply (Keep in Library); with hello word `knowledge.keep_always`, works whether or not learning is on |
| `knowledge.capture` | `{file: {workstream, id, name?}, text}` | the file form (hello word `knowledge.capture_file`): keeps a workstream file's words, at most 64000 characters, with no chat; with `knowledge.keep_always`, works whether or not learning is on |

With `knowledge.personal_pages`, settlement takes either the existing single
claim `keep` or a distinct list `keep_claims`, including all claims for Keep
both. Multi-account resolutions add `keep_claims` to the history. The account
bodies and their evidence remain in the guide.

Both forms are a person's deliberate add. An engine that says `knowledge.keep_always` keeps one with "learn from chats and jobs" off, and writes it into the Library then, scoped to that add's own words: no saved chat is read. With learning on the Library's ordinary build writes it. A desk that does not see the word offers Add to Library and Keep in Library only while `enabled` is true. A guide's head in `knowledge.snapshot`, and its detail in `knowledge.read`, carry `from_chats: true` when learning from chats wrote some of it (any evidence that is not a kept file or passage); the desk marks such a guide "From your chats". The Library's build never reads a conversation marked as a workstream's (`agents.set_workstream`).

The file form names no `chat` or `message`. The engine records the words as a user source of kind `workstream_file`, session `workstream:<workstream>` and id `workstream-file:<workstream>/<id>@<hash of the words>`, so keeping the same words again is one source and keeping an edited file adds a new one beside it. `knowledge.source` on such a source answers `{chat: "", message: "", file: {workstream, id}}`, which the desk opens as that file. A desk that does not see `knowledge.capture_file` in hello leaves "Add to Library" off its file menus.

Settings includes `knowledge_model`; `settings.set {knowledge_model}` changes the same profile row the terminal uses. An empty `knowledge_model` means the Library follows the person's chosen model (the default); clearing it goes back to that. Building the Library never changes a saved model choice.

Personal and organization recall use only the named pages in their respective
Libraries. Request the estimate first and display its price and model. Approval
binds the same question, pages, their contents, the model route and pricing to a
single request within two minutes. The organization server also binds approval
to the signed-in member and checks both organization and My space spend limits.
Citations carry a page ID, a section ID scoped to the quoted page snapshot, the section heading, and a verified excerpt. This explicit
read can use published Personal pages while learning is paused.

Library page detail includes `changes: [{before, after, reason}]` for automatic replacements; `claim_details` and `sources` retain the corresponding claims and chat locators.

## Provider connection add, replace and final save

`providers.list` remains the engine's provider catalog, with `kind`, optional-key,
address, regions and browser sign-in metadata. Compatible local runtimes (LM
Studio, vLLM, llama.cpp) use `custom` with their configured OpenAI-compatible base
URL; Ollama has its own catalog row. `localhost` means the engine's machine.
Connecting never installs a runtime or downloads a model.

`keys.check` and `keys.set` accept optional `mode: "add" | "replace"`.
Omitting it preserves legacy behavior. `add` requires `provider: "custom"` and
an address, and allocates a separate custom connection. `replace` names an
existing custom provider ID. A passing check returns `connection.id`, the
persisted provider and credential identity, alongside its address/region/plan.
Pass that connection unchanged with the same mode, provider, address and key to
`keys.set`. An intervening add that occupies the checked ID refuses the stale
save rather than overwriting it. Recheck before trying a new add.

An interactive save (connection, mode, region or address supplied) proves the
current usable model list before writing the profile or adopting credentials.
A reachable listing without usable model IDs answers `keys.check` with
`ok: false, status: "empty"`; save returns an error and leaves credentials and
connections unchanged. Bare `keys.set {provider,key}` remains offline launch
handover. OpenRouter check also returns a connection ID, so its interactive save
can be distinguished from launch handover. Live catalog model IDs are retained
exactly, and connecting never changes the default model.

The desktop keeps secrets securely under `connection.id` only after engine save
succeeds. Profile storage failure returns an error before credential adoption;
retrying the unchanged connection after repairing storage does not create a
second row. If engine save succeeds but desktop secure storage fails, retry only
secure storage with the held key, rather than sending another add. Ignore
cancelled or superseded UI results. Browser sign-in methods are unchanged.

The hello's `engine.features` includes **`providers.instances`** only when the
engine implements the explicit instance contract. Clients must gate add-another
custom and compatible local preset actions on that exact capability: older
engines may silently ignore the new mode field. `ProviderConnector` alone does
not advertise this capability.

For custom instances, every model returned by `keys.check` and `models.list`
sets `provider` to the persisted provider ID (`connection.id` / `providers.list`
`id`). Model IDs keep their qualified routing prefix and display names remain
human-readable; a routing prefix is not a connection ID.

## Username + password on an organization (`factory_password`)

Hello announces **`factory_password`** when the engine serves the four methods
below; an engine that does not answers them `unknown_method`. Username and
password is the default way into an organization; GitHub's device flow stays as
the second way.

- `factory.access_sign_up {link, caller, username, password, name?}` makes an
  account through an operator claim link or an invitation and answers
  `FactoryAccess`. `state: "joined"` means the account exists and the engine
  now holds its session for that connection (kept exactly as
  `factory.access_sign_in` keeps one; the session credential is never in an
  answer). A refusal is `state: "ready"` with `reason` (`username_taken`,
  `username_invalid`, `password_short`, `password_long`, `password_common`,
  `password_contains_username`, `name_invalid`, `github_link`) and `message`
  in the server's words. `github_link` is an invitation made for one GitHub
  login: it takes no password (its `factory.sign_in` leaves `password` out),
  only that person's GitHub sign-in. An operator claim link is never one of
  these on a server that takes passwords: it is not named for the host's GitHub
  login even when the server holds a GitHub token, so its check lists
  `password` and a password claim is taken (until film D14 such a server's
  operator link answered `github_link`). A recovery link (`--new-operator-link`)
  is still for the operator who claimed. A username already used anywhere on the
  server (a GitHub login that ever signed in, a share, a team, a job) is
  `username_taken`. A link that is revoked, expired or used up answers that
  state.
- `factory.access_reset {link, caller, password}` sets a new password through
  the operator's reset link (`kind: "reset"` on `factory.access_check`'s
  answer); `state: "joined"` signs the person in, and every other session of
  theirs has ended.
- `factory.password_sign_in {factory, caller, username, password}` signs a
  person in again with no link and answers `{state: "signed_in", me}`. A
  refusal is a `forbidden` error carrying the server's sentence: the same one
  for an unknown username and a wrong password ("That username and password
  don't match."). Too many tries is `busy` ("Too many tries. Wait a few
  minutes."): 10 wrong tries of a username from one address, 100 from
  everywhere, or 50 from one address (an IPv6 address counts by its /64);
  and a second sign-in of a username while one is being verified. A machine
  the organization trusts skips the 100: see the device token below. Every session is tied to
  the password it was made with: a change or a reset ends all of them.
- `factory.password_change {factory, current, new}` answers `{}`; every other
  session of the person ends. A wrong current password is `forbidden`; a new
  one that breaks a rule is `bad_params` with the rule's words; a change that
  lost a race with another change is `conflict` ("Your password was changed
  meanwhile; sign in again.").
- `factory.link_create` takes `kind: "reset"` with `person: <handle>` (and no
  other choice): a one-time link for one hour, for a password person only,
  copied like an invitation. Its entry carries `kind: "reset"`.

Fields that say how a person signs in: `factory.list`'s connection `sign_in`
and `factory.access_check`'s `factory.sign_in` (`["password","github"]`,
preferred first, from the server's `/v1/about`; absent means GitHub only);
`factory.me`'s `sign_in_kind` (`"password"`, `"passkey"` or `"github"`); and
`factory.people`'s rows' `kind`. `factory.me`'s `invite_available` no longer
needs GitHub.

WHOSE MODEL ACCESS (hello `factory.access_check.model_access`).
`factory.access_check`'s `factory.model_access` says whose model access agents
in the invited organization's projects use: `"organization"` when its server
runs them with the model keys the operator set there, `"member"` when each
runs on the driving member's own engine and key. Only a link the factory
matched carries it, never with any part of a key; an unmatched link, or a
factory older than the field, omits it, and the desk draws no Models row.

THE DEVICE TOKEN. A sign-up, a reset, a change, and a sign-in without a
valid one hand this machine the organization's device token, but only when the
engine asks (`want_device`), and it asks only while the app's core has said
`factory.sessions_store {can_keep: true}`: that it can keep a secret in the
OS's secure store. The core says it at launch, before the windows are let go,
and says `false` the moment a keep is refused; unsaid is false. A person holds
at most 16 live device tokens; past that a sign-in still succeeds but gets
none, and no live token is ever pushed out. The engine holds
it per connection like a session, registers it with its redaction, presents it
on every `factory.password_sign_in` (the server then counts the try by the
machine, not against the username's ceiling of 100, so a stranger guessing at
the name from elsewhere never locks out a machine the person used), and hands
it to the app's core through `factory.sessions_take`: each
`FactorySessionChange` may carry `device`. It outlives the session: a change
with `removed` forgets the session only, and a `device` on it is still kept;
`device_removed` (the connection was detached) forgets the device too.
`factory.session_restore` takes `device` beside `token`, and either alone. A
password change or reset revokes every older device token on the server; a
new machine during an attack waits, or uses the operator's reset link, which
is never throttled.

A password crosses this wire only inward, in `password`, `current` and `new`,
on these four methods; a client's wire trace drops those params by name. The
engine registers each with its redaction the moment it arrives.

## Passkeys on an organization (`factory_passkey`)

Hello announces **`factory_passkey`** when the engine serves the five methods
below; an engine that does not answers them `unknown_method`. A passkey
(WebAuthn: Touch ID, Windows Hello, a phone over QR, a security key, a password
manager) is the first way into an organization wherever the server can offer
one: its address is https with a DNS name. `sign_in` then lists `"passkey"`
first (`["passkey","password","github"]`); a server that cannot offer passkeys
leaves it out, and these methods answer `not_found` from it.

The ceremony runs in the person's **default browser**, on a page the
organization server serves: only a page on the server's own origin may use a
passkey for it (a desk web view cannot, for any domain not in the app's
build-time `webcredentials` entitlement). The engine starts the flow with the
SHA-256 of a 32-byte verifier it keeps and never sends anywhere else; the server
answers the session only to a poll carrying that verifier, so the url alone
cannot mint a session.

- `factory.passkey_start {factory?|link?, caller, purpose, username?, name?}`
  answers `{flow, url, expires_at}`. `purpose` is `sign_in` (with `factory`, an
  attached organization), `add` (with `factory`, signed in: another passkey for
  this person) or `join` (with `link`: an invitation, the operator claim link,
  or an operator's reset link). A join may carry the `username` (and `name`)
  the person already chose; otherwise the page asks. `url` is always
  `https://<the organization's host>/passkey/<flow>` (or a test server's
  `http://localhost:<port>/…`); the engine refuses a start whose url is on any
  other origin, and a client should open it only in the default browser. A link
  that is revoked, expired or used is `conflict` with the server's sentence.
- `factory.passkey_poll {flow, caller}` answers `{state, message?, factory?}`:
  `pending` until the browser has finished; `done` with `factory` = the
  connection now signed in (a join attaches a new one); `expired` (ten minutes
  passed, or the flow is unknown); `refused` with `message`; `elsewhere`
  when the ceremony finished in a browser that has not reached this computer
  (not final: keep polling, or cancel). A client polls about every two
  seconds. Done is answered once; the session stays in the engine exactly as
  `factory.access_sign_in` keeps one. An `add` and a `confirm` sign nobody in.
- Every ceremony ends on this computer. The engine opens a one-shot listener
  on `127.0.0.1:<ephemeral>` under a random path, with a key, for each flow;
  the page's browser (bound to the flow by a cookie on its first ceremony) is
  sent there by a 303 with a one-time code only that listener accepts, and the
  server answers `done` only to a poll carrying that code and the verifier.
  Copy address works in another browser on this computer used from the start;
  on another device the page says why before the browser's "can't connect",
  and "Finish on the computer that started this" after, and the flow never
  completes.
- `purpose: "confirm"` (with `factory` and `action`, one of `add_passkey`,
  `remove_passkey` with `passkey` = its id, or `set_password`) is a step-up
  for that one action: the person uses one of their passkeys on a page that
  names the action and this computer. `factory.password_confirm {factory,
  password, action, passkey?}` answers `{}` and does the same with the
  current password; a wrong one is `forbidden`, a person without a password
  or a `remove_passkey` for a passkey they don't have `not_found`, too many
  tries `busy`. A session holds at most three confirmations; a fourth
  replaces its oldest.
- Adding a passkey, setting a first password and removing a passkey each
  need a confirmation for that action, which lets it happen once within five
  minutes; a sign-in never counts. Without one they fail with `step_up`,
  whose `detail` is `{action, passkey?}`; the client confirms that action and
  retries once.
- A finished flow's code works for 60 s; the loopback answers its code with
  a 303 to a clean `http://127.0.0.1:<port>/done`.
- `factory.passkey_cancel {flow, caller}` answers `{}`; best effort.
- `factory.passkey_list {factory}` answers `{passkeys: [{id, name, created_at,
  last_used_at?, synced}], password}`. `password` says whether the person also
  has a password. A GitHub person has no passkeys here: `not_found`.
- `factory.passkey_remove {factory, id}` answers `{}`; every other session of
  the person ends. Removing the last way in (the only passkey of a person with
  no password) is `conflict`: "This is your only way to sign in. Add a password
  or another passkey first."

`factory.me`'s `sign_in_kind` is how this session was made: `"passkey"` after a
passkey sign-in or join, `"password"` after a password one (the same person may
hold both), with `github_signed_in` false for either; `factory.passkey_list`'s
`password` says whether the person has a password. `factory.password_change` takes an empty `current` from a
person with no password yet, which sets their first one.


### Workstream Fold and imported files

Hello `org_workstream_review_on` adds `review_on` to a workstream read. It is
the next day on which the workstream's people review where it stands, written
`YYYY-MM-DD`. `factory.org_workstream_update` sets it with `review_on`, and
`""` clears it. Any other spelling is `bad_params`. It is a date the people
choose. Nothing runs on that day.

`factory.org_workstream_update` accepts `fold_into` (destination workstream id),
or `unfold` (the source id, on the destination). Fold requires governance on both
workstreams. The response is the destination after Fold, or the restored source
after Undo. `org_workstream_fold_undo` advertises this capability. The source is
absent from both live and archived lists. A durable receipt prevents Undo from
overwriting intervening edits. Fold refuses working tasks and nested sources.

`factory.org_workstream_import` also carries `files: [{file, data?}]`, with upload
bytes in base64, `tasks` and `task_events`. File and task identities, `from_task`
and `used_by` links survive. `to` brings a chat's limited package into an existing
workstream rather than creating one. Imported upload paths are replaced by server
blobs. Repeating a whole-workstream import completes the same destination.

`from_chat` on file creation and file records associates an attachment with its
chat without changing its maker. File-bearing imports share the ordinary upload
request envelope (`uploadBodyMost`) rather than the 1 MiB JSON-only limit.

### Task Delete and short Undo

| method | params | result |
|---|---|---|
| `factory.org_workstream_task_delete` | `{connection, ws, id, rev}` | `{undo_until}` |
| `factory.org_workstream_task_restore` | `{connection, ws, id}` | `OrgTask` |

Hello `org_workstream_task_delete` announces two person-only methods:
`factory.org_workstream_task_delete({connection, ws, id, rev})` forwards
`DELETE /v1/workstreams/{ws}/tasks/{id}` with `If-Match: rev` and returns
`{undo_until}`; `factory.org_workstream_task_restore({connection, ws, id})`
forwards `POST .../tasks/{id}/restore` and returns the restored task. The task's
owner or workstream steward needs edit access. A running task is refused with
`Stop this task before deleting it`. The desk offers Undo for ten seconds; the
server accepts it for thirty. Late Undo returns 409.

Deletion publishes `workstream.changed`, part `tasks`, deleted true. Dependants
lose that wait atomically and get a state-event explanation; agent tasks newly
unblocked wait for a person's Start. Undo restores unchanged dependants' waits
and their start choice. Files and Factory jobs are untouched. Hidden task IDs
remain suppressed across restarts; stale task writes cannot revive them. Afi's
workstream toolbelt exposes neither verb.


## Chat approval batches, Factory create recovery, and organization chat controls

Methods include `asks.answer_batch`, `factory.job_create_status`,
`factory.org_conversation_share_list`, and
`factory.org_workstream_chat_always_off`.

The app engine can describe pending approval rows and keep one receipt for a
combined answer. The batch answer takes the `batch_rev` from its parent Ask
and the ordered pending row IDs.

A Factory advertising `job_create_status` can recover creates by a
caller-scoped `client_id`. An unresolved write returns pending. A successful
receipt carries the same client ID and document ID.

Organization chat reads can offer `actions.always_off` with
`always_on_rev` for a guarded change. Conversation share lists return copies
made by the caller, including the metadata of revoked copies. Library guide
reads expose the current evidence confirmation date when one was recorded.

Events include `models.availability_changed` for fresh evidence on a named model and provider.

### Pictures in chat

The `pictures.chat_quote` hello feature covers both methods. Null `model`
resolves the chat's configured image route. Null `style` uses the original
prompt. A style ID names a staged text attachment in this chat. Reference
IDs name staged image files or recorded images in this chat. A named size
such as `1K` selects that resolution on the image endpoint. The estimate
binds the input bytes, chat snapshot, and resolved model and provider.
`estimated_usd:null` requires choosing a route with a bounded price and
requesting a new quote before Send. A token-priced route needs a documented
image-token bound for the requested resolution. The engine includes the
prompt and completion ceiling, pins the provider with fallbacks disabled,
and declines token-priced estimates above $0.25. The bounded Gemini route
accepts one square 1K image without image references. If a response exceeds
the quote or omits the charge, the engine withholds the image and records
any charge it received.


With hello feature `pictures.task_attribution`, supply `task_id` and
`step_id` together to attribute a picture to an existing
step in the owning chat. The quote binds both, and Send rechecks the step
before admitting spend. The picture receipt and generated media source carry
the same pair. A recorded Bash-belt step uses the raw `trajectory:<number>`
ID. A journal call can use its recorded call ID.

`pictures.chat_ask` accepts a current quote once. A retry with the same chat,
quote and client ID replays the saved receipt. A new client ID requires a new
quote. `entry.added` and `agents.entries` carry the accepted and terminal
receipts in the originating chat. The terminal entry references the accepted
entry and includes saved image attachments and `picture.actual_usd` when the
provider reported a charge. The request ID is the `call` on existing
`render.changed` events. After an interruption, an acceptance without a
terminal receipt reads as `unknown`. It remains replayable without dispatching
another request. Factory job chats use their existing job turn to generate
images so job spending stays under its own budget authority.

## Afi briefs, Today history and sources

The hello capabilities are `afi_brief`, `afi_today` and `afi_sources`. Afi uses
`space: "org"` for the organization selected by `connection`. The server
derives the viewer from the sign-in. Brief and source revisions start at
zero. A stale write returns 412.

A brief quote includes `quote_id`, `price_per_run_usd`, `model`,
`daily_cap_usd`, `timezone`, `next_run` when scheduled, `expires_at`,
`rev` and `ledger`. The same settings and revision must be approved on
configure before the quote expires. A paid call reserves the quoted ceiling
before connecting. An unconfirmed provider charge keeps the reservation
and stops scheduled runs until a fresh approval. An overrun records the
actual debit and also stops scheduled runs. Identical input is skipped.
Settings with all schedules off require only the current revision.

A Today day contains `space`, `date`, `timezone`, `recorded_at`, `entries`,
`references`, `completed_work_ids`, `order_runs` and `counts`. A brief entry
records `at`, `kind`, `paragraphs`, `references`, `input_revision`, `model` and
`spend_usd`. Historical days use saved observations. A viewer who loses
access to a referenced workstream stops receiving the affected day.

Today's aside is read live, without a model and without recording anything:
an engine whose hello carries `afi_glance` answers `afi.glance {connection,
timezone}` (`GET /v1/afi/glance`) with `{date, timezone, counts: {needs_you,
running, finished_today, didnt_finish_today, up_next}, order_runs: [{workstream,
order, order_title?, run, task, title, state, at}], running: [{workstream, id,
title, step?, spend_usd?, run?, updated_at}]}`, where `run` is an Afi run's live
`{live, since?, now?, steps?, usd?}`. Counts and `running` are the viewer's
own tasks (theirs or everyone's) in the live workstreams they are in, read with
each task list's own repository and hidden-task rules; `didnt_finish_today` is
failed, interrupted or never reported back, last changed today. `order_runs`
are the standing-order runs made today in those workstreams, whoever holds them,
each with the state of the task it made.

With hello `afi_glance_day`, the glance also carries `didnt_finish` (the rows
`didnt_finish_today` counts, newest first, each with its last `step`),
`needs_you_by: [{workstream, count}]` (most first), `you: {handle, name?}`
(the member's name as the organization holds it) and `day: {load, track}`, a
rule-based verdict from the counts with no model: `load` is `light` under 5
open (needs you + running + up next), `steady` under 12, else `heavy`;
`track` is `on_track` when nothing failed today and nothing needs the person,
`behind` when more than 3 failed today or failures are at least a third of
today's finished, else `mostly_on_track`. The desk words the headline.

Hello `afi_brief_preview` adds a sample brief that is priced before it is
written. `afi.brief.preview_quote` (`POST /v1/afi/brief/preview/quote`) spends
nothing: it answers `{quote_id, space, timezone, tone, brief_length, model,
price_usd, expires_at, ledger}`, where `price_usd` is the most the one call may
cost and the quote lives 15 minutes (at most 4 open per person). `tone` is
`""`, `direct` or `warm`; `brief_length` is `""`, `short`, `standard` or
`detailed` (the `afi.preferences` values). `afi.brief.preview` (`POST
/v1/afi/brief/preview`) names that exact quote with the same style, space and
timezone; a different style, an expired quote, a moved model or a risen
per-token price is 409 and nothing is spent. The quote is used once: its full
price is reserved on the person's Afi ledger before the model is called, counts
against the brief's `daily_cap_usd` when one is set (409 when it would pass),
and settles to the actual cost after. The model reads the same recorded task
facts the brief does. It answers `{sample: true, at, tone, brief_length,
paragraphs, references, model, quote_id, spend_usd}`; the sample is kept as the
person's latest (`afi.brief.preview_last`, `GET /v1/afi/brief/preview`) and is
never one of the day's `entries`. No tasks recorded yet is 409 before any
spend.

With hello `afi_glance_forecast`, a `running` row may carry `done_by` (when the
task likely finishes) and `asks_by` (when Afi likely first asks), each
`{estimate: true, earliest?, latest?, reason?, basis: {kind, cohort, n}}`. They
are read off recorded history, never a model: `kind` `run_timings` is fresh
runs from start to Done, `ask_timings` is fresh runs from start to their first
own Ask; `cohort` `owner_order` is the same owner and standing order (or ad hoc
work) in the same workstream, latest 32. The range is the 10th to the 90th
percentile added to this run's start and clamped to now (an overdue run reads
now..now). Below 5 observations `earliest`/`latest` are absent, `reason` is
"Not enough history yet" and `n` counts what exists. A resumed, answered or
queued run has no comparable start and carries neither; `asks_by` is only on an
Afi task that has not asked yet. The engine records a finished fresh run's
duration from this build on. `likely_next` lists the running rows whose
`asks_by` has a range, soonest `earliest` first; it is absent when none do. The
desk labels every forecast as an estimate and shows its basis.

GitHub watches use the viewer's GitHub credential and repositories the
organization watches. The source snapshot returns the repo and issue number
for matching mentions and its successful `synced_at` time.

Hello `afi_source_connections` enables viewer-owned Gmail, Slack and Google
Calendar connections on organization servers. Open the URL from connect and
redeem the receipt shown after browser consent on the original signed-in
connection. Revoke requires the connection ID and revision. Configure sends
the source settings revision and current connection ID when enabling a watch.
Connection metadata exposes ID, revision, readiness, connection status and
read scopes. Hello `afi_source_account` adds `account` to a Gmail row's
connection: the mailbox address Google's profile gives for the viewer's grant,
read with the Inbox totals and kept on that grant, so `afi.sources.list` names
it too. It is absent until a snapshot has read it, and a replaced or revoked
grant starts without one. Gmail is read under `gmail.metadata`, which cannot
search, so there is no count of mail that arrived today. Source snapshots
contain Gmail Inbox totals, Slack channel and
message identifiers filtered by the configured search phrases, or primary
calendar event IDs and times for the current day in the configured timezone.

With hello `afi_mail_today`, `afi.sources.configure` takes an optional IANA
`timezone` on the mail source. A mail snapshot with one adds
`mail_counts.today`, the Inbox mail received since local midnight, read
newest first from at most 100 messages without searching; `today_capped`
says all 100 were today's.

Hello `afi_calendar_event_words` adds the calendar's own words to each
`calendar_events` row: `summary`, `location`, `attendees` (each `{name,
self?, response?}`, the guest's display name or else address, at most 50) and
`rooms` (resource guests by name). They are read live under the same
read-only grant, sent only to the viewer who owns the connection and never
stored. Each is absent when the calendar gives none. An event has no link to
a codeaf project, page or result; the engine does not bind meetings to work.


## Factory setup, proof send-back and period spending

- `factory.org_factory_attach {connection, url, revision}` uses
  `PUT /v1/org/factory` on the current organization. Its operator saves the
  HTTPS origin of a separate Factory at the expected revision. The response
  is the organization profile with `factory_url` and `factory_revision`.
  Read these fields with `factory.org_profile` first and use revision 0 when
  absent. Open or verify the target through `factory.attach` and sign in
  there independently. The organization never forwards its credentials.
- `factory.setup_readiness {factory}` uses one passive, authenticated
  `GET /v1/setup/readiness` and reads the Factory's
  `watched_repos`, `available_repos`, optional `available_read_at`,
  `online_runners` and `runners_need_provider`. Repository availability is
  only known as of the successful read time and when the request can prove
  the saved forge identity and grant. Runner counts use saved registry facts.
- `factory.runner_fallback {factory, enabled?}` returns `{enabled, allowed}`.
  Omit enabled to read. True authorizes this computer for the signed-in
  member's own jobs while no eligible organization runner is online.
  A full organization computer queues jobs. False removes local consent.
  Only a restored sign-in on the same computer can reuse consent.
  The `factory.runners` reply may include aggregate `organization_state`
  (`idle`, `busy` or `offline`) without exposing other members' machines.
- `factory.runner_register {factory}` starts this computer's ordinary
  runner under the held Factory sign-in and returns `{state: "starting"}`.
  Confirm registration with `factory.runners`. Registration requires a
  Factory that can bind runner credentials to the current device session.
  Session revocation blocks new leases immediately. The runner checks its
  bound bearer at `GET /v1/runner/session`, which returns the current
  `session_id` without updating sign-in activity or settling the floor.
  A known terminal GitHub expiry ends the runner. A transient account-store
  failure answers 502 and the runner retries with the same registration.
  If a prior sign-in's runner is still stopping, the replacement sign-in
  returns `busy`.
  An existing worker on this computer may hold the runner lock.
  `factory.runner_join_command {factory}` separately returns
  `{argv, session_arg, join_link}` for the existing CLI. Supply the person's
  session at the zero-based slot `session_arg`, or run
  `codeaf runner join '<join-link>'` when `join_link` is offered. No session or
  join-link secret is returned by the command read.
- Request changes and Ask for more use the quoted native proof flow. If
  `can.proof_send_back` is true on a landed job, call
  `factory.proof_send_back_estimate {connection, job, rev, model, cap_usd, words}`.
  Present the returned estimate and cap. On explicit confirmation call
  `factory.proof_send_back` with the same inputs and the returned `quote_id`.
  The quote binds the note, model, cap, caller and job revision, and only
  an enforcing runner can take the queued prove round. The job retains
  its existing spend and budget. Refresh `factory.job` after the receipt.
- The Factory spending read and set support optional
  `repo_daily_caps_usd` (lowercase owner/repo to USD) and `weekly_limit_usd`
  (USD). The first replaces the cap map. Null clears either setting. Zero
  stops new model-capable work in scope. Period settings require the last
  spending snapshot in `expect` and operator permission. The periods are
  UTC days and Monday-start UTC weeks. These caps apply to recorded Factory
  job spend at start and worker admission, in addition to existing limits.
  Work already leased may settle costs after reaching a cap. A stop-only
  lease can still carry an external cancellation and accepts an empty
  acknowledgment through the worker done endpoint.
- Under hello `factory.repo_daily_alert` (server feature `repo_daily_alert`),
  spending also carries `repo_daily_alert_pct`: per repository with a daily
  cap, the share of it (whole percent, 1 to 99) at which the operator asked
  to be told. `factory.spending_set` takes it as a whole replacement object,
  null clears it, and it is a period setting (expect, operator only). A
  repository without a daily cap is `bad_params`; removing a cap removes its
  alert. A reader who cannot see a repository does not see its alert.
- Under hello `factory.repo_daily_alert_sent`, the factory records the first
  job write each UTC day that brings a repository's spend placed that day
  (the cap's own rule) to its alert share, and `factory.spending` carries
  `alerts_today: [{repo, day, at, spent_usd, cap_usd, pct}]`, today's
  crossings, filtered to repositories the reader can see. A crossing is
  recorded once per repository per day.

## Engine big round: Library, Settings, Work, Chats and Project

Each addition below is gated by its own hello word. An engine without that
word does not send the field or serve the method. Every field is additive,
and an absent field means unknown.

- `knowledge.build_finished_at`: `build.finished_at` (RFC 3339) on the
  Library snapshot is when the last learning pass ended, whether it finished
  or failed. It sits beside the existing `build.next_run_at`.
- `org_team_about`: org teams carry `created_by`, `description` (at most 200
  bytes) and `lead`. `factory.team_about_set {connection, team, description,
  lead}` (`PUT /v1/teams/{id}/about`) is operator only. The lead must be a
  team member, and anyone else is refused with 422. A lead who leaves the
  team stops leading it.
- `plain_watches` (2026-12-03): a watch's `look` may be `{afi: true}`, a
  plain-words watch whose look is Afi's work and asks first; an order says
  `look_afi`.
- `org_order_reminders` (2026-12-03): an organization's order create takes
  `kind`, `says`, `condition`, `look`, `once` and a reminder's one moment;
  `factory.org_orders_said` and `factory.org_order_said_dismiss` carry what
  its reminders and watches said to their maker.
- `org_order_edit`: `factory.org_workstream_order_create` takes `on` (false
  creates the order switched off). `factory.org_workstream_order_update`
  takes exactly one of `on`, `trust` or `edit`. `edit` carries
  `{does, when, ...}`, uses the same validation as create, and is for people
  only. When the order's words change, earned trust drops back to
  `asks_first`.
- `org_team_activity`: `factory.org_team_activity {connection, team,
  since?}` (`GET /v1/activity?on=team:<id>`) returns the team's recent
  activity rows. Only rows the caller can already see are returned.
- `org_order_run`: `factory.org_workstream_order_run {connection, ws, id,
  rev}` (`POST /v1/workstreams/{ws}/orders/{id}/run`, If-Match rev) starts
  the order now, outside its schedule, and answers 202 `{order, task}`. It is
  for the project's steward and people only, and requires the server agent.
  Without a `budget_per_run_usd` on the order it is refused with 409, because
  every run must be capped. The team policy check still applies. `runs` and
  `rev` advance, and `next` is unchanged.
- `tasks.base_branch`: `Task.base_branch` and `Task.base_commit` are the
  branch the root checkout stood on, and its commit, when the task's branch
  was cut. They are read from the task's own record and never inferred from
  a branch name.
- `tasks.file_change_kind`: file rows (`FileChange`) may carry `change`:
  `added`, `changed`, `moved` or `deleted`. Quick tasks send it from their
  before/after capture. A list of bare changed paths never sends it.
- `factory.people_joined_at`: `factory.people[].joined_at` is when the
  person first signed in to the organization, taken from their member
  record.
- `skills.org_catalog_description`: organization skill catalog rows carry
  `description`, the one line from the skill's own SKILL.md frontmatter.
- `agents.workstream_row`: agent rows carry `workstream`, the project mark
  set by `agents.set_workstream`, read from the conversation's own folder.
- `skills.personal_read`: `skills.personal_read {name}` returns the Personal
  catalog skill that owns the name (never a shadowed copy) as `{name,
  source, skill_md, files, more?}`. `files` lists regular files relative to
  the skill folder, at most 200. Symbolic links are never followed.
- `skills.org_catalog_total`: the organization skill catalog carries
  `total`, the number of skills across all pages.
- `devices.os_version`: this computer's own row on `devices.list` carries
  `os_version`, the release as the system names it (macOS `sw_vers`, Linux
  os-release `PRETTY_NAME`). It is absent when that can't be read.
- `org.people_email`: `factory.people[].email` is the address the person was
  invited at, taken from the invite they joined through. Only the
  organization's operator receives it.
- `crews.messages`: local crews carry `messages`, the number of messages
  (notes, directives, the person speaking, questions and answers) the crew's
  retained log holds.
- `plugins.list_capabilities`: `plugins.list` rows carry `capabilities: [{id,
  phrase, acts, state}]`. These are the connector's declared capabilities
  with the person's answer for each, without describe's tool lists.
- `knowledge.edit_accept`: `knowledge.edit` takes `accept: true`. It accepts
  the learned page at the revision the edit wrote and answers `{revision,
  accepted}`. The edit is saved first. If acceptance is refused because the
  page changed again or holds an unresolved conflict, the call fails and the
  edit stays.
- `workstream_review_on`: workstreams carry `review_on` (YYYY-MM-DD), but only
  for a reader with a role on them. `factory.org_workstream_update` takes
  `review_on`, where `""` clears it. Anyone who may edit the workstream may
  set it.
- `requestable_disposition`: requestable workstream rows carry `disposition`,
  using the same rule as the send. `person` means it lands with `receiver`.
  `everyone` means it goes up for anyone in the workstream.
- `knowledge.inputs_by_source`: while learning is off, `knowledge.snapshot`
  carries `inputs: [{source, count}]` beside `saved_chats`. Sources are
  `chat`, `job` (Factory job and task journals) and `imported`.
- `knowledge.recall_read`: Personal and organization recall answers carry
  `read: [{page, section_ids}]`. These are every page and section actually
  sent to the model, recorded by the engine and never taken from the model.
- `knowledge.recall_spans`: recall citations carry `spans: [{start, end}]`.
  These are the stretches of `answer` the citation supports, as UTF-16 code
  unit offsets. The model names the words, and only words found verbatim in
  the answer are kept.
- `org.library.questions_similar`: `org.library.questions` takes `similar_to`
  (not with `query` or `before`). It lists the questions that share words
  with it, most shared first, and each row carries `shared`.
- `roles.from_chat`: `roles.from_chat {chat}` returns an unsaved role draft,
  `{name, instructions: "", model, effort, posture, folder}`, copied from the
  chat's own setup. Nothing is saved and no model is called.
- `roles.history`: roles carry `version` (1 when made) and `history:
  [{version, at, reason, changed}]`, newest last, at most 50 entries.
  `roles.update` takes `reason` (at most 200 bytes). A save that changes
  nothing keeps no version.
- `knowledge.capture_upload`: `knowledge.capture {upload: {name}, text}` adds
  a file from the person's disk as their own source. Citations name it with
  `origin_kind: "file"`. The engine keeps the name and words, never a path.
- `knowledge.conflict_arose_at`: on `knowledge.read`, each conflict carries
  `arose_at`, when the later of its accounts was first said. It comes from the
  claims' evidence, not from when learning noticed the conflict.
- `knowledge.map_edited_at`: snapshot collections carry `map_edited_at`,
  stamped by `knowledge.topics.update`.
- `knowledge.exclusions`: `knowledge.exclude {chat, exclude}` returns
  `{excluded}`, and the snapshot carries `excluded_chats`. Learning never
  lists an excluded chat from the next pass on. Text already learned from it
  stays until the person removes it. Only the person marks a chat as
  excluded.
- `access_model_providers`: on `factory.access_check`, `factory` carries
  `model_providers: string[]`. These are the providers the organization holds
  a model key for, as names only, never a key or its tail. Only a link that
  matched carries them. The list is absent when the organization holds none.
- `spend.ledger_workstream`: `spend.ledger` rows carry `workstream`, the
  project the row's conversation is marked with. A task row uses its root
  conversation. The field is absent when the conversation is unmarked or no
  longer held.
- `spend.report_workstream`: `spend.report` cells carry the same
  `workstream`, so a Project breakdown can group cells by it.
- `factory.week_spent`: `factory.spending` carries `week_spent_usd` for the
  organization's administrators only (on your own computer, for its one operator). It is job spending this UTC week, from Monday, counted the
  same way the weekly limit counts it. The organization keeps a weekly limit
  and per-repository day caps. It has no monthly limit and no per-person caps.
- `search.message_workstream`: `search.all` message hits from personal chats
  carry `workstream`, the chat's project mark. `role` and `tool_name` already
  name the speaker.
- `org.chats_search`: `org.chats.search {factory, workstream, query}` returns
  `{hits: [{chat, title?, seq, kind, by?, at, excerpt}], truncated?}`. It
  searches only the caller's own chats in that project, using person and
  agent turns. Memory expiry is honoured. It reads at most 200 chats and
  returns at most 50 hits. To open a hit, use the existing anchor read
  (`/v1/searchref/workstreams/{id}/agent?chat=&seq=`). Chats that other
  people shared with the caller by name are searched too, and each hit from
  one carries `owner`, the handle that owns the chat.
- `org.chats_around`: `org.chats.around {factory, workstream, chat, seq,
  owner?}` returns `{lines: [{seq, kind, by?, at, text}]}`: the person and
  agent lines around one `org.chats.search` hit (up to two before, the hit,
  one after; text clipped near 600 bytes). It reads only the chats the search
  reads: the caller's own, or with `owner` one that person shared with the
  caller by name. Any other chat is not found. Steps and tool records are never
  in a window, and memory expiry is honoured.
- `skills.personal_file_sizes`: `skills.personal_read` carries
  `file_sizes: {[file]: bytes}`, keyed by the entries in `files`.
- `settings.follow_focus`: `settings.get` carries `follow_focus` (default
  true), and `settings.set` takes it. The desk's notify policy reads it before
  posting a banner.
- `plugins.scope_used_by`: each `plugins.list` row carries
  `scope: "personal"` and `used_by: {chats, folders, last_used_at}`. These
  are recorded from each connector call that passes the standing check, from
  this build on. The field is absent when nothing has used the connector.
- `factory.org_guest_invite`: `factory.org_invite_create` takes
  `guest: true`, which needs at least one project and no team. Invites carry
  `guest`. A guest is not a member and sees only what is shared with them by
  name. The server refuses a guest every route except `/v1/about`, `/v1/me*`,
  `GET /v1/workstreams` and project routes, with "A guest reaches only the
  projects they were invited to."
- `invites.inbox`: `invites.inbox_add {link}` keeps an invite link that
  reached this computer. `invites.inbox` answers `{invites: [{link, added_at,
  access}], open}`, checking each link afresh. `invites.inbox_remove {link}`
  forgets a link here only. `factory.access_decline {caller, link}` ends a
  one-person, unused invite on the server, which then reads `declined`.
  `/v1/about` says `access_decline: true`.
- `roles.skills`: roles carry `skills: string[]` (at most 32 names).
  `roles.create` and `roles.update` take the list, and an update replaces it
  (`[]` clears it). `roles.from_chat` drafts the skills that are on in the
  chat. `roles.start` turns the role's skills on before the first turn and
  skips any that are no longer on this computer.
- `roles.spend`: `roles.spend {id, from, to}` returns `{chats, chats_started,
  records, calls, tokens_in, tokens_out, cost_usd?, unpriced_records}`,
  added up over the chats `roles.start` made from the role plus its crew
  copies. Chats are recorded only from this build on.
- `roles.day_budget`: roles carry `day_budget_usd`. Before each turn, the
  role's chats are checked together against it. Once they have spent the
  budget that local day, the turn is refused with `error_kind: budget` and
  "Role day budget reached · $x of $y". `roles.update` takes it, and 0
  clears it.
- `skills.uses`: `skills.personal_read` carries `uses: {count, recent:
  [{chat, at}]}`. A use is a turn that carried the skill, recorded from this
  build on.
- `org.chat_people`: `org.chat_people {factory, chat}` returns
  `{people: [{handle, name?, avatar_url?, role, owner?}]}`: the chat's owner
  and each person a share or live grant names, team members included, as
  they are now. An org-wide grant adds no one. Only someone who can see the
  chat may ask. Server route: `GET /v1/resources/{kind}/{id}/people`.
- `org.chat_mentions`: `org.chat_mention {factory, chat, message, mentions}`
  tells each named handle once per `message` id that they were named in that
  chat. It answers `{told, already, skipped}`. A person who cannot see the
  chat is skipped, never told. The notice carries `chat`. Server route:
  `POST /v1/resources/chat/{id}/mentions`.
- `agents.entry_message_seq`: local `agents.entries` entries carry
  `message_seq`, the conversation-search row their message was posted as
  (the `seq` in a `search.all` message hit id `chat#seq`). Each posted row
  records the fingerprint of its transcript message. A row is named only when
  the chat's count of messages and rows under that fingerprint agree. Rows
  are recorded from this build on, and appear once the conversation store is
  open.
- `search.message_entry`: `search.all` message hits carry `entry`, the
  `agents.entries` id of the message, for chats this computer holds locally.
- `agents.entries_around`: `agents.entries` takes `around: <entry id>` (not
  with `before`). The page holds that entry, up to half of `limit` entries
  after it, and older entries before it. It is read through the same paging,
  so it carries notices too. The result's `after: true` says newer entries
  follow. An unknown id answers `not_found`.
- `devices.chat_share`: `devices.chat_share {chat, device, watch?, drive?}`
  shares one chat on this computer to a paired computer. Typing implies
  watching, and turning both off removes the share.
  `devices.chat_shares {chat}` answers `{chat, shares: [{device, name, watch,
  drive}], line?}`. A share admits that computer to that chat alone, on the
  relay, even with no computer-wide watch. Its link reads `scoped: true` and
  is never offered the direct road. Opening any other chat is refused.
  Removing the share ends that chat's view. Shares count for nothing while
  remote control is off. Removing the computer forgets its shares.
- `org.teams.limit`: `org.teams.limit {factory, team}` answers `{team,
  week_usd?, revision, start, spent_usd, can_edit}`, readable by the team's
  members and the operator. The week is the UTC week from Monday, and
  `spent_usd` is that week's spend posted to projects the team owns. With
  `set: true, revision`, the operator sets `week_usd` (positive) or clears
  it by leaving it out. Server route: `GET|PUT /v1/teams/{id}/limit`
  (If-Match revision). Wherever a project's budget stops a run, the owning
  team's limit stops it too, once the week's team spend plus the run reaches
  the limit.
- `knowledge.hold_learned`: `knowledge.hold {on}` returns `{on}`, and the
  snapshot carries `hold_learned` ("Changes wait for review"). While it is on,
  each page learning newly writes from chats is listed with `held: true` and
  `review_pending: true`. A held page stays out of search, links and answers
  until `knowledge.review` accepts it. Not right keeps it held. Pages already
  in the Library when the hold is switched on stay published. An accepted page
  that learning later changes stays published and shows `review_pending`.
  Switching the hold off releases every held page.
- `org.library.learning`: `org.library.learning {connection}` returns the
  organization's learning policy `{on, sources, workstreams?,
  workstream_count, review_first, set_by?, set_at?}`
  (`GET /v1/library/learning`). `org.library.learning.set {connection, on,
  sources, workstreams}` replaces it (`PUT`, operator only, 403 otherwise).
  Sources are `chats`, `jobs` and `drive`. Workstreams name whose chats
  learning reads. A private workstream or a person's own space is refused
  (422). Only the operator reads `workstreams`; members read the count.
  Learning is off until the operator opts in. `review_first` is always true:
  every learned page waits for review before anyone reads it.
  The operator's read and set answers carry `inputs: [{source, count}]`, one
  row per admitted source: `chats` counts agent task working conversations in
  the admitted workstreams, `jobs` their Factory jobs, and `drive` is 0 until
  a Drive is connected. A person's own chats and Afi's pane are never counted
  or read. Members never receive `inputs`.
- `knowledge.build_estimate`: `knowledge.build_estimate {}` returns
  `{estimate: true, usd, suggested_cap_usd, model, chats, jobs,
  input_bytes}` before any spend. It counts the saved chats and jobs that
  learning would read, less excluded chats, priced at the Library model's
  rates. `usd` is an estimate, not a bill. `knowledge.build {cap_usd}` starts a
  build that stops before any model call once it has spent `cap_usd` from the
  start of the build. The snapshot's `build` carries `cap_usd` and
  `cap_spent_usd` while the cap holds. A capped build that stops reads
  `phase: "failed"` with an error naming the cap. The cap ends when the build
  finishes, and a `knowledge.build` without a cap clears it.
- `skills.draft`: `skills.draft.estimate {chat?, brief?, model?}` prices one
  model request that drafts a SKILL.md from one of the person's chats (their
  words and the agent's answers, newest 24000 bytes, no tool output) and/or a
  brief. It answers the `roles.build.estimate` shape: `{id, model,
  input_tokens, max_output_tokens, estimated_usd?, expires_at?}`.
  `skills.draft {estimate, approve: true}` spends that estimate once, on the
  same route at no higher price, within the day's limit. It answers
  `{draft: {name, description, markdown}, model, served_model?, usage}`. The
  draft is unsaved; `skills.create` saves it. A blank skill needs no model:
  `skills.create` with the person's own name, description and markdown. An
  estimate drafts only its own kind: a role estimate cannot draft a skill.
- `skills.personal_scope`: `skills.catalog` rows carry `new_chats` and
  `scripts` (`"ask"` or `"disabled"`). `skills.personal_scope_set {name,
  new_chats, scripts}` returns the row. `new_chats` attaches the skill to
  every new chat before its first message, and a chat can still take it off.
  Chats that already hold a message keep their skills. `scripts: "disabled"`
  tells the agent, with the skill, never to run scripts from the skill's
  folder. This is an instruction; the shell tool does not block it yet.
  `"ask"` leaves the skill's scripts under the chat's approval posture.
  Activation by roles is `roles` work (L07 role skills).
- `org.access.asks`: a sealed reference can ask for access.
  `org.access.ask {connection, kind, id, note?}` (`POST /v1/access/asks`)
  always answers `{sent: true}`, whether the item exists, is already readable
  or is sealed. Only an ask for a real sealed item is kept, at most 50 open
  asks per person, and asking again refreshes the note. `org.access.asks
  {connection}` returns `{for_you: [{id, kind, resource, title, by, by_name?,
  note?, at}], mine: [{id, kind, resource, at}]}`. `for_you` lists the asks
  for items the caller may share, with their titles. `mine` lists the
  caller's own asks, by kind and id only. `org.access.ask_close {connection,
  ask}` lets the asker withdraw or a sharer close an ask (404 to anyone else).
  Access is granted through the existing grants route. A person's own space
  is never asked for.
- `links.unfurl_local`: `links.unfurl_local {url, consent_site}` previews a
  link in a Personal chat. It answers the organization preview shape
  `{resolved_url, provider_key, title, description, metadata: {site}}`. This
  computer fetches the page only when `consent_site` is the URL's exact host.
  The fetch uses the organization route's guards: HTTPS, public addresses
  only, same-host redirects (at most four), and 256 KiB of the page head.
  Refusals: bad URL `bad_params`, site not allowed `forbidden`, no preview
  `engine`. A dismissed Personal preview is the desk's own state.
- `org.library.learning` with Drive: the operator connects their own Google
  Drive read-only through the Afi source connect flow (`source: "drive"`,
  scope `drive.readonly`). They then name one folder:
  `org.library.learning.set {…, sources: [..., "drive"], drive_folder}`. The
  server checks that the operator's grant can read that folder. Otherwise it
  answers 422, as it does when the folder is missing. The operator reads
  `drive_folder` and `drive_name`; members read `drive_connected`. The
  `drive` input counts the folder's files, up to 1000, through the grant. It
  counts 0 when Drive cannot be read at the moment.
- `org.library.review`: a page that the organization's learning writes is
  held. Only the operator sees it: it is listed with `learned: true,
  review_pending: true`, and `pending` counts it. To everyone else (list, get,
  links, collections, recall, search, agent Library door) it does not exist,
  and patch/delete answer 404. `org.library.review {connection, page,
  decision: "accepted"|"not_right"}` (`POST /v1/library/{page}/review`,
  operator only, 403 otherwise). `accepted` publishes the page to everyone
  and records `reviewed_by`. It answers the page. `not_right` drops the page
  so it never reaches the Library, and answers `{dropped: true}`. A page that
  is not waiting for review answers 404.
- `skills.personal_scope_set {scripts: "disabled"}` is now enforced. The
  agent's shell refuses any command that names that skill's folder by its
  absolute, resolved, `~/`, `$HOME/` or workspace-relative path. The refusal
  is a tool error that says the person turned scripts off. Other commands run
  unchanged. No new method or hello flag.
- `org.library.learning.run`: the organization's learning run. It is
  operator only (403 otherwise) and spends nothing without an approved quote.
  `org.library.learning.quote {connection}` (`POST
  /v1/library/learning/quote`) reads the admitted inputs. Chats are agent
  task conversations in the admitted shared workstreams, jobs are their
  Factory job tasks, and drive is the policy folder's text files. It answers
  `{id, model, calls, input_bytes, call_usd, total_usd, estimate: true,
  expires_at}`. Inputs are packed into chunks of at most 12,000 bytes, with
  at most 50 calls. Each call is priced at the full chunk in and 2,048 tokens
  out with the organization's Afi model and key. Learning off, no model route
  or nothing to read answers 409. `org.library.learning.run {connection,
  quote, cap_usd}` (`POST /v1/library/learning/run`) approves the quote. It
  is valid for 24 hours, only under the same policy and over the same inputs;
  otherwise it answers 409. `cap_usd` must cover one call and be at most
  $10,000 (422 otherwise). A Factory at its weekly limit answers 402. The run
  answers 202 with the run row `{model, cap_usd, spent_usd, calls,
  calls_total, pages, state: running|done|stopped, reason?, by, started_at,
  finished_at?}`. It never makes a call that could pass the cap
  (`cap_reached`). It stops on a receipt over the quote margin (`overrun`),
  on an unconfirmed receipt (`unconfirmed_receipt`, charged as a full call)
  and on a model error. A restart stops it as `interrupted`. Every page it
  writes is held (`org.library.review`); a held page with the same title is
  rewritten. The operator's `org.library.learning` also carries `quote?` and
  `run?`.
- `org.teams.rules`: rules bound to a team. `org.teams.rules_get {connection,
  team}` (`GET /v1/teams/{id}/rules`) is for team members and the operator;
  anyone else gets 403. It answers `{team, monthly_limit_usd?,
  library_collection?, revision, set_by?, set_at?, month_spent_usd,
  can_edit}`. `org.teams.rules_set {connection, team, revision,
  monthly_limit_usd?, library_collection?}` (`PUT`, If-Match `revision`) is
  operator only. A limit is $0 to $10,000 and the collection must already
  have pages (422 otherwise). A stale revision answers 409. The limit is
  enforced wherever a project's own monthly cap is: once the team's projects
  together reach it this UTC month, new paid work in any of them answers 402
  "This team has reached its monthly spending limit." The collection fences
  the team's project agents' `org_library` reads to pages in that
  collection. A page added from a team project with no folder chosen is
  filed there. The team's repository stays its resource policy
  (`org.teams.resources_set {allowed: {repos: [...]}}`, already enforced).
- `hello.methods`: the hello line carries `methods` with every request
  method the engine's wire answers, sorted. A method whose capability the
  running engine lacks still answers, with `unsupported`. `features` stays
  the opt-in signal. The desk can read engine availability, including the
  factory estimators, from the handshake. Its own local core RPCs and its
  design audit counts are desk data.
- `org.invites.suggestions`: suggests people to invite from the operator's
  own Slack member list. The operator connects it read only through the Afi
  source connect flow (`source: "slack_people"`, Slack user scopes
  `users:read,users:read.email`). This is separate from the `slack` search
  grant, so that consent is unchanged. `org.invites.suggestions
  {connection}` (`GET /v1/invites/suggestions`) is operator only. It answers
  `{connected, suggestions: [{slack_id, name, email, title?,
  member_named?}]}`, sorted by name, at most 200. Bots, app users,
  deactivated accounts, people without an email and anyone holding an open
  invite are left out. `member_named` flags a name a member already uses.
  Nothing is sent; the operator invites through `factory.org_invite` as
  before. An unreadable grant answers 502.
- `org.canvas.writer`: the organization Writer binding for a Doc.
  `org.canvas.writer {connection, id}` (`GET /v1/canvases/{id}/writer`)
  answers only to someone who may edit that exact canvas. Anyone else is
  refused exactly as an edit would be (403 or 404). It answers `{canvas,
  editable: true, writer?: {agent, name}, draft}`. `writer` is the
  organization roster's agent named Writer, when there is one. `draft` is an
  unsent composer line. Nothing is granted or sent: the Writer edits through
  the caller's own chat, with the caller's own edit right.

## Work lane engine additions (Design 2)

Task repository (hello `task_repo`, EW7). Every organization task read
(`factory.org_workstream_tasks`, `factory.org_work_home_get`, overview) carries
`repo` ("owner/name") when a Factory job does the task: the job a task stands
for, or the job named by `done_by.job`. It is filled on read and never stored.
`factory.org_work_home_get` lists every task of every open project the caller is
in, unpaged; `truncated` stays absent, so the desk may count alternatives
(another repository, another date range over `created_at`, `updated_at` or
`done_at`) from the rows it holds.

Hidden-chat count (hello `chat_hidden_count`, P07). A workstream's chat list
(`GET /v1/workstreams/{id}/chats`) carries `hidden`: how many other people's
chats in it the caller may not view. It is a number only, never a title, owner
or time; 0 in a space and for an agent or bot caller.

Coding chat filed in a project (hello `org_coding_chat_project`).
`factory.org_hosted_file {id: "hs_…", project}` (`POST
/v1/hosted/sessions/{id}/project`) files a coding chat in a project, and
`project: ""` takes it out (`project` is required); `factory.org_hosted_project {id}` (`GET` on the same
path) reads it. Both answer `{id, project}`; the read needs a view of the chat
itself (operator metadata access is not enough) and names only a project the
caller can see. Filing is a link: the chat's own access, shares and sandbox are
unchanged. It needs what starting a project chat there needs (signed in, the
project visible or 404, edit on it or 403, not archived, not a person's space)
plus managing the chat (403 for a viewer); a bot cannot file. The project's
chat list then carries `coding: [{id, title, owner, owner_name?, state?,
last_activity?}]`, only the coding chats the caller may view under each chat's
own access, absent when there are none. Deleting the chat drops its link.

The link is the one record of the project a hosted chat is in, and every door
reads and writes it. `agents.create {org, workstream}` (`POST
/v1/hosted/sessions?workstream=`, hello `agents.hosted.project`) starts a chat
already filed, asking of the project what filing asks before anything is made;
`factory.org_move {kind: "session", id: "hs_…", to}` files one under the same
rule as `factory.org_hosted_file`, with the same refusals. After any of the
three, `factory.org_hosted_project`, `hosted.workstream` on the chat's
`agents.hosted_list` row (own or shared), `parent` on `factory.org_resource
{kind: "session"}` and the project's `coding` rows all name the same project,
each only to a reader who holds a view of the chat itself and can see the
project. Only `factory.org_hosted_file {project: ""}` takes a chat out; a move
always names where to. The chat's registry row never takes the project as a
parent, so nothing of the chat changes with it: its audience and shares, its
conversation and files, the Git identity it pushes with and the monthly limit
its spending counts against stay its owner's, and a project removed for good
leaves the chats filed in it in place, filed nowhere. An organization's server
that keeps the record lists `org_coding_chat_project` in `GET /v1/features`.

Who pays for a chat (hello `org_chat_payer`, and the same word in the
organization's `GET /v1/features`). `factory.org_chat_payer {project?, coding?,
chat?}` (`GET /v1/me/chat-payer`) answers, before anyone types, `{kind:
"project"|"coding", model?, key: "org"|"own", limit?: {of: "you"|"project",
limit_usd, spent_usd, month, at_limit}, cannot?, admins}`. A project chat
always spends the organization's key, against the caller's own monthly limit
in their space or the project's limit when it has one. A chat on the
organization's server (`coding: true`) spends its owner's own stored model
key when they keep one (`own`, also when that key cannot be opened: the chat
pauses and never falls back) and the organization's otherwise; either way it
counts against its owner's monthly limit, the chat's own limit and the
organization's cap, in that order, and `cannot` is the sentence the model door
would refuse with now. Whoever else sends a message in a shared chat spends
its owner's key and limit, so an existing chat is answered to its owner alone
(`not_found` to anyone else). `admins` are the handles of who can raise the
limit named, the caller left out: the operator for a person's own monthly
limit, which only the operator sets; for a project's limit, the project's owner
and the operator when the policy lets the operator edit the project. The
organization's cap and spend are never in the answer.

Task archive (hello `workstream_task_archive`, W02).
`factory.org_workstream_task_update {ws, id, rev, archived: true|false}` archives
or restores one task. Only the task's owner (anyone with edit when it is
Everyone's) may, and only a finished task is archived: `done`, `wont_do`,
`stopped`, `failed`, `interrupted` or `no_report`. Archiving keeps the task, its
thread and results and stamps `archived_at`; restoring clears it. Each adds a
`state` thread line ("Archived", "Restored from the archive"). Bulk archive is
one update per selected task; offer it when every selected task is finished and
the caller owns each.

Library heads: links and last run (hello `knowledge.heads_links`; L02, L05, EL3).
`knowledge.snapshot` page heads carry `links`, the page's outgoing link count
(the Pages table's "🔗 2 · Conflict"). `build.finished_at` is when learning last
finished a run, absent before the first; `build.next_run_at` and `build.chats`
already give EL3's next run and chats.

Library heads: when learned (hello `knowledge.learned_at`, L05).
`knowledge.snapshot` page heads carry `learned_at`: the newest moment a chat
said something the page was learned from (the latest timestamp on its chat
evidence), for "learned 40m ago" on a pending change. It is absent when nothing
was learned into the page or its chat evidence has no time. It is when the
chat said it, not when the learning pass ran; `build.finished_at` is the
latter.

Organization skill rows: description and uses (hello `skills.org_catalog_uses`,
L08). Each `skills.org_catalog` row carries `description` (SKILL.md's
frontmatter description) and `uses`, how many of the caller's own chat turns
ran the listed revision. Another member's uses are never counted.

Personal skill use (hello `skills.personal_usage`; L08, L09). The engine keeps
which skills each chat turn carried in the profile. `skills.catalog` rows carry
`uses` (turns in all), `uses_month` (this calendar month) and `last_used`.

| method | in | out |
|---|---|---|
| `skills.read` | `{name}` | `{name, description, source, plugin?, warning?, uses, uses_month, last_used?, skill_md, version?, files: [{path, size}], recent: [{at, chat?}]}` |

`skills.read` reads the winning folder for a Personal skill's name: its
SKILL.md, the frontmatter `version` (or `metadata.version`), up to 200 files
with sizes, and the ten newest turns that carried it. `not_found` when no
Personal skill has that name. Make a copy is `skills.create` from this read.

Task branch facts (hello `tasks.branch_facts`, W06). A task carries
`base_branch` (the branch its branch was cut from and lands on); the computer
it runs on is `runs_on {name, here?}` under hello `tasks.runs_on`. A `tasks.get` page also
carries `task.commits`, the commits its branch made since it was cut, and each
`files` row gains `change` (`added`, `changed`, `moved`, `deleted`) and, for a
moved file, `old_path`, with `add`/`del` from the same git read. These are read
from git when the page is read and never stored; each is absent when unknown.

Library source titles (hello `knowledge.source_titles`, L01). `knowledge.read`
`sources[key]` entries carry `title`, the source chat's title, when this app
holds the chat. A Personal source's speaker stays `role` (you or the agent):
Personal has no handles. A file source already resolves through
`knowledge.source` to `{file: {workstream, id, name}}`.

Library chat lessons (hello `knowledge.session_lessons`, L05).

| method | params | result |
|---|---|---|
| `knowledge.session_lessons` | `{session}` | `[{page, title, claim, text, ts?}]`: every published claim whose evidence cites that chat, across all pages, sorted by page then claim |

Relay storage meter (hello `sync.storage_bytes`). `sync.get` `sync.storage`
gains `used_bytes` and `limit_bytes`: the relay's last stats answer
(`stored_bytes`, `limit_bytes`) for this account, saved with the storage
reading. Either is absent when the relay never reported it; the desk shows
"1.2 of 5 GB" only when both are present.

Sign-in OS (hello `org_session_os`). Rows of `GET /v1/me/sessions` and
`factory.org_person_sessions` carry `os` (macos, windows, linux, ios, android,
chromeos) read from the device label captured at sign-in; absent when the
label does not say. Person session `kind` is now `app` (the codeaf app),
`web` (a browser) or `other`. The app's factory client sends
`User-Agent: codeaf-app (<GOOS>)`, so "macOS app" reads from `kind` + `os`.


Role versions (hello `roles.history`, L07). A role carries `version` (from 1;
absent on a role saved before versions were kept, which reads as 1) and
`history: [{version, name, instructions, model?, effort?, posture?, folder?,
budget_usd?, skills?, at}]`, oldest first, the newest 20 kept: each entry is the
role as it was until a `roles.update` that changed its name, instructions,
model or setup replaced it at `at`. A change that moves nothing keeps no
version.

Role change reasons (hello `roles.history_reason`, L07). `roles.update` takes
`reason` (trimmed, at most 200 bytes; longer is `bad_params` and nothing is
saved). It is kept on the `history[]` entry that change replaced, as
`reason` (absent when none was given), so an entry reads "changed at `at`
because `reason`". The update reply carries the new version and the history entry.

Chats a role ran (hello `roles.chats`, L06/L07). `roles.list` and
`roles.catalog` rows carry `chats: [{agent, at}]`, newest last: every chat
`roles.start` began from that role on this computer, the newest 200 kept.
Crew members carrying it stay `copies`. A role started from an organization's
shared roles is not counted here.

Role from a chat (hello `roles.build_from_chat`, EL4). `roles.build.estimate`
takes `chat` beside `brief` (which may then be empty): the chat's person and
agent words, newest 24000 bytes, go to the model with the brief. The estimate
prices that whole prompt and `roles.build {estimate, approve}` spends only
after the person approves it, as before. A chat this computer does not hold
answers `not_found`.

Task sent back (hello `task_sent_back`, K3n). An organization task sent back
from done to up next carries `sent_back: {by: {id, name}, why?}`: `by.id` is
the sender's handle (or the doer's id when an agent sent it back), and `why`
is the reason they gave. `state_reason` keeps the same words as text. It is
cleared when the task moves on from up next.

Afi read rows (hello `afi_read_rows`, A07). An `agent` line of the workstream
agent's conversation carries `read: [{kind, id, title}]`, the tasks, files,
decisions and workstreams its tools read since its previous reply in that turn
(at most 64 a line; the rest ride the next). The union over the conversation
is its "Read N" list beside "Made here".
- Hello `factory.repo_models` adds `repo_models` (lowercase owner/repo to a
  model id) to the Factory spending read and set. A repository's model replaces
  `default_model` for that repository's jobs when they start. A set replaces the
  map, and null clears it. Every value must be a model id. The operator-only
  rule and `expect` apply as they do for `default_model`.

Factory activity by kind (hello `factory.activity_kind`, F07).
`factory.activity {factory, since?, limit?, kind?}` keeps only events whose
kind or verb is `kind`. The routing page's "Changes to the rules" is
`kind: "routes_changed"` (who, when, "N rules"). "Tested on last 40" is
`factory.routes_test {rules, limit: 40}`, run on demand and not stored; "The
AI's questions" are the rules' own `match.ask` in `factory.routes`.

Source logs (hello `factory.source_log`, F06).

| method | params | result |
|---|---|---|
| `factory.source_log` | `{source}` | `{source, reads: [{at, ok, found, filed, error?}], writes: [{at, item, job?, ok, error?}], week: {reads, failed_reads, found, filed, wrote, failed_writes}}` |

`GET /v1/sources/{name}/log`, operator only. Each source (`github`, `jira`,
an inbox trigger's name) keeps its newest 50 reads and 50 write-backs (a
comment on the item a job came from); `week` counts them since Monday 00:00
UTC. Errors were redacted when kept.

Factory outbox (hello `factory.outbox`, EF6).

| method | params | result |
|---|---|---|
| `factory.outbox_add` | `{answer: FactoryJobAnswerParams}` | `{id, at, answer, state, tries, last_tried?, error?}` |
| `factory.outbox` | `{factory?}` | `{items: [same]}` |
| `factory.outbox_drop` | `{id}` | `{}` |

While a factory answers `unreachable`, the desk keeps a job answer with
`factory.outbox_add` instead of losing it. The engine saves it on this computer
and every 30 seconds sends waiting answers, oldest first, stopping at a factory
that still does not answer so its replies keep their order. A sent answer
leaves the outbox. An answer carries its `question_id` and `expect`, so a late
send that no longer applies is refused by the factory rather than repeated; it
stays `failed` with the factory's words until `factory.outbox_drop`. At most 100
wait. Reading `factory.outbox` after a restart resumes sending.

Follow changes with actor and subject (hello `follow_change_actor`, A04).
`follows.changes` for a page or document: each `version` row carries `by`
(who kept the version), `subject` (the page's title) and `reason`. For a
project it adds `activity: [{at, by?, verb, detail?}]`, the project's recorded
changes of the last 14 days, newest first, at most 50, filtered exactly as
`factory.activity` filters for this caller. The desk keeps the rows after its
last look ("Sam joined the project", "Priya edited Price table").

Task checks (hello `tasks.checks`, W06). A task carries `checks: [{label,
basis, outcome, runs?: [{command, exit}], seconds?, notes?}]`, each check its
run ran, in the order they finished. `basis` is `run` when the declared
commands were re-run (outcome is their exits: all zero passed) or `reading`
when the checker judged from what it saw (outcome is its verdict). `seconds`
is from the check's creation to its end. Test counts ("14 passed, 3 new") are
not read from command output and are absent.

Organization Library links (hello `org.library.links`, L02). Each
`factory.org_library` page carries `links`: its distinct `[[wiki]]` and
Markdown links. An organization page is kept as its author wrote it and has no
learning state; the Pages table's state column stays Personal-only. Personal
heads carry `links` under `knowledge.heads_links`.

Organization Library folders and review (hello `org.library.folders`, L02).
Each `factory.org_library` page carries `collection?`, `reviewed_by?` and
`reviewed_at?`; the list answers `collections[]`, every collection in use,
sorted. `factory.org_library_set` takes `collection` (a name of at most 80
characters without slashes; `""` unfiles) and `reviewed` (true marks the words
reviewed by the caller, false clears it), changeable people only. A change to
a page's words clears its review. Conflicts between pages are not tracked.
  A set checks every value against `models.list` as it checks the default.
  A non-operator's read keeps only the repositories that the reader may see,
  as it does for caps.
- Hello `factory.repo_daily_alert` adds `repo_daily_alert_pct` (lowercase
  owner/repo to a whole percent, 1 to 99) to the spending read and set. A set
  replaces the map, null clears it, and it is compared under `expect` with the
  period caps. The read also carries `repo_daily_spent_usd`, which is today's
  UTC job spend for each capped repository that the reader may see. It also
  carries `repo_daily_alerting`, which lists the capped repositories whose
  spend has reached their percent of the cap. The factory pushes no
  notification. A client tells the person when a repository appears in
  `repo_daily_alerting`. A percent for a repository without a cap does nothing.

### big-work3 lane w1

Entries for hello words added by lane w1. Append below this line only.

- `org_chat_model`: `factory.org_workstream_chat_new` takes an optional
  `model` (a model id, at most 200 characters, no spaces). The chat keeps
  it. The create answer and each row of `factory.org_workstream_chats`
  carry `model`, absent when the chat runs on the server's model. Every
  turn in that chat asks for that model. The server's model route rules
  and price check still decide whether the turn may run on it; a model
  they refuse fails the turn with a sentence, and nothing is spent. An
  approved quote keeps the model it was approved on.
- `factory.rules_at_budget_leased`: the factory's rule `at_budget` `stop`
  also stops jobs on leased runners. A runner's report that parks its job
  on the cap question, or a runner looking for work that finds a queued job
  already past its budget, stops the job instead: its log says
  `budget of $1 reached · job total $1.50 · stopped by the factory's rule`,
  it is back in Backlog, stopped, with no cap question, and the runner's
  lease ends as a person's Stop ends it (the runner lets go). Without this
  word, jobs on leased runners still ask.
- `factory.job_team_request`: a job that a routing rule's `team` sent as a
  request (hello `factory.route_team`) carries `team_request {team, ws,
  task, at}`: the team, its intake workstream, the task made there and when.
  It is absent on any other job. It appears on every job read and follows
  the same visibility rules as the job. Opening the workstream or task still
  checks the caller's own access there.
- `factory.job_team_request_name`: `team_request` on `GET /v1/queue` rows
  and `GET /v1/jobs/{id}` also carries `team_name`, the team's display name
  read from the organization's teams at read time (one teams read per list).
  It is absent when the team has since been deleted. Team names are already
  readable by every member (`GET /v1/teams`), so the name reveals nothing
  more than the caller could read.
Under hello `roles.from_chat`, `roles.from_chat {chat}` answers an unsaved
role draft in the `roles.create` shape. It copies the chat's title as the
name, and its model, effort, approval posture and folder. Nothing is saved and
no model is asked. The person writes the instructions and saves the draft with
`roles.create`.

Under hello `roles.from_chat_setup`, the draft also carries `skills` and
`budget_usd`. `skills` are the skills attached to the chat now, at most 32,
with no repeats. `budget_usd` is the chat's own set per-chat limit. A raise
for today is not copied. A chat that only inherits a limit drafts no
`budget_usd`. When the chat cannot carry skills, `skills` is left out.
- `org_setup_feed`: `factory.org_setup_feed {connection, since?}` reads
  `GET /v1/org/setup-feed?since=T` (RFC3339; 30 days back when absent). It
  answers `{items: [{by, at, kind, subject_id, subject_name?, count, words}]}`,
  newest first, at most 20: who set up what in the organization, read from
  the organization's record. `kind` is `team` (made a team), `project`
  (started or imported a project), `crew` (added agents to a project),
  `library` (wrote Library pages; `subject_id` `library`), `rule` (changed the
  factory's rules, routing, spending or org policy, `subject_id` `factory`, or
  a project's go-aheads) or `pipeline` (added pipelines to the pipeline
  library; `subject_id` `pipeline-library`). One line per person, kind, thing
  and action, with `count` and `at` the newest. `words` say what was done
  without the person: "made the Platform team", "added 3 agents to Q1
  launch", "wrote 14 Library pages". Readers and filters are the record's
  own (`GET /v1/activity`): a change to a project the caller may not see is
  left out, and so is a team, project or page since removed. Replacing the
  pipeline library now records `pipelines_changed` "changed pipelines" with
  detail `added a, b; removed c` (operator).
- `org_setup_feed_organization`: the organization's own set-up now reaches
  its record (`settings_changed` "set the organization up", "set the
  organization up by hand", "named the organization", "described the
  organization"; `spending_changed` "set organization monthly cap"; before,
  the record refused these verbs and they were lost). `factory.org_setup_feed`
  answers them as `kind` `organization` (`subject_id` `factory`,
  `subject_name` `Organization`, `words` the verb) and the monthly cap as a
  `rule` line. Moving files between projects now records "moved files out"
  (detail `to <id>: <file ids>`) and "received files" (detail `from <id>:
  ...` when every file came), not a verb carrying the project id. Readers are
  unchanged.

### big-work3 lane w2

Entries for hello words added by lane w2. Append below this line only.

- Hello `order_team_work`. A standing order's run in a team-owned project gets
  one more read on Afi's workstream pages tool: `ask: "team_work"`. It answers
  `{looking_at, team, workstreams: [{id, name, purpose, tasks}]}`. It lists only
  the projects the team owns or is shared on. Each one must also be visible to
  both the order's maker and the person who started the run. Private, archived
  and personal-space projects are left out. It is read-only. Other runs and
  chats do not get it. No wire method changes.
- Hello `afi_planning_chat_model`. `POST /v1/workstreams/{id}/agent/planning-quote`
  with `chat` naming a chat made on a model (`org_chat_model`) prices the quote
  on that chat's model, and the answer's `model` is it. The approved turn runs
  on it. Otherwise the quote uses the person's planning model as before, and
  `409 Choose a planning model first` comes back when neither is set. The quote
  is still shown and approved before any spend. No shape changes.
- Hello `org_team_order_runs`. `factory.team_order_runs {connection, team,
  limit?}` reads `GET /v1/teams/{id}/order-runs?limit=N` (1 to 100, 20 when
  absent). It answers `{team, orders, runs}`. `orders` are the standing orders
  (the `factory.org_workstream_orders` row shape) kept in the projects the team
  owns or is shared on. `runs` are their newest runs, newest first: `[{ws,
  ws_name, order_id, order_title, run, task, title, state, created_at,
  done_at?}]`, one per run's task, read and answered through the task methods.
  Only the team's members and the operator read it (403 for anyone else and
  for agent calls; 404 for an unknown team). Each project must also be one the
  caller may see; private, archived and personal-space projects and hidden
  tasks are left out. It is read-only.
- Hello `crew_report_to`: every crew on `crews.list` and `crews.get` carries
  `report_to: {kind, id?, name?}`, where its closing report goes. Today `kind`
  is always `inbox` and `name` is `you`: a closing report is a decision on the
  person, asked on the crew's manager. `id` is the closing report (decision
  packet) that closed the crew, the same string as `report`; it is absent
  until a report has closed it, and on a crew disbanded by hand. It is
  read-only; the engine has no other destination to set.

### big-work3 lane w3

Entries for hello words added by lane w3. Append below this line only.
- Hello `org_team_intake_lead`: `factory.team_intake_set` (`PUT
  /v1/teams/{id}/intake`) also answers the signed-in person who is that team's
  `lead`, for that team only; anyone else, an agent or a worker, gets 403. The
  operator still sets any team's intake. Naming no lead (`factory.team_lead_set`
  with `""`) or removing the lead from the team takes the grant back; the lead is
  checked again as the change saves. Every intake change lands in the record as
  `team_changed` "set team intake" with the person who made it; a lead's reads
  "as team lead" and is not marked operator. "set team lead" now lands too. Every
  other team change stays operator only.
- Hello `factory.rules_set_stopped_jobs`: a `factory.rules_set` (`PUT
  /v1/rules`) that turns `at_budget` to `stop` also stops, in the same request,
  every job already waiting on the cap question, as the rule stops a job that
  reaches its budget: back in Backlog as a person's Stop, no question, log line
  "budget of $N reached · job total $M · stopped by the factory's rule", and a
  runner still holding it let go as stopped. The reply then carries
  `stopped_jobs` (0 included); a save that leaves the word as it was, or sets
  ask, carries none. Only the operator's save does this; the rules are saved
  even if the settle fails, and a job it missed is stopped on its next report
  or pull.

### big-work3 lane w4

Entries for hello words added by lane w4. Append below this line only.
- Hello `factory.pipeline_step_stats`: `factory.pipeline` may carry
  `pipeline.step_stats_days` (30) and `pipeline.step_stats: [{step, runs,
  passed, failed, cost_usd, median_ms?}]`, sorted by step name. A run is one
  of that step's records on this repository's jobs the caller may see that
  ended done or failed in the last 30 days; skipped and running steps are not
  counted. `passed` counts done, `failed` counts failed, `cost_usd` sums their
  spend and `median_ms` is the median length of a run's latest round (absent
  when none kept its start). A factory that predates it leaves both absent;
  an empty window leaves `step_stats` absent beside `step_stats_days`.
- `settings.models.role_results`: `settings.models.get` `roles.planner` and
  `roles.checker` carry `checked_results {passed, sample}` beside the
  worker's. Each counts the checked tasks a model planned or checked. Each
  task result now records its planner and checker model, when one model did
  each. Older results count for the worker only. A role with no checked task
  has no `checked_results`.
- `settings.models.provider_facts`: `settings.models.get` `providers[]` carry
  `catalog_count` and `source`. `catalog_count` is how many models the
  provider offers in the shared catalogue, including image, speech and
  embedding models. `model_count` stays the ones a task role can use.
  `source {owner, via, label?}` says whose key connects the provider:
  - `owner` is always `you`: every key this engine holds is the person's
    own. An organization's keys live on its server.
  - `via` is `app` (the desktop's keychain), `profile`, `env` or `sign_in`
    (a plan, not a key).
  - `label` names the environment variable or the plan, when there is one.
  - The key itself is never sent. `source` is absent when a provider has no
    key.
- Hello `org_chat_run_on`: `factory.org_workstream_chat_new` takes an optional
  `run_on`: `"server"` (the same as leaving it out) or `"runner:<id>"`, where
  `<id>` is the `id` of one of the caller's own runners as `GET /v1/runners`
  answers them. The chat keeps it, and the create answer and each row of
  `factory.org_workstream_chats` carry `run_on: "runner:<id>"`; it is absent
  for a chat on the server. Any other spelling, a runner that is not
  registered, or someone else's runner answers `bad_params` (422). A
  project whose agent read scope restricts its sources answers 409
  `Project agent read scopes require server-run agents.`, as a driver's hand
  does. The chat's sharing, the workstream's budget and the space's limit are
  unchanged.
  The server never answers a chat with `run_on`: `factory.org_workstream_agent`
  with that `chat` reads `can_talk: false` and `cannot: "This chat runs on your
  computer. Open it there to talk to it."`; `factory.org_workstream_agent_send`,
  a planning quote and a task comment turn in it answer `conflict` with that
  sentence, and making it always on or bringing helpers answers 409. No turn
  runs on the server, so nothing is spent on the organization's key for it.
  A computer runs such a chat only while `cannot` is exactly that sentence:
  once the project (or a parent) gains an agent read scope, `cannot` reads
  `Project agent read scopes require server-run agents.` instead, and moving
  a `run_on` chat into a read-scoped project answers 409 with that sentence.
- Hello `org_chat_parts`: each row of `factory.org_workstream_chats` may carry
  `parts: [{part, model}]`, the model each part of the chat uses as the server
  would run it now. `answer` is what its turns run on: the chat's own model
  (`org_chat_model`), else the server's one model while it runs agents (the
  same model `factory.org_agents` rows name). `planning` is what a planning
  quote prices and runs on: the chat's own model, else the caller's planning
  model; it is absent when neither is set. A chat with `run_on` names only its
  own model. A part with no model is left out, and `parts` is absent when no
  part has one. A server chat keeps no git branch (it works in the
  workstream's files), so rows carry no branch.
- Hello `org_chat_run_on_caps`: for a chat with `run_on` whose `cannot` is
  the runs-on-your-computer sentence, `factory.org_workstream_agent` also
  answers `local_cannot`: what still stops a turn on that computer, `""` when
  nothing does. It is the project's archive or pause, the space's monthly
  limit, the workstream's budget, the project's monthly cap or the
  organization's monthly cap, each in the pane's own words; the
  organization's model key and runner choice are left out, since that
  computer uses neither. It is absent for every other chat (and whenever
  `cannot` reads anything else), so a computer that does not see it does not
  run the turn.
- Hello `org_chat_local_turns` (announced once local turns run end to end,
  spend posted included; the desk shows "This computer" only then):
  `factory.org_chat_local_send {connection, id,
  chat, text, approval?, workspace?, steer?}` runs one turn of a `run_on` chat on this engine,
  with the person's own model key and the chat's `model` (this computer's
  default when the chat names none). Before every quote and every run the
  engine reads the chat from `factory.org_workstream_chats` and its pane from
  `factory.org_workstream_agent`, and runs nothing unless the chat's `run_on`
  is `runner:<this computer's runner id>`, `cannot` is exactly `This chat
  runs on your computer. Open it there to talk to it.` and `local_cannot`
  (`org_chat_run_on_caps`) is present and `""`; otherwise it answers
  `conflict` with the server's sentence (a missing `local_cannot` asks to
  update the server). Without `approval` it answers `{estimate: {usd,
  approval, expires_at}}`, priced as `chats.start` prices a first turn (an
  OpenRouter model with an enforceable ceiling); the same message with that
  approval, within two minutes and once, answers `{agent}`: the local agent
  the chat's turns run in, kept per chat, so the conversation's lines stay
  on this computer. A higher price at run time answers `conflict` (get a new
  estimate), and the turn is held to the estimate by the provider's quote
  ceiling; an approval is never let through twice. What the turn spends is
  posted as each model call settles, through `POST
  /v1/workstreams/{id}/spend` (`factory.org_workstream_spend`) in the
  caller's name with `chat` and `Idempotency-Key: <approval>-<n>`, retried
  under the same key, so the workstream's budget, the space's limit and the
  monthly caps count it. A chat's agent runs here only when it is the
  reader's own or one on the organization's list. Any other agent shared into
  the project, one whose instructions an operator may read included, keeps its
  instructions on the server, so its chat answers `local_cannot` (and the
  engine `conflict`) "This chat’s agent is someone else’s, and its
  instructions stay on the organization’s server. Start a chat on the server
  with it, or choose your own agent or one on the organization’s list for a
  chat on your computer."; the engine also refuses with those words an agent
  whose instructions the server did not send it. A chat whose agent was
  deleted answers `local_cannot` (and the engine `conflict`, even from a
  server that does not say so: its row names the agent "An agent that was
  deleted" with no handle) "This chat’s agent was deleted. Start a new chat to
  keep working."
- Hello `org_chat_local_workspace` (announced beside `org_chat_local_turns`):
  a NEW CHAT RUNS IN THE PROJECT FOLDER ITS FIRST SEND NAMES. `workspace` is
  an absolute folder on this computer. A new chat's send without one (a desk
  older than this word sends none) runs in the folder a newer desk proposes
  for the chat's project, made private if it is missing:
  `<home>/WorkAF/Projects/Project-<16 hex>`, the hex being the start of the
  sha256 of the JSON pair `[scope, project id]`, where scope is the JSON
  triple `[the window's home key, the connection, the signed-in handle]`
  (crates/core's project_folder.rs, the window's state/projectFolder.ts); a
  chat whose project cannot be named so (no signed-in handle) runs in
  `<home>/WorkAF/Projects/Chat-<16 hex>`, its own. No folder on that way may
  be a link, so it is never the home folder; one that is answers `conflict`
  and nothing runs. A send that names a folder refuses
  the home folder, a disk's root, a disk mounted on a folder of its own
  (`/Volumes/<disk>`, `/mnt/<disk>`: its device is not its parent's), the
  folder home folders are in, any folder that holds the home folder (one of
  its parents, or macOS's `/System/Volumes/Data`, which holds it under
  another name), a system top-level folder (`/Applications`, `/Library`,
  `/System`, `/System/Volumes`, `/Users`, `/Volumes`, `/private`, `/bin`,
  `/etc`, `/home`, `/opt`, `/tmp`, `/usr`, `/var` and the like) or a link to
  one (`conflict` "choose a project folder, not <folder>: it holds far more
  than one project"); a path that is missing
  or a file is `bad_params`. A chat that already runs keeps its folder and
  ignores `workspace`; one kept from before folders were chosen runs in the
  home folder. When a chat's kept folder is gone or is no longer a folder,
  every send answers `folder_missing` "this chat's folder <folder> is missing:
  put it back, or start a new chat in another folder" and nothing runs. An
  estimate answers `workspace` (the folder the turn runs in), `home_folder`
  (true when that is the home folder) and `terms`, an opaque fingerprint of
  what the estimate covers (who is signed in, this computer, the model, the
  folder, the agent's instructions and the key), so a desk shows where the
  turn runs before it is approved. `steer: true` sends `text` into the chat's
  running turn as a correction, held to that turn's approval. It takes no
  `approval`: a steer that carries one, or one for a chat with no turn on this
  computer yet, answers `conflict` "no running turn to steer"; one whose chat's
  turn has ended answers `busy` "nothing is running to steer; send it as a
  message". A desk names a folder and sends `workspace` only where hello says
  `org_chat_local_workspace`. Where hello says only `org_chat_local_turns` (an
  engine from before that word) it still offers a new chat on this computer,
  sends no `workspace` and claims no folder, since that engine runs the chat in
  its own folder as before; while hello's features are still unknown it sends
  nothing.
- Hello `org_chat_run_on_state`: `factory.org_chat_state_set {connection, id,
  chat, state}` (`POST /v1/workstreams/{id}/chats/{chat}/state {state}`) is a
  `run_on` chat's computer saying it is `working` or `idle`. The answer is
  `{state, ttl_s}`: a `working` lasts `ttl_s` seconds (90) unless said again,
  then lapses to `idle`, so a computer that sleeps mid-turn stops reading as
  working. While it lasts, the chat's row in `factory.org_workstream_chats`
  (and others' rows of it, where they may see it) reads `state: "working"`.
  Only the chat's own person may say it (anyone else's call answers 404, as
  the chat is private), a caller who cannot edit the workstream answers 403,
  a chat on the server answers 409, and any other state answers 422. It is
  kept in memory only.

## Method index: later additions

Each method below is served only by an engine that announces the hello
feature named in its row; any other engine answers `unknown_method`. Params
marked `in.OrgConn` carry `{connection, factory?}` as everywhere else.

| method | params | result |
|---|---|---|
| `afi.asks.context` | `{connection, askId}` | `{askId, line?, happened, why, outcomes, sources, since, sinceKnown, model, costUSD, cached, generatedAt}` (hello `ask-context`) |
| `afi.asks.thread` | `{connection, askId}` | `{threadId}`: the thread an ask came from (hello `ask-context`) |
| `devices.chat_share` | `{chat, device, watch?, drive?}` | `{chat, shares, line?}`: who may watch or drive a chat (hello `devices.chat_share`) |
| `devices.chat_shares` | `{chat}` | `{chat, shares, line?}` (hello `devices.chat_share`) |
| `invites.inbox` | `{}` | `{invites, open}`: invite links saved on this computer (hello `invites.inbox`) |
| `invites.inbox_add` | `{link}` | `{link, added_at, access}` (hello `invites.inbox`) |
| `invites.inbox_remove` | `{link}` | `{}` (hello `invites.inbox`) |
| `factory.access_decline` | `{link, caller}` | `FactoryAccess`: declines a saved invite (hello `invites.inbox`) |
| `factory.agentfield_change_trigger` | `{factory, trigger, revision, viewer, remove?, changes?}` | `{factory, connection?}` (hello `factory.agentfield_change_trigger`) |
| `factory.org_chat_local_send` | `{connection, id, chat, text, approval?, workspace?, steer?}` | `{estimate?, agent?, workspace?, home_folder?, terms?}`: a turn of an organization chat run on this computer (hello `org_chat_local_turns`; `workspace` and the folder rules, hello `org_chat_local_workspace`) |
| `factory.org_chat_state_set` | `{connection, id, chat, state}` | `{state, ttl_s?}` (hello `org_chat_run_on_state`) |
| `factory.org_person_role` | `{connection, handle, role}` | the member row; an administrator names a member admin or member (hello `org_person_roles`) |
| `factory.org_recover_owner` | `{factory}` | `Empty` (hello `org_recover_owner`) |
| `factory.org_task_place_transfer` | `in.OrgTaskParams` plus `transfer` | the moved task (hello `org_task_place_transfer`) |
| `factory.repo_branch_prefix_set` | `{connection, repo, prefix}` | `{repo, prefix}` (hello `factory.repo_branch_prefix`) |
| `factory.step_model_estimates` | `{connection, repo, step}` | `{factory, repo, step, models}` (hello `factory.rerun_model_estimate`) |
| `knowledge.build_estimate` | `{}` | `{estimate, usd, suggested_cap_usd, model, chats, jobs, input_bytes}` (hello `knowledge.build_estimate`) |
| `knowledge.exclude` | `{chat, exclude}` | `{excluded}` (hello `knowledge.exclusions`) |
| `knowledge.hold` | `{on}` | `{on}` (hello `knowledge.hold_learned`) |
| `links.unfurl_local` | `{url, consent_site}` | `{resolved_url, provider_key, title, description, metadata}`: a preview made on this computer (hello `links.unfurl_local`) |
| `org.access.ask` | `in.OrgConn` plus the ask | `{sent}` (hello `org.access.asks`) |
| `org.access.ask_close` | `{connection, ask}` | `Empty` (hello `org.access.asks`) |
| `org.access.asks` | `in.OrgConn` | `{for_you, mine}` (hello `org.access.asks`) |
| `org.canvas.writer` | `{connection, id}` | the canvas's writer (hello `org.canvas.writer`) |
| `org.chat_mention` | `{connection, chat, message, mentions}` | `{told, already, skipped}` (hello `org.chat_mentions`) |
| `org.chat_people` | `{connection, chat}` | `{people}`: people addressable in an organization chat (hello `org.chat_people`) |
| `org.chats.around` | `{connection, workstream, chat, seq, owner?}` | `{lines}` around a search hit (hello `org.chats_around`) |
| `org.chats.search` | `{connection, workstream, query}` | `{hits, truncated?}`: the caller's own chats (hello `org.chats_search`) |
| `org.invites.suggestions` | `in.OrgConn` | the people worth inviting (hello `org.invites.suggestions`) |
| `org.library.learning` | `in.OrgConn` | `OrgLearning` (hello `org.library.learning`) |
| `org.library.learning.quote` | `in.OrgConn` | `{id, model, calls, input_bytes, call_usd, total_usd, estimate, expires_at}` (hello `org.library.learning.run`) |
| `org.library.learning.run` | `in.OrgConn` plus the quote to run | `{model, cap_usd, spent_usd, calls, calls_total, pages, state, reason?, by, started_at, finished_at?}` (hello `org.library.learning.run`) |
| `org.library.learning.set` | `in.OrgConn` plus the settings | `OrgLearning` (hello `org.library.learning`) |
| `org.library.review` | `{connection, page}` plus the review | the reviewed page (hello `org.library.review`) |
| `org.teams.limit` | `{connection, team, set?, week_usd?, revision?}` | `{team, week_usd?, revision, start, spent_usd, can_edit}`: a team's weekly limit, enforced (hello `org.teams.limit`) |
| `org.teams.rules_get` | `{connection, team}` | the team's rules (hello `org.teams.rules`) |
| `org.teams.rules_set` | `{connection, team, revision, monthly_limit_usd, library_collection}` | the team's rules (hello `org.teams.rules`) |
| `pictures.quote` | `{workspace?, width, height, n, from_photo}` | `{estimated_usd, max_pictures?}` (hello `pictures.quote`) |
| `roles.from_chat` | `{chat}` | `{name, instructions, model?, …setup}`: a role drafted from a chat (hello `roles.from_chat`) |
| `skills.draft.estimate` | `{chat?, brief?, model?}` | `{id?, model, provider?, input_tokens, max_output_tokens, estimated_usd?, expires_at?}` (hello `skills.draft`) |
| `skills.draft` | `{estimate, approve}` | `{served_model?, draft, model, usage}` (hello `skills.draft`) |
| `skills.personal_scope_set` | `{name, new_chats, scripts}` | the catalog row (hello `skills.personal_scope`) |
