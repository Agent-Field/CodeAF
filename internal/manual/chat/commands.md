# Commands

## ctrl+enter over a slash command — commands run at once

`ctrl+enter` over a `/command` takes plain enter's command action, even while a turn
is running. With no turn running or on the new-chat start page it also acts as plain
enter. A live `/task` tag inside a sentence also keeps plain enter's door. It queues
only non-empty words mid-turn from this conversation's own composer, with no live
send-door tag.
The decoded chord works wherever the terminal sends it; the queue hint and tip are
advertised only after the terminal's key-support reply. A terminal that cannot send
it delivers plain enter or, on some keyboards, a newline.

Only messages queued from this window can be clicked back out of the queue. Their
words return to this conversation's composer. If a draft is already there, the
returned message is appended on a new line, keeping the draft and tray and renumbering
its paste chips.

## Bash mode — run a shell command with ! and keep its output in context

Start a message with `!` to run a non-interactive shell command yourself:
`!ls -lth`, `!pwd`, or `!git status`. Enter runs it in this conversation's workspace;
from Home it opens a conversation in the selected project first. With `--host`,
the command runs on the connected machine. No model is asked to run it or explain
its result, and no provider key is needed for the command itself.

Typing the leading `!` changes the composer prompt to an amber `$`; deleting it
restores the ordinary prompt. Combined stdout/stderr appears as plain text while
the command runs, preserving line breaks and indentation. Wide lines wrap; terminal
control sequences are removed for safe display. The command and output remain in
history after reopening. The model waits for your next message before responding.
In a chat that can move between computers, file changes from `!` are included in
its next saved turn, just like changes from the model's shell commands.
A failed command keeps its output and exit status too. Shell paths, `@` names and
slash words remain literal, not mentions or send tags.

## What can ! shell commands do — input, timeouts, approvals and workspace permissions

Commands receive no interactive input or terminal. Use non-interactive flags;
editors, prompts and terminal apps are not supported. Each command starts a fresh
shell in the workspace: `cd` and `export` apply only within that command. Large
output is truncated with a notice. The foreground shell timeout applies, and
Escape stops the command. These commands cannot be sent to background jobs. Enter
supplies consent for ordinary commands; explicit policy denies still apply. The short
table of dangerous commands (disk wipes, `mkfs`, reboot/shutdown and the fork bomb)
still asks first. Shell commands run with your permissions, including network access.
File-tool workspace guards cannot restrict shell writes; bash mode is not a sandbox.

An empty `!`, attached files, or a busy conversation leaves your draft in place
and explains what to change. Wait for the turn to finish or stop it first.
Task pages accept task messages; run `!` commands from the parent conversation.

## Conversation titles after shell commands

A conversation containing only `!` commands keeps a literal command preview as
its working name. Home and conversation lists preserve its casing and punctuation;
long commands are clipped to fit. Shell turns do not ask a model for a title.
After a shell opening, automatic naming waits for the first ordinary message with
an answer and uses both, skipping recorded human shell turns. The command preview
stays until the title arrives. This gives a question such as "what did that print?"
the context of its answer; the answer may quote shell output. An interrupted question
does not stop naming: if part of its answer had arrived, your next message names the chat
from that exchange, and if none had, the next answered question does. Conversations that
begin with an ordinary message still start naming immediately.

## Typing a slash to see the command list

Type `/` in the home or conversation message box to see every available command in
**alphabetical order above the seam**. The list and `/help` use the same command table.
The list scrolls; a short window does not remove commands. The new-conversation greeting
yields its space to the list while browsing. At phone width, descriptions
appear below command names. On home, only commands appear while this list is active:
thread, task, project and place search results return when you leave the command token.

Keep typing to filter names and aliases by substring. The rows stay alphabetical; the
initial selection favors a name match over an alias, and a prefix over a later match.
For example, `/res` selects `/resume`, although `/new` also matches its `reset` alias.
A filter with no matches shows `no commands match` and keeps unrelated results hidden.

- ↑ / ctrl+p and ↓ / ctrl+n choose a row. PgUp / PgDown and the mouse wheel scroll.
- Enter or Tab takes the selected row. A command that takes words, such as `/model <slug>`,
  leaves `/model ` in the box ready for its argument. A bare command runs.
- In a conversation, Esc dismisses the list and leaves the typed word; the list stays
  dismissed while you continue that token. On home, Esc clears the draft as usual.

The list follows the caret as well as edits. The box remains editable while it is open.
A command chosen inside a sentence completes its token rather than running on its own.
Tab never submits that sentence or a finished `/task` tag; Enter retains
its send behavior. With no matching command, Tab leaves the draft and screen unchanged.

On home, command rows describe what they will do there, including commands that open a
conversation first. See *What each command does on home*. In a conversation, pointer
hover highlights a row but clicking does not execute it. Enter or Tab confirms the keyboard
selection. Commands entered in a conversation are kept in its ↑-history.

## Why a file path does not pop up the command list

The same token rules apply on home and in conversations:

- A slash starts a command token only at the beginning of the draft or after whitespace.
  `cmd/codeaf` and `https://example.com` do not open the list.
- The caret must be inside the command word. A space begins its argument and closes the
  list; moving the caret back into the command word opens it again.
- The entire token must contain command-name characters. A further slash, a dot or a
  backslash makes it a path rather than a command token, even with the caret midway
  through it. `/tmp/project` and `/shot.png` therefore leave the list closed.

A partial path such as `/tmp` is still indistinguishable from an unknown command word:
it shows `no commands match` until another slash or path punctuation makes the intent
clear. Pasting a complete path never needs those intermediate states.

Panels such as settings, the model picker, resume and copy mode keep their own keyboard
handling; typing `/` there does not open this composer list.

## Slash commands are drawn as chips

A command codeaf recognizes is not drawn as ordinary text. `/task`, `/compact`, `/clear`
and the rest get a **chip**: a tinted background behind exactly the letters of the
command — the same tint the *chosen* row in `/resume` wears, marking the
conversation you are in — with the accent ink on top.
No brackets, no border, and nothing added to the line.

It happens in two places: **live in the message box as you type**, and in your message
after it is sent, where it stays for as long as the conversation is scrolled back
through.

A sentence you send into a running answer keeps its chips. A message waiting for
the answer shows them while it waits.

A chip marks any command codeaf recognises, wherever it stands — at the start, in
the middle, or at the end. `/compact`, `/clear`, `/model` and the rest wear it
exactly as a leading command does. It does not mean enter will run that word:
enter acts only on a leading command, and on a send-door tag away from the head
(the next section). A typo is plain: `/tsak` stays ordinary text. A path is never
chipped, for the reasons in "Why a file path does not pop up the command list".
A command glued to punctuation — `/model,` or `(/model)` — is plain, like a typo.

The chip never adds a cell. A leading command runs in its usual form. A live send-door
tag is removed from the words handed through its door, while your transcript keeps the
tag and its chip so it is clear why that door acted.

Below the 256-colour rung there is no background to draw, and the command reads as
**bold** instead. On a NO_COLOR terminal there is no mark at all.

## Use /task in the middle of a sentence — the one command that acts away from the start

A slash command at the start still runs normally. One command is also a **send-door
tag** anywhere else in a draft:

- `please investigate the flaky test /task` removes `/task` and sends the remaining
  brief through the same door `/task <brief>` opens.

It ends at something you can see: the task starts one worker in the open — its started
row, and its row on the roster, where it can be stopped. A pasted tag does not silently do
work: a live tag is named on the hint line, `enter sizes this task`, and it only ever opens
the door you can see. With no other words, the tag behaves like a bare `/task`. With two
live tags codeaf sends nothing, leaves the draft in the box, and says
`one tag per send — backspace one to make it plain words`.

`/standing` and `/orders` were tags too, and went with standing orders: in the middle of a
sentence they are plain words now, and at the start they answer
`there is no command called /standing · / lists them`. Something to do on a clock is an
automation — say it, or use `/automations` (*Automations*).

Other commands remain ordinary prose away from the start. `later I will run /compact on
this` is sent literally, and codeaf still chips `/compact` there — the mark says the word
is recognised, not that enter will run it.

## Asking what a quoted /task command does

`What does '/task' do?` sends that whole sentence as an ordinary message. A command
named in straight single or double quotes, or curly quotes, never acts as a send-door
tag. `What does “/task” do?` starts no task. The quoted command still wears the
composer's chip in explanations and help, and a quoted path stays plain. In the sent
message, a quoted send-door name is plain because no door acted on it.

Without quotes, `What does /task do?` still contains a live task tag: Enter starts a
task with the remaining words. Quote the command when you want to ask about it.

## Backspace after a slash tag makes it plain words

With the caret immediately after a live `/task` tag, the first
backspace removes its chip but deletes no letter. The word is now plain prose and Enter
sends it to the conversation normally. A second backspace edits the word as usual.

Editing the demoted word makes codeaf recognize its current spelling afresh. Edits before
it merely move the annotation with the text. The word stays plain in the sent message
too, including one typed while an answer was still coming that waited its turn, and a
waiting message pulled back into the box keeps it plain there. Emptying the draft forgets
all demotions.

## Slash command did nothing

A command in the middle of a sentence acts only when it is `/task`. Every other command
there is still highlighted — `/compact`, `/clear` and `/model` wear the same chip as any
recognized word — but enter sends it as ordinary words. Put one of those commands at the start if you want to run it. If a send-door word
is plain, it was demoted with backspace; edit it or type it again to make it live.

The command list follows that rule when you choose a row from it:

- If the word is at the very start of the box and there is nothing else in it, enter runs
  the command — or, for a row that takes an argument, writes `/model ` into the box.
- Anywhere else, choosing a non-door row replaces just that word with the command's name,
  parks the caret after it, and runs nothing. Choosing `/task` completes a live tag;
  Enter on the finished tag routes the send as described above.

So the list can never send a message you did not send yourself, and choosing a row mid
sentence is a way of spelling a word rather than a second way of running a command.

## Aliases, and what happens to an unknown command

Many commands answer to more than one word. Words borrowed from other tools are accepted,
and each one resolves through the single command table. Aliases are not separate rows:
typing an alias narrows the list to the canonical row, and running it runs the canonical
command. Beside each row the list draws the alias tail, like `also /clear /clean /reset`.

A typed word is lower-cased and looked up against the alias lists. An alias may never
equal a canonical name or another alias; that is checked when codeaf starts.

A word that is in no list is passed through as typed and gets this answer:

```
there is no command called /<word> · / lists them
```

It says the word back as you wrote it, not what it resolved to. It points at `/` — one
keystroke, the list itself — rather than at a second command to type. `?` over an empty
box opens the `/help` sheet in one key.

If nothing in the list matches what you typed and you press enter, the list closes and
the line is submitted as an ordinary message. So `/nonsense` still gets an answer.

No command is ever hidden from the list or from `/help`. The table is the one place a
command is written down, and both renderings draw all of it. What varies between states
is what a command *answers*, not whether you can see it.

## Every command codeaf has

Canonical word, the other words it answers to, its argument form, and what it does.

| Command | Aliases | Argument | Effect |
|---|---|---|---|
| `/model` | — | — | opens the model picker |
| `/model` | — | `<slug>` | switches the model to that slug |
| `/settings` | `/set`, `/config` | — | opens the fullscreen settings panel (also ctrl+,) |
| `/connect` | `/connections` | — | opens the connect panel; its `providers` group holds model providers, followed by connected accounts |
| `/new` | `/clear`, `/clean`, `/reset` | — | closes this session and starts a fresh one |
| `/drafts` | — | — | lists cleared drafts, newest first; enter restores one to the box and `d` lets one go; an empty ring says `no cleared draft is waiting` |
| `/resume` | `/sessions` | — | opens the earlier-conversations picker |
| `/compact` | — | — | shortens the conversation now |

## Home, project and file context commands — what does /workspace path do

| Command | Aliases | Argument | Effect |
|---|---|---|---|
| `/home` | — | — | every project and conversation on this machine, fullscreen |
| `/folder` | `/place`, `/dir` | — | locally opens the add context sheet for THIS conversation; on home it opens a conversation first; over `--host` says the folder chooser is unavailable |
| `/folder` | `/place`, `/dir` | `<path>` | locally opens it with that in the box; over `--host` gives the same refusal |
| `/workspace` | — | — | opens a local folder picker to anchor a conversation with no workspace; says `this conversation already has a workspace` once anchored, and the picker is unavailable over `--host` |
| `/workspace` | — | `<path>` | anchors an unanchored conversation to that project; refuses a path it cannot use, or a conversation that already has a workspace |
| `/project` | — | — | on home: the browser, opened where the next conversation would open; in a conversation it says it is home's |
| `/project` | — | `<path>` | on home: sets the folder the next conversation opens in, with no browser |
| `/attach` | `/upload` | — | opens the add context sheet for files, including over `--host`; enter on this row of the `/` list opens it at once |
| `/attach` | `/upload` | `<path>` | a file goes on the tray; locally a folder is referred, while over `--host` it is refused |
| `/land` | — | — | says what has been changed for a folder you chose and is waiting to go into it |
| `/land` | — | `now` | …puts it in: a branch merged for a repository, files copied back for a plain folder |
| `/land` | — | `<folder>` | …when more than one folder is waiting; `/land <folder> now` puts that one in |

## Rewind, approvals and automations commands

| Command | Aliases | Argument | Effect |
|---|---|---|---|
| `/rewind` | `/undo`, `/back` | — | opens the rewind timeline — the whole conversation as a list (esc esc is the quick inline version) |
| `/permissions` | `/perms` | — | lists what runs without asking; `d` drops a line |
| `/automations` | — | — | opens the automations place (also `alt+7`): every reminder, piece of scheduled work and watch, with its schedule and how its last run went; `→` then `r` runs, `s` stops, `p` pauses, `e` edits, `d` deletes, `o` opens where it was asked |
| `/automations` | — | `add <title> …` | adds one exactly as typed, read back on a `save this automation?` card first; `edit`, `run`, `pause`, `resume` and `delete` take its id |
| `/autonomy` | — | — | prints this project's rules for questions while you are away; refuses when the conversation has no project to keep them in |
| `/autonomy` | — | `<kind> <ask\|recommend [duration]\|decide>` | changes one project question rule; refuses an unknown kind or rule, a bad duration, and changes to confirmation or clarification that their limits forbid |

`/standing` and `/orders` are not commands any more: they answer
`there is no command called /standing · / lists them`. What runs on a clock is
`/automations`, and a rule is a memory, kept with `/remember` (or `/always`, the same
command).

## Programs, skills and memory commands

| Command | Aliases | Argument | Effect |
|---|---|---|---|
| `/harness` | `/harnesses` | — | lists the saved shapes of work and what they did |
| `/subharness` | `/sub` | — | lists the programs you can run; type to filter, enter opens that one's card |
| `/subharness` | `/sub` | `<name>` | opens that subharness's intake card straight away |
| `/<program>` | — | `<brief>` | one row per program this build carries: starts a task that program does on its own |
| `/senior-dev` | — | `<brief>` | when this build or far engine carries senior-dev, its named row hands the whole task to that program; with no brief, it shows the required `<brief>` usage |
| `/review` | — | `[<pull request>] [what to focus on] \| post <report>` | when this build or far engine carries review, reviews a GitHub pull request (its link, `owner/repo#N` or `#N`), or with nothing after it the current branch's; `post <report>` posts a review it wrote, on your yes. It changes no files |
| `/sec` | — | `[changes [since <ref>]] [quick \| thorough]` | when this build or far engine carries sec, audits the whole repository for security problems, or with `changes` only the branch's changes; with nothing after it, the whole repository. It changes no files |
| `/skill` | `/skills` | — | opens the skill shelf under the message box; enter toggles a skill, and its chip stays attached across messages |
| `/memory` | `/memories` | — | opens the Memory tab (`alt+8`) |
| `/memory` | `/memories` | `<words>` | prints the remembered lines those words name into the conversation |
| `/remember` | `/always` | `<text>` | keeps one line in front of every conversation: for this project, or for you everywhere when typed on home or in a conversation with no project; it says `remembered · <text> · <where>` |
| `/always` | — | — | prints every line kept here — on home, the ones that hold everywhere |

## Crew and task commands

| Command | Aliases | Argument | Effect |
|---|---|---|---|
| `/crew` | — | — | opens the crew panel: the three seats, the allowed models, the providers, the per-task limit and the daily cap, changed in place |
| `/crew` | — | `pin <seat> <model[@provider]>` | pins the worker, planner or checker to a model; `/model` stays |
| `/crew` | — | `unpin <seat\|all>` | puts a seat back on auto |
| `/crew` | — | `models <rule>` | which models a seat may be picked from — `all`, `open`, `≤in/out`, ids |
| `/crew` | — | `cap <dollars\|off>` | the most tasks' crews may spend in a day |
| `/crew` | — | `cap task <dollars>` | the most one task may spend — $5 unless set; `-yes-spend` does not lift it |
| `/task` | — | — | opens the full-screen activity page — the same place as `/history` and ctrl+. |
| `/task` | — | `<brief>` | starts one worker at once; its brief is written and its width read beside it, and wide work splits |
| `/task` | — | `solo <brief>` | starts one worker at once, with no reading of its width |
| `/task` | — | `--best <brief>` | starts the task on the strongest crew the allowed models make, this task only |
| `/task` | — | `--cheap <brief>` | starts the task on the cheapest crew that does the work, this task only |
| `/stop` | — | — | asks before stopping the open task or selected work; with no target says `open a running task to stop it` |
| `/redo` | — | `stronger` | runs the last task again on a stronger crew, and teaches the crew that kind of work needs more |
| `/history` | — | — | opens the full-screen activity page — every task this machine has run, filterable (also ctrl+.) |

## Status, search, teams and spending commands

| Command | Aliases | Argument | Effect |
|---|---|---|---|
| `/status` | `/info`, `/context` | — | prints every fact the status line knows, one per line |
| `/status` | `/info`, `/context` | `--json` | prints the same facts as one JSON object, keys in the same order |
| `/spend` | none | none | opens the spend place, what this machine has cost, by the day (also `alt+5`) |
| `/wall` | | | every saved conversation at once, with live or saved previews and card-based team creation (also `alt+v`; `▦ All` shows only current tabs) |
| `/teams` | | | the teams page: your teams as a tree, what waits on you, member previews and the selected team's interaction table (also `alt+2`, or `teams` on the tab bar) |
| `/helpers` | | `<what to ask the manager>` | asks the team this conversation manages to suggest helpers: sends your words after it, or bare a one-sentence default ask, shown in full; makes no team, and in a conversation that manages none it says to make one with `+ New from this session`, last in the Teams dropdown while no team is selected, which makes the team at once and puts `/helpers` and the ask in the box; on home it says to open that conversation first |
| `/cost` | `/usage`, `/tokens` | — | prints what this conversation has spent, and on what |
| `/effort` | `/think`, `/thinking` | — | opens this conversation's thinking levels; says it is unavailable when the session has no dial |
| `/effort` | `/think`, `/thinking` | `<rung>` | sets this conversation's thinking level; an unknown rung lists the accepted levels and changes nothing |
| `/budget` | `/limits` | — | what codeaf may spend · every limit on one tab |
| `/budget` | `/limits` | `<amount>` | sets the day's limit · `none` removes it |
| `/budget` | `/limits` | `<row> <amount>` | sets one by name: `day`, `conversation`, `plan` |

## Pairing commands — /pair, /pair <code>, /sync, /link and /laptop

While hosted relay storage is off, a chat still moves by blind pass-through between your paired computers when both are running codeaf; see *Blind pass-through*.

| Command | Aliases | Argument | Effect |
|---|---|---|---|
| `/pair` | `/sync`, `/link`, `/laptop` | — | shows a code like `42-715-302`, valid 10 minutes, that gives your chats to another computer, then asks `y / n` when that computer types it |
| `/pair` | `/sync`, `/link`, `/laptop` | `<code>` | on the other computer: uses a code from `/pair` there, and shows three words to compare while it waits |
| `/pair` | `/sync`, `/link`, `/laptop` | `<code> --replace` | on the other computer: like `<code>`, but a computer with chats of its own is asked first, and only an explicit `y` joins the shared chats; existing local chats stay here but stop syncing, shared memories and settings clear, and local provider keys stay here |
| `/pair` | `/sync`, `/link`, `/laptop` | `<link>` | on a device that is already paired: opens a new device's request from the link it shows, with its name, system, time and a check number to compare, then `a` approves and `d` declines |
| `/devices` | — | — | lists your devices with `●` online and `○` away; `n` renames this device, `r` asks before removing the computer under the cursor; only `y` removes it and any other key keeps it, and a removed device can only return as a new request you approve (`/settings` → `Devices` holds the same list, including this computer and `Add another device`) |

The words to type are `/pair`, `/pair <code>`, `/sync`, `/link` and `/laptop`. All five open the same door. In a terminal `codeaf pair --code` shows a code and `codeaf pair <code>` uses one; bare `codeaf pair` requests approval by link instead. From the terminal, `codeaf devices` lists your computers, `codeaf devices permit <name> [--watch on|off] [--drive on|off]` shows or changes whether a paired computer may watch or type here, `codeaf devices revoke <name>` removes one, and `codeaf devices rename <name>` renames this computer. The page *Pairing your chats with a second computer* has the whole story: the three words, one attempt for each code, and what revoking cannot take back.

## Cache, display and export commands

| Command | Aliases | Argument | Effect |
|---|---|---|---|
| `/setup` | — | — | prepare this machine: shows what this device lacks for the conversation (present, installable, impossible) and, for a chat that moved here, the folders it did not bring along, and does nothing else |
| `/setup` | — | `now` | installs missing tools and rebuilds folders left behind by a move; asks first unless listed commands were approved or approvals are open |
| `/cache` | — | — | how big the shared build cache is, and where |
| `/cache` | — | `clean` | asks first, then deletes the cache to free disk — confirm with `/cache clean now` |
| `/cache` | — | `clean now` | deletes the shared build cache now |
| `/debug` | — | — | keeps the full record of **this conversation** from here on, and says which folder it goes to |
| `/update` | `/upgrade` | — | installs the newest stable release in the background for the next launch, and unpins |
| `/update` | `/upgrade` | `<stable\|rc\|dev\|staging\|tag>` | installs that channel's newest release or one exact tag for the next launch; a tag pins the file there |
| `/update skip` | `/upgrade skip` | — | answers an open update offer not now, for that release only |
| `/update never` | `/upgrade never` | — | turns `automatic updates` off, so no release installs itself as codeaf opens or in the background; the setting row does the same |
| `/copy` | — | — | enters copy mode (also ctrl+b) |
| `/select` | — | — | hands the pointer back to the terminal (also ctrl+s) |
| `/export` | `/save` | — | writes the whole conversation to a file |
| `/export` | `/save` | `<path>` | …and writes it there; tab completes the path |
| `/files` | — | — | lists what has been made for you; opens, reveals or copies one — over `--host` it opens the browse page for that machine |
| `/files` | — | `<path>` | over `--host`, brings that one file back and opens it here |

## Help and leaving commands

| Command | Aliases | Argument | Effect |
|---|---|---|---|
| `/help` | `/?` | — | prints this list |
| `/manual` | — | — | asks the model what codeaf can do, answered from codeaf's own manual |
| `/manual` | — | `<question>` | puts that question to the model, answered from codeaf's own manual, naming the page |
| `/quit` | `/exit`, `/q` | — | leaves |

## /help, /?, /quit, /exit, /q — how do I close just this chat, does closing one conversation quit codeaf

`/help` (or `/?`) prints the whole command table into the conversation, name column
aligned, each row with its alias tail. The first line is the product's own name,
`codeaf` — the one place inside a conversation it names itself.

Under the table `/help` prints the keys that have no slash command, including
`ctrl+c`, `ctrl+o`, `ctrl+enter`, `ctrl+e`, `ctrl+t` (a new chat), `ctrl+w` (close this tab),
`alt+t` (the task roster), `ctrl+l`, `alt+backspace` (the word kill), `ctrl+,`, `@path`,
`alt+enter`, and `d` inside `/permissions`. The keys page covers those in full. The
`ctrl+c` line reads `ctrl+c         quits everything · mid-turn it interrupts instead, like esc`.

**It also names the way into the eight places**, which it did not for a long while: three
rows, directly under the `tab` row:

```
alt+1…8        go to a place · 1 home · 2 AI teams · 3 chats · 4 activity · 5 spend · 6 settings · 7 automations · 8 memory
alt+.          on a place: what else is here · every key that place has, drawn
               on a place, tab is the next place · esc back
```

On a Mac those read `opt+1…8` and `opt+.`; the substitution happens once, at the moment of
drawing, and the words are the same. The digits follow that list, not the bar's
left-to-right order: `alt+8` is Memory, and `alt+7` is automations, which is on the bar
only while you are in it.

**One gesture, one spelling.** Wherever the sheet names the escape key it writes `esc
back` — the places row, the task roster on `alt+t`, the conversation switcher on `alt+k`,
`space space` — and that is the same two words the cards, pickers, the rewind sheet and the
switcher's own strip already use. The sheet used to say `esc comes back`, `esc goes back`
and `esc leaves` on four different rows, which read as four gestures on the one screen you
open to find out how many there are. The longer `esc leaves it as it was` is a different
sentence and stays where it is: it is said over a value you were editing, and it means the
edit is discarded, not that you moved.

A row may say what its key DOES rather than naming the thing it reaches: `ctrl+,` is
`open settings`.

The last line of `/help` is `session · <path>`, and it appears **only when the session
has a file**. The path is written against your home — `~/.codeaf/v3/…` — so that it fits
on one row and still pastes into a shell; `/status` prints it in full. Over `--host` the
path is written `machine:/path`.

## The ? key — the one-key way to the key sheet

`?` **over an empty box** opens `/help` — the whole key sheet, in the transcript.

**On a place it draws the map instead** (the same thing `alt+.` draws): that place's own
keys, in the cells the foot was already using. The key means one thing — show me the keys
for where I am standing — and the two screens have two answers to it.

**With anything typed in the box, `?` is just a question mark** and goes into your
sentence, which is where a question mark nearly always belongs. The same is true inside
any filter box, picker or panel: those have the keyboard first, so the key never reaches
this binding.

The key is named on the first row of `/help` itself, and on the line every session opens
with — `esc interrupts · ctrl+c quits · ? for help`. `/?` is also an alias of
`/help`, and has been all along.

## /quit, /exit, /q and ctrl+c — leaving one conversation or all of them, and the warning when an automation is running

`/quit` (or `/exit`, `/q`) **closes the conversation in front**, at once — it is typed out
on purpose, so it is not asked twice. Your draft is written to disk synchronously first,
with any message still waiting for an answer folded in underneath it, so nothing typed in
the last moment is lost. Then that conversation's running turn is interrupted and its agent
is closed for real.

**If this terminal is holding another conversation, codeaf stays up** and the most recently
open one comes forward, saying `closed · <the name of the one that went>`. `/quit` leaves
the program only when the conversation it closed was the last one. Home's page has the
whole arrangement under *Switch between projects without leaving*.

`ctrl+c` is the other road out, it takes **one press**, and it closes **everything** —
every conversation this terminal holds, not just the one in front. Your draft and anything
waiting for an answer are written to disk, and codeaf exits. Work the codeaf service is
running keeps going and is there when you open the workspace again; work running inside
this terminal stops with it. While a turn is running `ctrl+c` interrupts the turn instead,
and that press does not leave.

**A running automation is no reason to ask.** Automations run only while a codeaf window is
open, and closing the last one pauses them: a run it cuts off runs again, once, when a
window is next open, and nothing is said about the cut-off attempt. Nothing is asked or
named first. The keys page has the whole rule under "Quitting codeaf", and *Automations*
the rest.

## /new — start another conversation in this project

`/new` (or `/clear`, `/clean`, `/reset`) opens a fresh conversation on the same config,
with a fresh agent and a fresh session file.

On a current engine connection, opening runs in the background. The screen says
`opening conversation… · esc cancels` while it prepares the conversation. Repeated
Enter does not create another one. Words you type meanwhile belong to the new
conversation and wait, unsent, in its box once it opens. Esc or clicking cancels the
pending transition; the existing conversation and its unsent draft stay available, and
anything typed for the new one comes back to this one, unsent.

**It adds one rather than closing this one.** The conversation you were in is left open
behind it — still streaming its turn, still running its tasks — and `tab` over an empty
message box goes back. An untouched new conversation has no tab. A draft or first
sent message gives it a name, and the **tab strip** above the transcript then shows both.

**The one exception is a conversation nobody has used yet**: no transcript, no turn ever
run, nothing out and nothing waiting. That one is closed and replaced, because closing it
costs nothing and keeping it would spend a slot on a conversation you never typed in.

The screen is cleared either way. So are selections, thinking, pending approvals, connect
offers and harness offers, the task rail, the frozen copy viewport, and any open browser
sign-in — they all belong to the conversation you were in. The title, model and meters are
re-read from the new agent.

**Your draft is deliberately not cleared.** `/new` is the one door where the sentence in
the box goes with **you** rather than with the conversation: it is carried into the new one
and cleared in the old, along with any message that was waiting for an answer.

It ends with `new conversation · <project>` whether it adds a conversation or replaces a fresh empty one. `<project>` is the folder’s base name, such as `proj-a`; no transcript path appears. With no project name it says `new conversation`.

**How many conversations are already open is never a reason to refuse.** The ninth and
the fiftieth `/new` open exactly like the first, and the one you were in is left running.
Past twelve open, a quiet conversation you have not looked at for fifteen minutes may be
let go of — home's page under *How many conversations can one terminal hold* is the whole of
that. `/quit` is still how you close the one in front.

Reasoning level does not survive: `/new` forgets the level you set on a model.

Refusals, exactly as written:

```
/new is unavailable here
```

That is the answer where no fresh-session seam is wired — a headless frame, or a launcher
that did not supply one.

```
close failed: <error>
new session failed: <error>
```

A close that fails says so and the surface continues. A launcher that cannot build the
replacement says so, and nothing is replaced.

## /compact — shorten the conversation now

`/compact` notes `compacting…` immediately and reduces older completed work, even below
the automatic threshold. It first turns old tool results into pointers and folds older
assistant work, which costs nothing. If enough older conversation remains, a model
writes a **summary** in the same pass, replacing older messages. The Z.ai Coding
Plan defaults to `glm-5.3-flash` for this call.
Your three most recent messages and
everything after them stay word for word unless a cut that keeps fewer is what reaches the
line: codeaf chooses the cut that keeps the most and still gets under it — three, two, your
latest with the reply before it, or your latest alone. When no cut can reach the line,
`/compact` keeps all of your last three messages that exist, since summarizing more
would not reach it either. With only two since the last summary, it keeps both; if
there is too little before them, it writes no summary and says why. Only recovery
from a refused request then keeps fewer. The
latest message and the system prompt always stay word for word. The full record
stays in the session journal, and the summary names that file.

Success reports `⚭ compacted · about N to M tokens` when the measured count fell, or
`⚭ compacted` without a size when it did not; the figures are estimates, and the line
stays in the conversation as the answer to your command. When nothing
changed it says `nothing to compact — ` and why: for example `only ~400 tokens since the
last summary — too little to summarize`, `there is nothing before your last 3 messages to
summarize`, or `the model could not write a summary: ` and the reason. The status line's
count drops as soon as the pass lands.
Other failures say `compact failed: ` followed by the reason. The pass runs off the input
loop, so the surface stays responsive, and a message you send while it runs is not held
behind it; if that message is too long to send before the pass lands, it waits for the pass
and then goes. A summary on a slow model can take a minute; the chat waits up to five. If the
engine is still working after that, it says `still compacting — it is taking longer than usual and finishes on its own; the token count in the status line drops when it lands`.
`/compact` has no argument form and no alias.

## /rewind — go back to an earlier point in the conversation

`/rewind` (or `/undo`, `/back`) opens the **rewind timeline**: a fullscreen list of the
whole conversation, oldest first, that you pick a point out of. It is the deliberate way
in. The quick way is esc esc, which draws a cut line through the transcript on screen
instead of opening anything — see the sessions and rewind page for both.

The command row reads `go back to an earlier point · esc esc takes back the last`.

On the timeline: ↑↓ move, typing searches, the first `enter` places the pick and the
second `enter` on that same point does the rewind, `esc` clears the search and then
closes the page. The head reads `⟲ rewind — pick where the conversation goes back to`
and the foot reads `⟲ drops 2 turns — everything below the pick is let go`.

**Be warned: `/rewind` silently does nothing in six states.** No message, no page,
nothing at all happens when:

- the rewind timeline is already open,
- the inline rewind mode is already on,
- copy mode is on,
- a task room is open,
- the settings panel is open,
- the task rail is full.

Each of those already owns the frame or the row the rewind needs, so the command is
dropped rather than half-drawn. If `/rewind` seems to do nothing, one of those six is why.

With no rewind points, or no agent that can rewind, it does answer, exactly:

```
nothing to rewind
```

## /copy — read the conversation back and copy from it

`/copy` freezes the visible conversation and enters copy mode. It is the same thing
ctrl+b does. In copy mode ↑↓ move, `v` marks, `a` takes the block, and `enter`
copies the selection (`y` also works). The status says `COPY · clipboard sent`
after the clipboard write is sent to your terminal; terminal clipboard permissions
still apply. `esc` leaves copy mode.

**`/copy` silently does nothing in two states**, with no message either way:

- copy mode is already on,
- there are no visible rows to freeze.

If you type `/copy` and the screen does not change, one of those two is why.

## /project — set the project on home, which folder will my next conversation open in, change the project

`/project` is **home's** command, and it sets the folder the conversation you start next
will open in — the `project: ~/src/parser` at the right end of the keys row under home's
box. Bare, it opens the folder browser where that next conversation would open. With a
path after it, it takes the path and opens nothing:

```
/project                 the browser
/project ~/src/parser    pinned at once · the keys row says project: ~/src/parser
```

A path that is not a directory on this machine is refused by name — `no folder there ·
~/src/parsr` — and nothing changes. Over `--host` it refuses: the folders this program can
read are the laptop's and the conversation would be on the other machine.

**In a conversation it does nothing but say where it lives**, exactly:

```
/project is home's · it sets the folder the next conversation opens in · /folder gives this conversation one
```

The two commands are one word apart and do different jobs, so the answer names both.

**It was the home half of `/folder` until 2026-09-22.** `/folder` meant "give this
conversation a folder" in a conversation and "pin the next conversation's folder" on home,
which is two acts behind one word. The pin is `/project` now, and `/folder` means the one
thing on every screen — on home it opens a conversation first and browses there. `alt+p`
is the same pin without a browser, walking the projects this machine knows.

## /select — drag to select with your mouse

You usually do not need this any more: **dragging over the conversation already
selects and copies, to the character** — sweep with the left button down from one
character to another, the cells between them highlight, and on release their text is
on your clipboard, with `copied · 14 chars` or `copied · 3 lines` on the status line.
Double-click takes a word, triple-click a line (see the keys page's *Selecting text
with your mouse*).

**The message box answers the same drag**, and so does the box at the foot of every
place: sweep across what you have typed and it highlights, release and it is copied.
A selection in a box is live — typing replaces it and `backspace` removes it whole
(the keys page's *how do I select text in the message box*).

`/select` is for when you want your **terminal's own** selection instead: it hands the
pointer back so a drag selects text natively. It is the same thing ctrl+s does.

It toggles. Pressing it again takes the pointer back, and so does the next ordinary
keystroke.

When codeaf never took the mouse in the first place — the `mouse` setting is off — it
answers out loud, exactly:

```
your terminal already has the pointer — drag to select.
```

## /image — attach a picture, and why there is no /image command any more

There is no `/image` command. Until 2026-09-22 it was a second word for `/attach` that
took only a picture and refused everything else; `/attach <path>` does the whole job now.
A picture handed to it lands on the tray as `▣ #1 name.png` and **its `[image #1]` token
is appended to your sentence when you press `enter`**, so you can refer to it by number the
same way you would one you dragged in. Anything else lands as a file. Typing `/image` is
answered the way every unknown word is: `there is no command called /image · / lists them`.

Path rules: `~` is your home directory, a bare name is under the directory this
conversation is about, an absolute path is left alone, and **a path in quotes, or with
its spaces backslashed** — the shape Finder and a terminal drop hand you — is read as the
one path it is. Over `--host` the path is anchored to **this** machine — the picture is on
the laptop you are sitting at, and its bytes travel with the message.

A full attachment tray does not stop the command: a second picture is a second chip rather
than a send. Dragging or pasting a file over a line that already starts with `/` leaves
the path as text, so `/attach ` still takes the path you dropped on it.

Refusals, exactly as written on the attaching-files page:

```
no such file: <what you typed>
<name> is already attached
```

The second is what you get for the wrong kind of file. The third covers both a path that
is not there and a path that turns out to be a directory. The fourth means that picture
is on the tray already.

Tab completes the path as you type it.

## Does export save to my laptop — /export writes this conversation here

`/export` (or `/save`) writes the **whole** conversation to a markdown file somebody else
can read. It is built from the full journal — including turns from before `/compact` — not
from the tail on screen.

With no argument the file lands in the local root under a name derived from the session,
`transcript-<session name>.md` (like `transcript-port-the-resume-picker.md`) — the
transcript file stem plus the session name in kebab case, clipped to 48 characters, or
`transcript.md` before the conversation has a name. With neither file nor name it is
called `conversation.md`.

With a path, `~` is home, a bare name is under the conversation's directory, and an
absolute path is left alone. If the path is an existing directory the file goes inside it
under the derived name. A missing parent directory is created **only** for a path you
typed yourself; codeaf will not create directories under the workspace on its own.

Success reads `exported · <short path>`, with ` · on this machine` appended over `--host`.

Refusals, exactly as written:

```
nothing to export yet.
<short path> is already there · /export <path> writes it somewhere else
export failed: <error>
```

The first is what you get with no agent or an empty transcript. The second means the file
exists — `/export` never overwrites.

## What an exported file looks like

`/export` writes markdown meant to be read by a person who was not there.

The document opens with `# <session name>`. Under it, `## you` and `## codeaf` headings
appear only when the speaker changes, so a run of turns from one side is not chopped up.

Your text and the model's text are kept verbatim as markdown.

A tool call becomes one list item, `` - `tool` gloss ``. Its output is quoted underneath
it **only** while it fits inside 600 runes and 12 lines; anything longer is left out
rather than allowed to swamp the document. The fence around an output is always longer
than the longest run of backticks inside it, so a fenced block in the output does not
break the file.

Session "note" entries are skipped. "aside" entries are kept, in italics.

The file is written with permissions 0600, and it is created exclusively — the filesystem
decides whether the name is free, not a check that could go stale between looking and
writing. A directory codeaf creates for a path you typed is made 0700.

## /files — what has been made for you

`/files` lists the things conversations have produced — a generated picture, an exported
document, a report a session wrote — newest first, whatever directory each one was made
in. It reads one index of everything made rather than looking in a folder, so "the report
from Tuesday" is found by its title from anywhere.

Each row is a mark, the title it was given, and a dim tail: where the file went, in short
form, and how long ago it landed. Pictures carry one mark and everything else carries the
other.

Typing narrows the list by title, the same way the model picker and `/resume` narrow
theirs. ↑↓ move, esc clears the filter and then closes the list.

Three verbs:

- **enter** opens the file the way your desktop would (`open` on a Mac, `xdg-open` on
  Linux).
- **ctrl+r** opens the folder the file is in, the same way.
- **ctrl+y** asks where to copy it. Type a path — `~` is home, a bare name lands under
  the conversation's own directory — and enter copies it there. A path that is an
  existing directory receives the file under the name it already has.

The verbs are chords rather than bare letters because plain letters go into the filter
box.

A file that has been deleted, moved or renamed since it was made keeps its row and its
tail reads `gone`. None of the three verbs act on such a row. The original is never
moved: copying leaves it exactly where it was.

`/files` never overwrites. If something is already at the destination the copy is refused
and says so; give it another name.

If nothing has been made yet, `/files` opens no list and answers `nothing made yet.`

On a session running on **this** machine that is the whole of `/files`. Over `--host` it
means something else — see the next section.

## /files over --host — browse, open and download files on the other machine

On a `--host` session the files the conversation is about are on the **other** machine, so
`/files` points at that machine instead of at this one's list.

`/files` with nothing after it opens a **browse page** for the far workspace in this
machine's own browser, and writes the address into the conversation as well, so you can
paste it into a different browser or reach it when nothing opened. The page is served by a
listener on `127.0.0.1` that this window owns: it starts the first time you need it, its
addresses work only while the window is open, and it can only show what the session itself
chose to show. What may be shown is the far session's own law and not this window's — the
workspace it is working in and the session's own folder, and nothing outside those two.

`/files <path>` brings **one file** back and opens it the way your desktop would. The path
is a path on the other machine, relative to that workspace. The bytes are kept here by
content, under `~/.codeaf/v3/remote/`, and a copy under the file's own name is what your
viewer is handed — so the window title says `report.pdf` and not a row of hex. A file the
model wrote during the turn is usually already here before you ask, so it opens at once:
codeaf quietly fetches a file of 2MB or less as it sees it being written, and says nothing
about having done it.

The two open in different places, and that is the difference worth knowing: **a clicked
path and the browse page open in your browser** — a terminal hands a web address to a
browser and that is what the link is — while **`/files <path>` hands the file to your own
program**, `open` on a Mac and `xdg-open` on Linux, so a `.csv` lands in your spreadsheet.

A fetch that takes less than a third of a second says nothing at all. A longer one draws
one line naming the file. If the other machine refuses — the path is outside those two
places, or the file is over the 16MB one file may cross this connection — you get that
machine's own sentence, unchanged.

**Nothing here edits that machine's files.** The copy on this one is a copy: editing it
changes nothing over there. The one thing you can put ON the other machine is a file
dropped onto the browse page, and it lands in that session's `attachments/` folder — never
anywhere else you could name, and never over anything already there. **A drop says
nothing:** no message is sent, no turn starts, and nothing about it appears in the
conversation, so the chat only knows about the file when you mention it. `/attach` is the
same landing place *with* your own message saying what it is for. A file over the 16MB one
file may cross is refused, and so is a name that is a path.

On a local session `/files <path>` does nothing but say so: `that form of /files is for a
session on another machine — this one is local, so the paths in it are already yours to
open`.

The browse page and the links are served by the same listener, which starts the first time
one is needed and closes with the window; every address it minted stops working then, and
a wrong one gets a plain `404` with nothing in it to tell one wrong guess from another.
If it cannot start at all you get one line and no links: `the file door did not open on
this machine`.

**Paths in replies are links again over `--host`.** A path the reply names is checked with
the other machine first, and only a real file there becomes clickable; cmd+click opens it
through the same door the browse page uses. A word that machine did not confirm stays
plain text, which is the same rule a local session has always followed. A confirmed
**folder** is not a link over a connection.

*Opening files from that machine* is the whole of this in a person's terms: what turns
into a link and why one did not, where the copies live on this machine, what a drop on the
browse page does, the 16MB ceiling, and who else can reach those addresses.

## /status — everything the status line knows

`/status` (or `/info`, `/context`) prints every fact the status line can carry, one per
line, **into the conversation**. It is a note, not a panel — you can scroll it and copy
from it later.

Usage totals are refreshed first, so a command typed between turns answers from what the
session holds right now.

The labels come in this order, and each is dropped when its value is empty: `session`,
`task` (only inside a task room), `model` (the full routing address, with `:level` when a
reasoning level is set), `crew`, `task model` (only in a room), `served`, `search`,
`approvals`, then the telemetry words — `spend`, `cache`, `context`, `compacts at`,
`compaction`, `background`, `changes`, `rate`, `open`, `speed`, `connection`,
`state` — then `tasks`, `automations`, `place`, `keys`, and last `build` and `file`.
Labels are padded into two aligned columns.

Three other words are facts this command and the phone's sheet carry and the status row
does not: `changes` (`Σ +128 −14`), `rate` (`1.2k tok/s avg`, this turn's output over its
whole wall time — the right edge of the row shows the live `38 tok/s` instead) and `open`
(`2 open · 1 waiting`). `crew` is a fourth and has its own line above. `automations` is
there only while something is on the clock or running —
`3 on the clock · next weekly update Mon 12 Oct at 09:00 · 1 running` (*Automations*).

The `crew` line sits directly under `model` and says the crew is auto, with any seat you
pinned after it:

```
crew     auto · pinned checker moonshotai/kimi-k3
```

The crew is **not on the status line**: the row is a ledger of things you act on from it,
and the crew is changed on its panel. The `crew` line here and on the phone's status sheet
is where it is read. Every ordinary launch has a crew — auto is an answer, not an absence —
so the line is always there; the one session that shows none is a **remote** one opened
with `--host`, where the crew belongs to the other machine.

In a chat opened live from another of your computers (*Remote control*), `/status` adds a
`road` line that says how the view travels: `live · direct` between the two computers, or
`live · relay` through the server in between. It follows the road the view is on right now, with no
notice when it changes, and an offline copy and an ordinary chat draw none.

`/status` differs from the on-screen status sheet in two deliberate ways:

- The session **file** is added. A path is a thing you copy into another program.
- The `spend` line is **dropped** when nothing has been spent. The live status line keeps
  showing `$0.00`; a note in the transcript must not.

Over `--host` the `place` and `file` values are written in full as `machine:/path`.

## Is the asking on — what `/status` says under `approvals`, and where the YOLO badge went

`/status` carries the tool gate's posture on a line of its own, labelled `approvals`, in
the person's words: `asks` (it asks you), `guardian` (a small model answers the plainly
safe ones first), `YOLO` (it runs things without asking) or `blocks` (it blocks every call the rules do not name).
It is **this conversation's** posture — the one the `◇` cell on the legend shows — whichever
setting decided it. `/status --json` carries the same fact under the `approvals` key, and
the phone's status sheet has the same row.

The legend spells that fact as a cell: `◇ asks`, `◇ guardian`, `◇ YOLO`, `◇ blocks`. The
status line draws `YOLO` only while the gate is open **and** the legend has no cell — a
conversation whose engine has no approvals door — because there a permanent badge is a badge
nobody reads. The welcome box draws neither the cell nor the badge: the legend and its cell come up the
moment the greeting goes — the first keystroke, or on the very first conversation the first
message. Inside a task's page the legend carries the task's own
cell, `◇ on its own`, and the badge stays off. A page has room for the whole answer, so it
names the posture whichever it is.

The cell, the badge and the line always agree, because all three read one posture. Walk
it with `alt+a` and all three move on the keystroke; change "tool approvals" in
`/settings` and they move together for a conversation that follows the rows, or the panel
says `saved · from the next session`.

A running engine reading the same settings picks up the changed rules before
its next tool decision even when the panel could not push them immediately.

The one session with no `approvals` line is a remote one whose engine carried no posture
over the wire. The gate there is the far machine's, and a line drawn from this laptop's
settings would be a claim about a machine nobody consulted.

## /status --json — status as JSON, machine-readable status for a script

`/status --json` prints the same facts as **one JSON object** on one line, instead of
aligned columns. The labels are the keys, the values are strings, and the keys come in
the same order `/status` prints them — `session`, `model`, `crew`, `spend`, `context`,
`place`, `build`, `file` and the rest of the list above. Both forms are built from one
list inside codeaf, so they cannot disagree about a fact.

```
{"session":"lab","model":"openrouter/deepseek-v4-flash","spend":"$0.31","file":"/tmp/lab/.codeaf/sessions/2026-08-17T09-15-02.json"}
```

`--json` is spelled exactly that way, and it is the only argument `/status` takes. Any
other argument is ignored and the text form prints — `/status --JSON`, `/status json`
and `/status --json --pretty` all print the aligned columns. The command's other words
take the flag too: `/info --json` and `/context --json` print the object.

What the object does **not** carry:

- **A fact this session does not have is not a key.** There is no `null`, no `""` and no
  `0`: a session that has spent nothing has no `spend` key, one whose window nobody named
  has no `context` key, one not saved to disk has no `file` key. That is the same silence
  the aligned form keeps — and it means the object cannot tell you "unknown" apart from
  "absent".
- **Every value is a string**, the words the status line itself draws: `"spend":"$0.31"`,
  not `0.31`, and `"context":"12.4k/128k · 10%"`, not a number and a percentage. There is
  no nesting, no schema, no version and no timestamp.
- **It is not the whole session.** It is what the status line knows — no message history,
  no task list beyond the `tasks` count, no settings.

It prints **into the conversation**, as a note like every other one — there is nothing to
pipe it into and it is not written to a file. That also means it is wrapped to the width
of your terminal, so text copied off the screen carries the line breaks the frame put in
and the note's leading `· `; strip those before feeding it to a parser.

## /spend — open the machine-wide spending page

`/spend` opens the **spend place** — what this machine has cost, by the day, by the model
and by what it was for. It is the same place `alt+5` opens.

**`/spend` used to be an alias of `/cost` and is not any more.** The two answer different
questions: `/cost` is *this conversation's* bill, printed into the conversation, and the
spend place is *the whole machine* — every window, every task and every automation's run,
including a session opened from another machine over `--host` whose calls are still made
here. The word `spend` belongs to the bigger reading, so the one guess most people make
now lands on the place. `/cost` keeps `/usage` and `/tokens`.

## /cost — what this conversation has spent

`/cost` (or `/usage`, `/tokens`) prints what this conversation has spent, and
on what, into the conversation. For the whole machine's ledger, ask `/spend`.

It draws up to seven aligned lines:

- `spend` — only when it is above zero. It is **this conversation and every task it
  started**, which is the same figure the status line carries.
- `conversation` and `tasks` — the two halves of that figure, in that order, and they add
  up to it. Both lines are dropped unless the work has actually spent something: a
  conversation that has started no tasks has no split to state.
- `tokens` — like `48.1k in · 3.2k out`, or one half alone, or the combined figure.
- `cache` — like `31.2k read · saved $0.0180`. The money half appears only when a price
  pair was published.
- `model calls` — requests to the provider. Deliberately not called "turns".
- `time`.

So a conversation whose tasks are still running reads:

```
spend         $53.58
conversation  $2.53
tasks         $51.05
```

Every line is dropped when its figure is absent. A provider that publishes no cache
accounting says nothing about caches, rather than teaching you that your cache never
hits.

`/cost` will not go silent. A session with no figures at all answers exactly:

```
nothing spent yet — this session has not sent a turn.
```

## /budget — setting a limit from the message box, without opening settings

`/budget` (alias `/limits`) is the keyboard door onto the limits, and it writes through
the same row the Spending tab writes through.

| What you type | What it does |
| --- | --- |
| `/budget` | opens the Spending tab on `per day` |
| `/budget 50` | sets the day's limit to $50 |
| `/budget none` | removes the day's limit — the row then reads `no limit` |
| `/budget conversation 20` | sets the open conversation’s limit to $20 immediately and saves the default |
| `/budget conversation none` | removes the open conversation’s limit |
| `/budget plan 20` | sets one row by name |
| `/budget plan` | a row named with no figure opens the tab on that row |

If a turn says `conversation limit reached`, use `/budget conversation 20`
(or another amount above the recorded spend), then send the message again — `↑`
brings it back, since the box is cleared on enter. `/budget 20`
changes only the daily limit and cannot release a conversation's separate cap.
The refusal names `/budget conversation`; a daily refusal names `/budget day`.
With no amount, either command opens settings on the corresponding row. A failed
live update says `saved for the next conversation · this one still has its previous limit`.

The row names it takes are **`day`** (`daily`, `today`), **`conversation`** (`chat`,
`session`) and **`plan`** (`plans`, `ask`) — the three rows that can be edited. `/budget
practice` answers `There is no practice limit any more — codeaf no longer practises on its
own. Use /budget day, /budget conversation or /budget plan.` There is **no `/budget task`**: the per-task limit for an ordinary `/task` is set in `/crew`, with
`/crew cap task <$>`. senior-dev has a separate ceiling for each run; see its page
for the shell flags and conversation limits that can lower it.

A write says back what it landed, in the tab's own words for that row — `per day · $50`,
or `per day · no limit`. A figure it cannot read is refused in the row's own words with
the rows listed after it: `that's not a dollar amount — a number, or none for no limit ·
rows: day, conversation, plan`. A row this machine does not have answers `that
limit is not on this machine`.

The `$` is optional, and the amount can be a word — see the next section.

## /cache — the build cache, disk space, and why codeaf is using so much disk

`/cache` prints one line: how big the shared build cache is and where it lives.
New caches live under `~/.codeaf/cache`. That directory holds the toolchain caches task workers fill as they
build — go modules and build outputs, npm, pip, cargo — shared across sessions so the same
module is downloaded once instead of per task. It can quietly grow to hundreds of
megabytes; that growth is this cache, not your conversations.

With the experimental private-task switch on Linux and macOS, project caches
also live beneath this cache directory and are reused by tasks
using the same working root. Older admitted cache locations remain in use;
`/cache` includes them in its size and lists them before an explicit clean.
Temporary files and saved work are outside the cache cleanup.

The desktop engine also keeps rebuildable task-list answers in
`~/.codeaf/cache/app-tasks`, capped at 96 MiB total and 256 files. Oldest files
are evicted first. The engine prunes entries for missing or deleted conversations
on its first inventory scan and once per minute while running; deleting a
conversation in the app drops its entry immediately. Cleaning this cache makes
the next task listing rebuild its answer.

With nothing in it, `/cache` answers `the cache is empty · ~/.codeaf/cache`.

**The cache is not your conversations.** Conversation history, tasks, settings and
credentials live elsewhere under `~/.codeaf` and no cache command can reach them.

## /cache clean — clean the cache, clear the cache, free disk space

`/cache clean` deletes the shared build cache. It is the one deliberately destructive
command on this surface, so it never acts on the first ask:

1. `/cache clean` **only asks**. It answers with the size, the path, what deleting costs
   (`builds start cold afterwards`), what is out of reach (`conversations and settings are
   not touched`), and the sentence that would proceed.
2. `/cache clean now`, typed out in full, does the deletion and answers
   `cache cleaned · <size> freed`.

Deleting it is safe but not free: the next task that builds something re-downloads its
modules cold. The cache refills itself as work runs; there is nothing to set up again.

Over an empty cache both forms answer, exactly:

```
the cache is already empty — nothing to delete.
```

A word after `/cache` that is not `clean` changes nothing and answers
`/cache takes clean, or nothing · /cache shows what it holds`.

From the terminal the same pair is `codeaf cache` and `codeaf cache clean` — the latter
prints the same size-and-path warning and asks you to type the word `clean` before it
deletes anything; `codeaf cache clean --yes` skips the question for scripts.

**What `/cache clean` will not do:** it does not delete conversations, reset the
dashboard, or forget memories. To start a fresh conversation the command is `/new`;
a memory is forgotten on the Memory tab (`→` then `f`, or `delete`), or by asking. There is no
`/forget` command any more.

## /model — pick a model

`/model` with nothing after it opens the model picker: a filter box in the input line's
place with a short list of models under it. It is bottom-anchored, so the conversation
shrinks above it and nothing pops up over what you were reading. Pressing the model's
name on the legend line above the box opens the same picker.

With only OpenRouter connected, models have no provider heading. OpenRouter is
absent without its key: with only Ollama connected, the list contains only Ollama's
installed models. When direct providers are connected, models sit under their
provider's name as a dim heading; OpenRouter comes first when it has a key, followed
by the connected providers in your saved order. A custom provider's heading is the
name you gave it.

`/model <slug>` switches straight to that slug: no list, no confirmation, and no check
that the slug exists in any list. If the slug is in no known list, the context window is
left alone.

A switch carries the conversation's words and nothing of the previous model's private
thinking. A model's reasoning is its own — the router encrypts it and refuses to replay it
to any other model — so the new model reads what was said and continues from there. If a
switch mid-conversation is ever refused with "encrypted reasoning … produced under a
different model", the request is repaired and sent again on its own; nothing is lost.

Moving in the picker: type to filter; ↑ / ctrl+p and ↓ / ctrl+n move; pgup/pgdown move
12; left, right, home, end, ctrl+u and ctrl+w edit the filter. **ctrl+t** walks the
reasoning effort of the model under the cursor through
`auto → low → medium → high → xhigh → max → auto`, which is the same walk a task's own
thinking control takes. enter switches.

**→ or tab on a model opens its providers and walks the cursor into them**, onto the pinned
provider or `auto`; enter pins, ← or tab walks back out. *Providers → Pinning one provider yourself*
has the rest.

**Enter on a model selects it and closes the list immediately.** The keyboard returns
to your half-typed draft or the settings page that opened the list. To compare another
model, reopen the picker. Enter with no matching model leaves the list open and changes
nothing. Enter inside a provider fold keeps its controls open, including when it opens
OpenRouter's machines or pins a provider.

Esc closes without choosing another model and restores the draft and frame. Provider
changes already made stay done. The filter is forgotten when the picker closes.

## Where the /model cursor opens — Enter confirms the model in use

Every model list opens on the model it holds: `/model` opens on the model in use,
highlighted and on screen on the first frame, so enter with nothing typed confirms it.
A settings slot or role, a task's model word, home's draft, the task composer's `alt+o`
and a lane list or chip likewise open on their held model. A refresh puts the cursor
back on that model, keeping the typed filter; `ctrl+u` emptying the box returns there
too. If the held model is absent, the cursor rests on the first selectable row, skipping
unavailable notices. `/model <query>` and typing a filter start the narrowed list at
its first row.

The model in use is bold in the accent with no band of its own. The cursor supplies
the highlighted band, and hovering another row lifts that row too. Arrows, page keys
and the wheel stop at the list's ends with the cursor visibly on screen, counting the
headings and extra lines. The wheel walks the open model list, three rows a notch,
in `/model`, settings slots and roles, home's draft and the task composer; the page
beneath stays put until the list closes.

## Model picker filter box and key hints

The model picker's empty filter box reads:

```
filter by name · ctrl+r refresh
```

It says **by name** because that is the whole of what the box does: there is no way to type
a question about speed, price or capability into it (the *models and cost* page, "You cannot
filter the picker by speed, price or capability"). On a frame too narrow for the words it
falls back to `filter`.

**The keys are named on the foot and not in the box**, because a placeholder disappears the
moment you type — which is exactly when you have found your model and want its providers.
The foot follows the cursor and always reads in one order — the keys that move the **cursor**,
then the ones that change the **list**, then `enter`, then the one key that is about neither:
`→ hosts · alt+s sort · enter switch · ctrl+t effort · esc` on a model,
`← back · alt+s sort · enter choose · esc` inside its providers — and `← back · alt+s sort ·
enter unpin · esc` on the provider you are already pinned to, where the same key takes the pin
off again. While you are
mid-typing and the arrow would step over a character, those read `tab providers` and `tab
back` — the foot names whichever key actually works at that moment. What is left in
the box is the name of the box and the one key that is about the LIST rather than about the
row under the cursor.

## Choosing a model and saving it for the next launch

Choosing a model in `/model` sets it on the agent, teaches the surface its context window and tells
the session — compaction fires at a fraction of that window, so this is not decoration —
notes `model · <model>`, and writes the choice into your profile, so the next `codeaf`
opens on it if it is still in the available model list. Otherwise a local launch chooses
an available chat model; with no known models, it holds the draft until discovery supplies
one. Over `--host` the switch takes for the session and is not written down: the
model a remote session opens on is that machine's to resolve.

## What the model picker lists, and what it will not do

At launch, codeaf fetches a connected provider's model list once if it has an empty cached list.
After that, `ctrl+r` asks for a fresh list (see "Refreshing the model list" below).
The list offers models only from usable provider connections: a key, a signed-in
account, or an explicitly anonymous connection such as Ollama. With only Ollama
connected, only its installed models appear. With several providers connected, their
models appear together. An unconnected provider contributes no rows, even when its
public catalog or cache is available.

Each provider contributes its known catalog, or its own cached list while discovery
is warming. A known catalog is authoritative; an empty list never adds built-in
model guesses. Slots still keep only models with their required capabilities.

Filtering is over the model's **name** and nothing else — no word in the box means
anything but itself. It splits your text on whitespace and every word must match, each
scored by the fuzzy alignment every picker on this surface shares: a word that starts an
id, or lands right after a `/` or a hyphen, outranks the same letters sitting loose inside
it. So `ds v4` finds `deepseek/deepseek-v4-flash` and `claude 4.5` finds
`anthropic/claude-sonnet-4.5`, and a tight prefix sits above a scattered match.

**`alt+s` walks the sort and `alt+shift+s` walks it back.** The list is always sorted — it
opens on the name, A to Z — and every column is two presses, its own direction then reversed.
Columns this list published nothing in are skipped, the sorted one wears the arrow, and inside
an open provider fold the same key sorts the providers instead (the *models and cost* page,
"Sorting the model list by a column").

Twelve rows show at a time, under a dim heading line. The list is a **table**: `<id>:<level>`
on the left under `model`, and dim columns to the right of it for what the catalog
published — `via`, `first`, `in/M`, `out/M`, `window`, `t/s`, `elo`, `inputs` and
`outputs`. The last two carry everything the model takes in and gives back, in the
catalog's own words: `text`, `image`, `audio`, `video`, `file`, `speech`, `music`. The heading names the unit, so the figure
under it does not: `$0.18` under `out/M`, `1290` under `elo`. An empty cell means nobody
published that fact; a column no row published is not drawn at all. A price shows only when
both halves are known — a zero means "nobody said", never "free". `text` is never drawn on either
side — every model on this list reads and writes it, so the cell is for what a model can do
**beyond** holding a conversation, and an empty `inputs` cell means text in and nothing
else. `outputs` is not drawn in `/model` at all: a model that answers with anything but
text cannot hold a conversation and is not on that list, so the column every row agrees on
is dropped. A narrow window gives up columns from the right, and under sixty
columns the table gives way to the older `·` tail on a line of its own (the *models and
cost* page, "What each row in the model picker tells you").

Only models you can hold a conversation with are listed: text in and text out. A model
that publishes `["image","text"]` out — a drawing model that also captions — is left out,
and so is a transcription model. A model that publishes nothing is judged by its id.

Limits:

- `/model <slug>` refuses a slug the catalog carries that **cannot hold a conversation**,
  in one line — `openai/gpt-4o-mini-tts cannot hold a conversation — it answers with speech. Still on
  <model>.` — and does not switch. A slug the catalog has never carried is taken as typed.

- **ctrl+t does nothing at all, silently**, on a model whose catalog row does not accept a
  reasoning knob. The level would be an error at the next turn. A row that published
  nothing counts as "does not accept".
- The reasoning level lives on the agent, per model id, so it survives switching away and
  back. `/new` forgets it.
- There is no mouse commit on the picker's rows.

## Refreshing the model list — a new model came out but it is not in /model; the model list is out of date

The list `/model` shows is fetched from the router at most once a day, so a model a
provider shipped this morning may not be in it yet. When the saved list is more than a day
old, codeaf starts with it anyway — starting never waits on that fetch — and fetches the
newer list in the background, so it is there the next time codeaf starts. With the picker open, press
**`ctrl+r`** to fetch the newest list now from the router and every connected provider
that lists models. Each provider's group fills as its answer arrives; one provider's
failure does not stop the others. The placeholder names it — `ctrl+r refresh` —
and when your filter matches nothing the list says `no model matches · ctrl+r fetches the
newest list`. Nothing on screen shows how old the list is; when in doubt, press it.

While it runs, the list's first line reads `fetching the newest list…` and the picker keeps
working: type, move, switch. A second `ctrl+r` while one is out does nothing. It waits at
most fifteen seconds.

When it lands, the list is filtered again by what you typed, the cursor goes back to the
model in use, and the conversation gets one note: `models · 612 · 9 new ·` and up to three
of the new ids, or `models · 612 · nothing new`. A model that left the list is not
mentioned. The new list is saved (`~/.codeaf/v3/models.json`), so the next `codeaf` opens on
it. From a terminal, `codeaf models --refresh` does the same.

If it fails, the list stays exactly as it was and the note says why in one line —
`could not fetch the model list · dial tcp: lookup openrouter.ai: no such host` — and
`ctrl+r` is offered again.

Where it is absent: only `/model` (and the model word in a task's status line, which opens
the same list) has the key. Every other model list — the settings panel's rows, home's `/model` list, and the
task composer's `alt+o` list — does not: there `ctrl+r` does nothing and nothing names it. Over `--host` it works and fetches on this
machine, whose list of names the picker shows.

## /resume — open an earlier conversation

`/resume` (or `/sessions`) opens the picker of earlier conversations. It is the same
surface `codeaf resume` opens on. The list is resolved at that keystroke, so a
conversation you had in another terminal since is in it.

While the list loads, it says `reading saved conversations… · esc cancels`.
You can type a filter immediately or press esc to leave. A late result never
reopens a picker you cancelled, and enter waits until the list is available.

A filter box takes the input line's place. Type to filter, ↑↓ to move, pgup/pgdown by 10.
The filter ranks over the name and the description together, every token matching, prefix
beating substring beating subsequence — which is why typing `migration` finds the session
you never named. An empty box is newest first.

esc leaves the conversation exactly as it was.

Ten rows show, each a name, a description and an age. The name climbs a ladder: the title
the session gave itself, else the first seven words you said in it, else the transcript's
file name — then title-cased, with small words left lowercase and nothing ever
lowercased, so `OpenAI` keeps its shape. A name that is still a `!` command is the
exception: it is shown as typed, clipped only to fit, never title-cased or cut to seven
words. The description is the last thing that happened, capped at 80 columns. The age
(`2h ago`, or a date past a month) is reserved first and never cut. **Ids and file names appear nowhere.**

The cursor opens on the conversation you are already in. enter on another row closes this
agent, interrupting a running turn first, opens the chosen transcript, clears everything
belonging to the old conversation, replays the new one, and notes `resumed <path>`.

**`/resume` follows the project you are in.** Its list is this project's conversations, and
enter on one of them **replaces** the conversation on screen rather than adding to it —
which is the one place this differs from home, where `enter` opens any project's row and
leaves the one you were in running. If you want the conversation you are in kept, go
through home.

**Except for one this terminal already holds.** A conversation open behind the screen is
not reopened and not refused: enter goes straight to it, exactly as `tab` would, and
nothing is closed. The lock the door would meet is our own.

There is no argument form, on purpose: a session is named by a title a model wrote and
lives in a file named after a timestamp, so the only honest way to ask for one is to be
shown them. There is no mouse commit on this list either.

Refusals, exactly as written:

```
resuming is unavailable here
No sessions yet — start one with codeaf chat
already here · <name>
open in another window — go there, or start a new conversation here
resume failed: <error>
close failed: <error>
```

The fourth is a conversation another window is holding open — **no file path is printed**,
and nothing is closed: the conversation you are in is still there. `resume failed:` is now
only for the rest, which are rare.

`already here` is enter on the row you are on; nothing is closed. A directory with no
conversations never opens the picker at all — a modal list with no rows would be a trap.

**`/resume` lists this directory's conversations only.** For every project on the machine
at once, and every conversation in all of them, the command is `/home`.

## /home — every project on this machine

`/home` opens a fullscreen screen of **every project on this machine and every
conversation in them**, which is the one thing `/resume` cannot show you: `/resume` is
"which conversation, here", and this is "what is there at all".

**It is also what a bare `codeaf` opens on.** The conversation the launch picked is loaded
underneath, and `esc` — or `enter` on the row the cursor starts on, which is that same
conversation — drops into it. Home stays out of the way when you named a conversation
(`--session`, `codeaf resume`), on a `--once` or `--host` run, and on a machine whose only
conversation is the one already open. There is no welcome box when home greets you. Not
greeting you is not the same as being out of reach: `/home`, or `space` twice on an empty
box, opens it on a one-conversation machine and on an empty one alike, and over `--host`
it opens the far machine's.

There is no argument form. There are three other ways in: **`alt+1`**, home being the first
of the eight words on the tab bar; **`space` twice** on an empty box; and **`tab`** from any
other place.

**It is seven panels**, in one column under 110 cells, two from 110 and three from 170,
always in one order: an unheaded list of open tabs followed by up to three dimmed
closed conversations, `needs you` (every question waiting on you, a digit answers the
top one from anywhere), `projects` (click a folder to select it for the next message),
`tasks` (the last day's tasks, running or landed, newest first), `since you left` (what landed while you were
away), `spend` (today and the fortnight) and `automations` (every automation that will run
again, soonest first; it and every row open `/automations`).
Which column a panel stands in follows what it holds: the panels with rows fill the **field**
at the left, and the **rail** at the right holds `projects` and `spend` at its top with the
quiet panels under them. An empty panel keeps its heading and one dim line naming what
arrives there.

`↑`/`↓` walk the field, `→` opens a row's verbs and `←` closes them (no arrow crosses
columns), `enter` opens, `esc` closes back into the conversation you came from. **Typing does two things at once**: what you type is a new
conversation waiting to be sent AND a live search over every project on the machine — the
panels give way to the matches, with `start a new conversation: "…"` directly above the box
holding the cursor, so type-and-enter still starts a chat. **A line that starts with `/` is
the third thing typing can be**: a command, run rather than sent (see *Typing a slash to see
the command list*). The box says `› type to search or start something new` and the foot
names the available draft controls:
`alt+p project · alt+e effort · alt+a approvals · alt+k chats · / commands`. The arrow, `enter`, `ctrl+o` and `tab`
keys still work, without hints on this row.

Starting or reopening a conversation from home leaves the screen responsive while
it opens. Your message is sent only after that conversation is ready. If opening
fails, home keeps your draft and shows the reason. Editing or navigating while it
opens cancels that pending transition, so a late reply cannot move you elsewhere
or send the earlier draft.

Search matches conversation names, project names, task titles and **what tasks came to** —
the one-sentence outcome — so `postgres` finds the chat whose work mentioned it, including
the ones no panel is drawing.

**`enter` opens any conversation on the screen, in any project**, and `ctrl+t` on a
conversation's row starts a fresh one in that row's folder; clicking a `projects` row
instead picks the folder your next message from home goes to. The conversation you were in is left
**open** behind it — still streaming, still running its tasks — and the new one is built on
its own workspace with that project's own permissions, crew and spend ceiling. Nothing is
carried across, because a second project is a second conversation rather than this one
moving. `tab` over an empty message box goes back. Home's page has the whole of it.

Refusals, exactly as written:

```
no conversation matches
/new is unavailable here
that folder is gone · <path>
```

`no conversation matches` is a search that found nothing — the `start a new conversation`
row is still there. `/new is unavailable here` is what the typing-to-start box says where no
fresh-session seam exists. The last is `enter` on a row whose folder has been deleted or
moved since its last conversation: home stays up and nothing is opened. **How many
conversations this terminal already holds is never a refusal.** Past twelve, a quiet
one left alone may be let go of; that is not a refusal of the one you asked for.
A task another window is running cannot be stopped from home: its `tasks` row says
`another window` and offers no stop.

## Changing approvals from the message box

Use `alt+a` (Option+A on macOS) or press the approvals cell above the message box to
cycle `asks → guardian → YOLO`. This works on home and in conversations. The keys and
permissions pages describe the scope and meaning of each posture.

`/approvals` and its `/yolo` alias are no longer commands. The `--yolo` launch flag is
unchanged.

## /permissions — what runs without asking

`/permissions` (or `/perms`) lists the answers you have banked, and gives you the way to
take one back. The rows are read from disk at that moment, not held from boot, so a card
you answered in another window five minutes ago is on the list. The permissions page
covers the rules.

Moving in it: ↑ / ctrl+p, ↓ / ctrl+n, pgup / pgdown by 9. A click on a row moves the
cursor there and acts on it; a click elsewhere closes the panel. esc undoes one thing at a
time — an armed row first, then the panel.

The heading is `what runs without asking`, drawn whether or not anything is under it. A
`$` marks a row about one shell command, a `◇` (or `o` in linear mode) a row about a
whole tool. The dim tail carries only what the heading did not already say: `every call`
for a tool row, `block` for a deny, `ask` for a prompt, and nothing at all
for an ordinary shell allow. With nothing banked you get the heading and nothing under it.

Shell command rules keep the order they were written in, because first match wins. Tool
exceptions are sorted alphabetically.

To drop a line, press enter or **d** once: the row's tail becomes `enter again to drop
it`. Press again, or click again, and the line leaves your profile. Moving the cursor
disarms it. The receipt is `dropped · <name>`, with ` · from the next session` appended
when the running session's gate could not be told.

Refusals, exactly as written:

```
the shell command rules do not read back · <error>
the tool exceptions do not read back · <error>
"<name>" is no longer on the list
"<key>" cannot be changed here
```

The two read-back messages are said in the transcript when the panel opens, never as an
empty list.

**These rows are yours, not the policy in force.** Inside a repository that carries its
own approval rules, that project's row replaces yours wholesale at launch — so dropping a
line here changes what you carry everywhere and nothing inside that repository.

**Over `--host`, this page still reads this machine's saved rows, not the other machine's.**
The `◇` cell on the legend is the far session's actual approval posture, but `/permissions` has
no way to list or remove the far profile's individual rules yet. The page does not print a
host-specific warning in this build, so do not treat its rows as the rules governing the
remote conversation.

## /harness — the shapes of work you have saved

`/harness` (or `/harnesses`) lists your saved shapes of work, with what each one is for
and what its runs did. The registry is walked at that moment, so a harness registered in
another window is listed.

Moving in it: ↑ / ctrl+p, ↓ / ctrl+n, pgup / pgdown by 10. A click on a row acts on it; a
click anywhere else closes the panel. esc leaves.

A row reads `◆ name v3` on the left — the version is part of what the thing is — and
dimly on the right the description, then `6 runs`, then the last run in the same two words
`/subharness` uses for it: `2h · finished`, or `2h · incomplete`. A harness nobody has run
draws nothing there — not `never run`, not `0 runs`. A run count with an unreadable newest
trace shows just the count, because "never ran" and "ran, and I cannot read the trace" are
different facts.

enter **prints the harness's card into the conversation** and closes the panel: numbered
steps with the bounds under them, plus `last run` and that run's card when there is one.
It is prose, and prose belongs in the transcript where you can scroll and copy it. The
card keeps the columns it was written in — a line too wide for the frame is cut, never
wrapped, because the indent under a lane is what says which step belongs to it.

Building a harness is a conversation, not a command. This panel only says which ones exist;
`/harness ` with a space picks one to run on a typed request, and `/subharness` lists the
same programs beside everything else runnable here and starts one from its card. While one
is running, a chip with a spinner and its name leads the task strip.

Refusals, exactly as written:

```
harnesses are unavailable here
no harnesses are registered yet — build one in the conversation
```

The first is what you get with no registry wired — a headless frame, and every
`--host` or `--at` session, because the registry lives on the other machine. A plain
launch on this machine and `--no-host` both wire this machine's registry and open the
panel. The second is drawn as the panel's only row, and it is also what a registry that
cannot be read at all shows, rather than an error.

## /<program> — a program codeaf carries, handed a whole task

Every program your build carries is a command of its own: `/<name> <brief>` hands the brief
to that program and starts a task at once, exactly as `/task <brief>` does with codeaf's own
worker. The rows come from the build itself, so there is nothing to install and a build that
carries no program has no such row. With no brief it says its usage:
`usage: /<name> <brief> · hands the whole task to that program`.

Over `--host` the rows are the far machine's build's, and a row you run starts the work there.
The *Programs codeaf carries* page says what one is, what it cannot do, and where its work goes.

## /subharness — the command's two forms, bare and with a name after it

`/subharness` (or `/sub`) opens a filtering list of the programs this conversation can
run — the ones built in, the bundles on disk, and the harnesses you have had designed, in
one list. Typing narrows it over the name, the one line and the cues. `enter` opens that
one's intake card. `esc` closes.

`/subharness <name>` skips the list and opens that one's card. A name nothing answers to
is **not** an error: it becomes the list's filter, so a typo turns into a search.

It takes a name where `/harness` deliberately does not, and the reason is that a
subharness's name is one lowercase word written down in its own manifest — the same string
in the binary, in the store and on the command line — so somebody who knows which one they
want does not have to find it in a list first.

What it says when there are none, exactly as written:

```
no subharnesses here yet — a subharness is a saved program for work that comes round again.
```

That one sentence covers every way of having none — no registry wired, a registry with
nothing in it, and **every `--host` session**, because the registry lives on the far
machine. No list opens behind it. See the *Subharnesses* page for the card and its keys.

## /automations — the list of what runs on a clock, and the typed forms add, edit, run, pause, resume and delete

**Bare, `/automations` opens the automations place** — the same place `alt+7` opens: every
reminder, piece of scheduled work and watch codeaf runs on a clock while it is open, one
row each with its kind, its schedule, where it is now and how its last run went. `enter`
opens a row's history; `→` draws its verbs — `r` run now, `s` stop the run, `p` pause or
resume, `e` edit, `d` delete, `o` open where it was asked. With none saved it opens all the
same, on its heading and
`reminders, scheduled work and watches · "remind me at 6" or "every morning at 9"`.

**With words after it, it is one of six exact forms**, read with no model in between:

```
/automations add leave at 18:00 say "time to leave"
/automations edit 3f2a9c every 30m
/automations run 3f2a9c
```

`pause`, `resume` and `delete` take the id the same way; its first few characters are
enough when no other id starts the same way. `add` and `edit` end on a card —
`save this automation?` or `save this change?` — answered `1 Save` or `0 Don't save`, and
nothing is saved before it. `run`, `pause`, `resume` and `delete` do not ask: typing the id
is the confirmation. Any other first word says
`unknown "<word>" — the forms are add, edit, run, pause, resume and delete`, and a window
that cannot keep automations says `this window cannot change automations`.
*Automations* has every clause and every refusal.

**The command list carries two rows**: `/automations`, whose tail reads
`what runs on a clock · run, pause, edit or delete one`, and `/automations add <title> …`,
whose tail reads `…or add one exactly, read back on a card first`. The `+ /automations` row
in the column on the right puts `/automations ` in your box.

You rarely need the typed forms: say it — "remind me at 6", "every Monday at 9, draft the
weekly update" — and it is proposed on a card. `/standing` and `/orders` are gone.

## /task — start work you can walk away from

`/task --on <computer> <brief>` runs a task in its own copy on a paired computer
running `codeaf serve --take-tasks`, while the chat stays here. Quote shown names containing
spaces: `/task --on "mac mini" Fix the export`. `--best` or `--cheap` may go on
either side of `--on`; `solo` follows the flags. `here` and `this computer`
choose this computer. The flag is offered only where paired tasks are available;
Linux and macOS are supported on both ends, Windows not yet. See *Tasks on
another computer* for placement, the **Run tasks on** default and `run it here`.

`/task <brief>` starts work directly from the words after the command; the brief does not
pass through the conversation model. **Nothing is waited for in front of it**: the task
exists the moment you press enter, the ordinary started-task row appears
(`single task 12 started · …`), and one worker starts on your own sentence — nothing is asked
of you. Two readings then run **beside that worker**, never before it:

- **A model writes the fuller brief** — your sentence kept word for word, with the
  constraints and the done-condition written around it. It reaches the worker a few steps
  in, as one message opening `YOUR BRIEF IS WRITTEN OUT NOW`, and from the moment the
  worker reads it that is the brief and done-condition the work is judged by. If it cannot
  be written, or arrives after the worker has finished, the work simply stands on your words.
- **A small judge reads your words for width.** If it finds separate jobs in them, those
  parts are weighed the way any division is and, where they hold up, handed out to other
  workers while the first one keeps going; the parts appear on the roster as their own
  rows. If it finds one job, nothing happens.

The row is called by the first words you typed for a second or two, and then by a short
name a small model gives it.

When a `/task` runs on the run engine (*The worker harness* page), the row it writes to the
activity page carries the step its worker is on **right now** — the running glyph `◐`, the shell
lead `$` and the command — with the task's `N steps · $0.11` under it. The line is there only
while a step is in flight, and goes the moment the command ends.

`/task` is also a live tag in the middle or at the end: `investigate the flaky test /task`
strips the tag and takes the remaining words through this same road. Backspace
immediately after the tag makes it plain prose.

**A bare `/task` opens the full-screen activity page** — the same place `/history` and `ctrl+.`
open, holding this machine's conversation and task record. It does *not* print a usage line, and
it starts nothing. On a project that has never run one it opens the page anyway, headed
`activity` over one line: `work you send off with /task lands here, and its record stays`. The `+ /task`
row at the foot of the task column types `/task ` into your box, which is why the word on
its own has an answer worth giving.

The *work that runs on its own* page has the brief in full, under *Why my task's brief is
longer than what I typed* and *Why my task is called something I did not type*.

`/task solo <brief>` starts one worker in the same instant and asks for no reading of its
width at all. Its brief is still written beside it.

**`/task adaptive <brief>` is retired**, and it is the only `/task` word that ever opened an
adaptive run. Typing it now starts an ordinary task: your brief is kept exactly as typed —
the word is left in it rather than cut out, because a brief that genuinely opens "adaptive
rate limiting for the api" must not lose its first word — and one dim line says what
happened:

```
/task adaptive retired · the word stays in your brief, and the work starts as one worker that can split as it goes
```

`/task adaptive` on its own, with no brief after it, starts nothing and prints the usage
line instead: `usage: /task <brief> · /task solo <brief>`.

The `task planning` row in `/settings` → Tasks decides what the plain form does:
`sized` is the default and is the behaviour above, and `single` always starts one worker
and does not read its width at all. `solo` typed on the command line overrides the row
either way. Two of the row's old answers are gone — `ask` with the two-choice list it
opened, and `adaptive` with the planner road itself — and a profile still set to either
reads as `sized`.

## What happens when I type /task

The task starts. There is no wait to watch: the started-task row appears as soon as you
press enter and the task's row is on the roster, where you can open its room and see the
worker at work. What you used to wait for — `sizing it up…` and then `shaping the brief…`,
up to half a minute on a thinking model before the task existed — now runs beside the
worker instead (see */task — start work you can walk away from* above). If starting fails,
the error sentence is the only thing written.

## Why is there a line next to my task

The thin `▏ ` hairline at the transcript tail is the forming block, and it is drawn only
while a task you **approved from a proposal card** is coming into existence: the word
`task`, the proposal's name, and a spinning mark with a clock on `shaping the brief…`. It
is a single left hairline, not a box or a task-status border, and it collapses into the
ordinary task row the moment the task appears. A typed `/task` draws no forming block,
because it has no wait in front of it.

## Can I see the brief while it is being written — the preview line under shaping the brief

Not any more. `/task` used to wait on the brief behind `shaping the brief…`, with one dim
row under it showing the newest words — the model's thinking in italics, then the brief
upright — and a window that opened on `→`. That wait is gone, and the line, the italics and
the window went with it: the brief is now written beside the worker, so there is nothing on
screen to preview. An approved proposal's forming block never had a line under it, because
its brief was written before you were asked.

What you can see is the brief itself once it lands: the task's own room carries it in full,
and the worker's transcript shows the message it was handed, opening
`YOUR BRIEF IS WRITTEN OUT NOW`.

## Several tasks forming at once — one block with a row each

Two approved proposals can be forming at the same time. They share **one** block rather
than stacking two blocks at the tail of the transcript:

```text
▏ tasks · 2 forming
▏ ⠙ release notes · 13s
▏ ⠙ nil-map crash fix · 9s
```

The head counts them, and each is one compact row: the same spinning mark, its name, and
its own clock. Each row collapses the moment its task appears. There is nothing to open
and nothing to walk between — the arrows keep their ordinary meaning — and with one task
forming there is no head that counts, only the block described under *Why is there a line
next to my task*. A typed `/task` never joins the block: it has no wait in front of it.

## /history — task history in the activity page, including past tasks

`/history` opens the full-screen `[activity]` place, the same destination as `ctrl+.`,
`alt+4` and a bare `/task`. It lists this machine's conversations and their nested
tasks across projects and earlier sessions. The column beside a conversation holds
that conversation's tasks; the activity page holds the broader record. There is no
`/tasks` command. `/task <brief>` and `/task solo <brief>` start work; `/history`
only opens the record.

The place groups conversation trees under `running` and `completed`, with each
task's state on its row. A conversation with a live or unanswered task stays under
`running`; its tree moves to `completed` when the work settles. The lists start
newest first and their age heading reverses the order. Rows can be folded.

**Type to filter.** Printable keys, including spaces, narrow the list. The box
at the foot says `› type to filter this list`; `backspace`, `ctrl+w` and `ctrl+u`
edit the filter. `esc` clears a filter first, then closes the place. `↑`/`↓`
move through rows. `enter` opens a task this conversation holds in its room;
otherwise it opens that task's record card. `→` opens the row's available
actions. Another window's running task can be opened or located when its row
offers that action.

On a machine with no task record, the place still opens under `activity` with
`work you send off with /task lands here, and its record stays`.

## /crew — the crew panel, and the three seats a task runs on

The crew is the three seats a task runs on: the **worker** that does the work, the
**planner** that structures it, and the **checker** that reads the result. By default all
three are auto — codeaf picks each one for each task, from what kind of work the task is.
**`/crew` never moves the model you talk to**; only `/model` does.

```
/crew
```

opens the crew panel over the conversation — six rows you change in place (the worker,
planner and checker seats, the allowed **models**, the **providers**, the daily **cap**)
and a dim `today` line. `enter` changes the row under the cursor, `esc` closes, `?` lists
every key. On the **providers** row `←`/`→` walk one chip per connected provider and `space`
turns the one under the cursor off or on; the `+` at its end opens `/connect`. The
models page has the panel drawn out and every key (*Crew panel keys*). A seat on auto says
the model it usually runs; a pinned seat wears the pin mark `⌖`. Typed on home, `/crew`
steps off home and `esc` brings you back.

The shortcuts write the same rows and then open the panel with a tick on the row they
changed:

```
/crew · /crew pin <worker|planner|checker> <model[@provider]> · /crew unpin <seat|all> · /crew models <all|open|≤in/out|ids…|+id|-id> · /crew cap <dollars|off> · /crew cap task <dollars>
```

- **`/crew pin <seat> <model[@provider]>`** pins one seat, for every task until you unpin
  it. `@provider` sends it through that connection. A pin outside the allowed models is
  refused. The confirmation names the model you are still talking to:
  `checker ⌖ moonshotai/kimi-k3 · every task until you unpin it · you are still talking to
  deepseek-v4-flash — /model changes that`.
- **`/crew unpin <seat>`** puts the seat back on auto; `/crew unpin all` puts all three back.
- **`/crew models <rule>`** sets which models a seat nobody pinned may be picked from —
  `all`, `open`, `≤1/5` for a price ceiling per million tokens in and out, or a list of ids —
  and `+id` or `-id` changes the rule in force by one word. Bare `/crew models` says the rule.
- **`/crew cap <dollars|off>`** caps what crews may spend in a day. Bare `/crew cap` says the
  cap and today's spend.
- **`/crew cap task <dollars>`** sets the most one task may spend — $5 unless set. A call
  that would take a task past it is not made, and `-yes-spend` does not lift it.

A form that is none of these changes nothing and prints the line of shortcuts:
`/crew cheap · not a crew form · …`. How hard to try **one** task is not a panel setting at
all — it is said with `/task --best` or `/task --cheap`, and `/redo stronger` asks again
after the fact (see *Tasks*).

**The change is live.** The next task uses it — no relaunch. The whole story, from how a
seat is picked to how a profile from an earlier build is migrated, is on the models page.

**That promise is local-session only.** Over `--host` the session resolves its crew from
the other machine, and there is no crew write across the connection — so `/crew` refuses
rather than writing this laptop's profile behind your back:

```
devbox owns the crew · change it on that machine
```

For the same reason a remote window shows no `crew` line in `/status` and none on the
status sheet. Change that machine's profile there.

## /connect — your connected accounts

`/connect` (or `/connections`) opens the connect panel. Its pinned `providers` group
holds every built-in model provider plus every one already connected; the account
catalog groups follow it. The Codex row says `browser`; enter opens the sign-in road and
the waiting card keeps the address available to copy. The other listed providers say what
they need. Pick a row and connect it. There is no argument form. **Custom OpenAI-compatible API** connects a custom provider: it asks for a
base URL, then a name of your own with the host's own spelling pre-filled (`127.0.0.1`
becomes `127-0-0-1`). It asks for a key only if the model-list address answers 401 or 403.
Several custom providers sit beside each other,
each under its name; once one is connected a `+ add a provider` row appears and
the **Custom OpenAI-compatible API** row becomes that provider's edit door. The
[services page](services.md) covers model keys, and the accounts page covers what each
account can do once it is connected.

Refusals, exactly as written:

```
connecting an account is not available over --host yet — the sign-in opens a browser here and the account belongs to the machine over there. accounts already connected on that machine keep working.
```

```
connections are unavailable here
```

```
there is nothing to connect yet
```

The first is the `--host` or `--at` answer. The second means a headless frame has no
connections seam wired; a plain launch on this machine and `--no-host` always wire one.
The third means the catalog came back empty.

The settings panel has a `Connections` tab over the same accounts. It is a different
surface from `/connect`, not a second copy of it.

## Which machine's settings are these

The settings panel shows this machine's profile. Over `--host`, the conversation
runs with the other machine's profile and project rules. Changing local settings
does not silently change the remote conversation's approvals. The panel explains
this split when it opens; configure the remote profile on that machine.

## /settings, /set, /config — opening and navigating settings

`/settings` (or `/set`, `/config`, or ctrl+,) opens a fullscreen page: a tab bar over the
codeaf settings, plus tabs for connected accounts and paired devices. It was the first of the three fullscreen
pages here — the others are `/history` (the activity page, ctrl+.) and `/home` — and **only one
of the three is ever up at a time**: opening any one closes the other two.

Moving in it:

- ↑ / ctrl+p and ↓ / ctrl+n move a row at a time. Headings are stepped over, never landed
  on. pgup/pgdown move 16. home/end jump to the ends.
- ← and → switch sections, clamping at the ends rather than wrapping. **`tab` no longer
  does**: it is the way to the next place — home, AI teams, activity, memory, spend,
  settings — here as everywhere else, and `shift+tab` walks that circle back. The panel's own
  bar is the second one, under the places' bar.
- **Any printable key types into a search box** that filters across all tabs at once,
  grouping matches under faint tab headings and moving the tab bar to the first match's
  tab, so backing out leaves you where the thing lives. backspace,
  ctrl+w and ctrl+u edit the query. The search matches the label, the settings
  key, the description, the value and the tab's name — `spendRail`, `ceiling`
  and `prompt` all find rows.
- enter and space open or change the row; while a search is on, space types.
- A click on a tab word switches tabs. A click on a row **selects** it, and a second click
  on the already-selected row **acts** on it. One press never does both.

Choice settings open a list with the current value marked; Enter or a click chooses
and saves. Text and number editors offer adjacent Save/Cancel controls. Invalid
input keeps the draft and shows its error beside it. Escape cancels an open editor
or choice list without saving.

esc backs out one layer at a time: the search first, then anything the `Connections` or `Devices` tab
has open, then the panel. The head line says `esc close` on the right. The
bottom legend normally reads
`↑↓ move · ←→ tabs · enter change · type to search · esc close`.

Selected and hovered rows share a stable description area with scope and known restart requirements. A `•` (or `*` in
ASCII) before a value means you changed it from the untouched default. `set by <NAME>`
after a value means an environment variable holds it.

A terminal too short to draw the whole panel keeps its head and its foot.

## Where settings are saved

Every change made in the settings panel goes through the settings registry and is
**saved to your global profile**.

So does a change you ask codeaf for. There are **two doors onto one file**: the panel,
and the `change_setting` tool codeaf reaches when you say "hide hints" or
"expand completed tool details". Both go through the same registry, take the same
validation, refuse in the same words, and land in the same `config.json` — so a row you
change by asking is a row you find changed in the panel, and the reverse. `settings` is
the read beside it, listing live-chat rows by the key `change_setting` names. It uses
the same categories and labels as the panel and explains raw write values. Which rows
codeaf refuses to change for you, and why, is on the permissions page.

The project layer, `<workspace>/.codeaf/config.json`, is deliberately not writable from
the panel — or from `change_setting`, which writes your profile only. The foot line says
so:

```
saved to your profile · a project's own .codeaf/config.json is a hand edit
```

So a value set here follows you between projects, and a value a project sets for itself
has to be edited by hand in that file. When a project answers the same row, a write
through `change_setting` says so rather than reporting a change that is not in force.

Over `--host`, opening the panel on any tab but Teams first notes:

```
these rows belong to this machine; the Teams tab is saved on the other one.
```

On the Teams tab the note is `these rows are saved on <machine>.` An older engine, where
that tab cannot be saved over the connection, notes:

```
these rows belong to this machine; this conversation reads its profile on the other one.
```

The panel opens anyway.

## Can I edit team defaults over --host

The **Teams** tab is the one section that edits the other machine. Over `--host` its five
rows (`questions go to the manager`, `team messages wake`, `daily cap per team`,
`team depth`, `sub-team share`) are that machine's defaults, and a change is saved there.
Each value says `from Settings`, the same words a team's card uses when it inherits the
row. The foot line says `a team can override any of these on its card · saved on <machine>`.

An older engine keeps the tab read only and says
`changing them is not available over this connection`. The other tabs stay this computer's.

Refusals inside the panel, exactly as written:

- A row pinned by an environment variable refuses, and the foot says
  `held by <name> — unset it to change this here`.
- The conversation's model and the six capability slots — looking, drawing, speaking,
  composing, filming, voice — are all live here: a pick is saved to your profile and takes
  effect on the next thing that uses it, with no relaunch. The only slots that refuse are
  the **roles** nothing on this surface resolves — planning, verification, naming — and
  they say `that model is chosen where its session is opened`.
- Any refusal from the settings registry is shown on the foot line in the registry's own
  words. Nothing is swallowed.
- A search that matches nothing says `nothing matches`. The `Connections` and `Devices` tabs have their own
  sentences.

## config.json keys are not read — why codeaf says a setting I wrote is ignored

codeaf reads the top-level keys of your profile's `config.json` that a settings row or
the model-provider setup owns. A key nothing reads — a hand-written `models` object, a
spelling from another tool — does nothing, and the defaults apply in its place. (A key
codeaf itself retired is passed over quietly rather than named.) So the conversation says so once, as a note:

```
config.json keys are not read: models, tiers; anything set under them is ignored and defaults apply.
```

It names every unread key, sorted. It is said **once per profile for that set of keys**:
the next launch with the same keys says nothing, and a set that changes — a key added
or taken away — is said again. It is not a tip, so turning tips off in the General
category's `show hints` row does not hide it, and a conversation over `--host` says it about the
profile on the machine running the work. Nothing is rewritten: to act on it, move the
value to the key a settings row names (`settings` lists every one), or delete the key.

## Settings categories — where did Session, Context, Workspace, Display and Providers go

Settings now groups controls by what you want to change:

`General · Models · Memory · Tasks · AI teams · Permissions · Spending · Connections · Devices · Privacy`

General holds appearance, input and updates. Models holds model selection and
advanced routing/context controls. Memory holds `learn from chats and jobs` —
automatic memory learning, on by default unless saved off, with its extra model-call cost — and a link to
the Memory tab. Tasks controls delegated work; AI teams sets defaults
for groups of AI chats. Permissions controls approvals. Spending holds limits.
Connections holds accounts, keys, web search and remote connection settings.
Devices lists your paired computers, renames this one, removes another, and starts
`/pair` from `Add another device`. A paired account on a relay that reports storage permission also has `relay storage`: when off, Enter opens a request and shows its code and link, including from Settings search. Self-hosted storage needs no request.
Privacy holds history, drafts and data-sharing choices.

Old saved keys and values are unchanged. Search accepts old labels and keys,
including settings inside Advanced. The resident's practice, arrival-brief and
tenure controls are gone, with the background routine they tuned. See **Settings** for scope,
activation timing and how an existing profile carries forward.

## Settings categories on a narrow terminal

Wide terminals show a category list beside the controls. Narrow terminals show
a scrolling category bar. The selected category remains visible; `…` indicates
more categories. Left and right change category and the bar follows. Only
visible controls can be clicked. Hover shows row help without changing its value.

Type to search across settings, connection services and paired devices. Escape clears the
search before leaving settings. Advanced controls remain searchable while
collapsed. Escape from an editor cancels its unfinished edit.

## What the number on a settings row is counted in

Settings show units with their values: dollars, seconds, percentages, tokens,
RAM in MB and task counts. The editor explains accepted values and validates
before saving. Zero is not interchangeable between controls: it can mean no
limit, waiting indefinitely or disabling a behavior. Read the selected control's
help before changing it. Invalid input keeps the editor open with an explanation;
it does not silently save another value.

## Changing a row in settings

A settings row is one of four kinds.

**toggle** — enter or space flips it on or off in place.

**cycle** — enter walks a short list of choices, in the registry's own order.

**text** — enter opens a one-line box at the foot. Its legend is
`enter save · empty clears · esc cancel`. A secret row shows bullets, and an unchanged
mask counts as no change — so pressing enter on a row you only looked at does not
overwrite your key.

The line above the box says which row you are changing **and what it will take**, in the
same words the row refuses in: `per conversation · an amount in dollars, like 5 or 2.50 —
or none for no limit`, `ssh reuse · a whole number`, `guardian · one of: off, on`. A row
that only takes text says nothing extra, because "text" is not a fact about a row.

**select** — enter opens the model picker itself, the same component `/model` opens, in
the list's place. It is filtered to the question that row asks: "looking" only offers
models that can see, "drawing" only ones that draw, "speaking" only ones that speak,
"composing" only ones that compose, "filming" only ones that film, "voice" only ones that
hear, and everything else follows the general chat rule. Its legend is
`↑↓ move · enter choose · esc cancel · type to filter`.

Because the picker is the same component, everything true of `/model`'s ranking, its rows
and its ctrl+t effort knob is true here too — **including the providers** on the row that has
them. On **chat model**, `→` or `tab` unfolds the providers serving the model under the
cursor, walks the cursor into them, and `enter` on one pins it, exactly as under
`/model`. The legend says `↑↓ move · → or tab providers · enter choose · esc cancel · type to filter`
on a model and `↑↓ move · ← or tab back · enter choose · esc cancel · type to filter`
inside its providers. The media slots
have no provider row behind them, so nothing unfolds there and the legend does not offer the
key.

While any of those layers is up — the value box, the model picker, the key box on the
Connections tab, the device rename box on the Devices tab — the foot drops `tab next place`, because the layer has taken that key.

## Task model seats and their limits in Settings

Models → Advanced includes the seats door to `/crew`. Its default summary is
`per task $5 · crew daily cap $5.00`; actual saved limits appear when configured.
Change those limits in `/crew`, which owns them, rather than a duplicate setting.

## The roles rows in settings — pinning a role, and del to unpin

The **roles** list is in **Models → Advanced**, alongside "pinned roles". Each row is
one call codeaf makes outside a turn — `title`, `guardian`, `checker`,
`planner`, `designer`, `worker`, `router`, `vision`, `reflex`, and `spellout`, which is the
one of them you ask for yourself with `ctrl+r` (see the keys page) — drawn as
`<role>    <model>`, with `pinned` after it when that role has a model of its own.

The rows are **grouped under the model they follow**: `roles · reflex` and
`roles · small work` under the two rows of those names above, then `roles · worker`,
`roles · checker` and `roles · planner` under the crew's three seats, which the tab draws as
its one **seats** row. The group is the heading, so it is not repeated on every role — which
leaves the widest part of the row for the model id it is there to show.

Stop on a row and the line under the list says **what that role is** and where its answer
came from: `the plan that steers an adaptive run · follows the planner seat (/crew). enter
pins it to a model of its own.` A role under reflex or small work says `follows reflex
above` or `follows small work above` instead.

- **enter** opens the model picker and pins the role to what you choose.
- **del** on a pinned row clears the pin. The legend says `del unpin` while you are on one,
  and del does nothing on any other row of the sheet.
- Typing filters these rows too: they answer to their own names and to the line that says
  what they do — neither of which is in any settings key. Searching for `image` finds
  `vision`, whose description mentions it. Searching for `checker` finds the seat that
  checks finished work; its row and model picker both use that word.

Every pin is written into the "pinned roles" registry row and nowhere else, so the list and
that text box are one setting seen two ways. What each role does and how the tiers work is
in the models page.

## Which model draws my pictures, speaks, films, or looks at an image

Each of those is one row on the **Models** category, and the row is the front door: the model
you pick there is the model that runs. A blank row reads `automatic`, which is not "off" —
it means codeaf picks one for you.

Choosing is resolved at the moment something is actually drawn, spoken or looked at, down
one order:

1. the row you set here (an environment variable of the same name still wins over it —
   `CODEAF_IMAGE_MODEL`, `CODEAF_SPEECH_MODEL`, `CODEAF_MUSIC_MODEL`, `CODEAF_VIDEO_MODEL`,
   `CODEAF_VOICE_MODEL`, `CODEAF_VISION_MODEL`);
2. a role pinned in "pinned roles" — `imagegen`, `speech`, `video`, `vision`;
3. the best model the catalog advertises that publishes the capability;
4. a name this build remembers.

**Looking stops after step 2.** For looking at an image, steps 3 and 4 are never taken: with
no looking row and no `vision` pin, codeaf looks with the model you are talking to when it
can see, and otherwise nothing looks — it never elects another vendor's model for you.

Steps 3 and 4 read one preference list per kind of media, strongest first, and these are
the names at the head of each list — what an `automatic` row actually gets:

| kind | default |
| --- | --- |
| draws | `bytedance-seed/seedream-5-0-pro` |
| speaks | `fish-audio/s2.1-pro` |
| composes | `google/lyria-3-clip-preview` |
| films | `bytedance/seedance-2.5` |

Each list has older names under its leader — `krea/krea-2-medium-turbo` under drawing,
`fish-audio/s1`, `openai/gpt-4o-mini-tts` and `hexgrad/kokoro-82m` under speech,
`google/lyria-3-pro-preview` under music, `bytedance/seedance-2.0-mini` under video — used when
your catalog does not advertise the leader. When the whole list misses, the catalog's own
rows are used — settled ones first: a row whose name marks it experimental (`-exp`,
`-preview`, `:free`, alpha, beta, a stealth vendor) is passed over while any ordinary row
can do the job, because those rows often sit behind a data-policy opt-in your provider
account may not have made. **These are defaults, not choices made for you**: a row you set, or the matching
environment variable, wins over every one of them and is never overwritten.

**Every step is checked against what the catalog says the model can do.** A row or a pin
naming a model that cannot do the job is skipped and the next step is used, so a model that
was renamed degrades to a working one instead of failing at the provider. If nothing on the
list can do it, that ability is simply absent rather than present and failing.

A change here lands on the **next** picture, sentence or film — not on the next launch.

## /manual — how do I read the manual, is there a help page, show me the page about a command, ask codeaf about itself

`/manual` puts a question about codeaf to the model **with the manual open**. The words
after it go out as a turn of the conversation, told to answer out of codeaf's own manual —
the same pages the chat reads whenever you ask what a key or a command does — and to say
which page the answer came from, so you can go on and read that page yourself.

| Typed | What happens |
|---|---|
| `/manual` | asks what codeaf can do, and which pages are worth reading first |
| `/manual how do I change the effort level` | puts that question; the answer names the page it came from |

Your line in the transcript is what you typed — `/manual how do I change the effort level`
— and the answer lands under it the way every answer does. **It is a turn**: it goes to the
model this conversation is on and costs what a turn costs. While an answer is already
coming it steers that turn, exactly as a plain `enter` does.

**On home it opens a conversation first.** Home is not a conversation, so `/manual` there
is one of the commands that *opens a conversation here first* (see the home page): a
conversation opens at the folder named at the right of the keys row and the model on the
rule above the box, home closes,
and the question is sent there. Until 2026-09-22 `/manual` on home printed its answer into
the conversation *behind* home, where nothing could be seen of it — typing it looked like
nothing happening.

**To read a page as it is written, with no model call**, use the terminal: `codeaf manual`
lists every page and `codeaf manual <page>` prints one whole (next section). Until
2026-09-22 `/manual` did that in the conversation too — a bare `/manual` listed the pages,
`/manual <page>` printed one and `/manual <question>` printed the sections that answered
it, spending nothing — and that reading now lives at the terminal alone.

## codeaf manual — reading the manual from the terminal, without a key and without spending anything

The same manual is a command line, for the questions people ask **before** they have set
anything up:

```
codeaf manual                          every page, one per line, with what each is about
codeaf manual permissions              that page, printed as it is written
codeaf manual "who can see my files"   the sections that answer it, labelled with page and heading
```

It needs no API key, makes no model call, opens nothing and spends nothing — so
`what is this`, `what does it cost` and `who can see my files` are all answerable on a
machine where you have not decided yet whether to set codeaf up. Quote a question so your
shell hands it over as one piece.

**Nothing is cut.** A page printed here is the whole page, however long it is — the limits
the chat reads under are about what a model can be handed at once, and a terminal has no
such limit. If a page is longer than your screen, pipe it: `codeaf manual keys | less`.

`codeaf --help` lists it beside the other commands.

## codeaf <command> --help — asking one command what it takes, which is not a failure

Every command in the terminal answers `--help` (and `-h`) with its own usage: the line
that names its shape and its flags, then its flags one to a row, then

```
run `codeaf --help` for every command, `codeaf help env` for the variables.
```

It goes to **standard output** and the command leaves with **0**. Asking a program what
it takes is not a failure, so a Makefile or a CI step that runs `codeaf do --help` to
check the binary is healthy reads a command that worked. This includes the commands that take
no flags at all — `codeaf show --help` and `codeaf cache --help` answer the same way
rather than reading `--help` as a filename or ignoring it.

**A flag that does not exist is still a refusal**, and it is said once, on the **error
stream**, and leaves with **1**:

```
error: flag provided but not defined: -nosuchflag
  codeaf do   "<task>" [-w dir] [--json] [-o file] ...
```

— the sentence, then that command's same usage, so the fix is on the screen beside the
complaint. Nothing goes to standard output, so a script reading the answer never sees a
refusal mixed into it.

The usage one command prints is **read out of the table** `codeaf --help` prints, not
typed out a second time beside the flags, so the two can never disagree about what a
command takes or what its codes mean.

## What codeaf manual refuses at the terminal — a page name that does not exist, and a question with no answer

A **name** you type at the terminal is an exact request, so it gets an exact answer or an
exact refusal — never a near miss quietly shown as though you had asked for it.
`codeaf manual no-such-page` says there is no page by that name, prints the list of pages
there are, changes nothing, and **exits non-zero**, so a script can tell a missing page
from a page it just read.

A **question** the manual has nothing on is a different thing, and it is an answer rather
than a failure: you are told

```
the manual has nothing on that, which usually means codeaf does not do it
```

followed by the list of pages, and the command exits **0** — the manual saying "no, codeaf
does not do that" is a fact about codeaf, not a broken command.

In a conversation `/manual` refuses nothing: the words go to the model, and a question the
manual has no page for is answered by the model saying so. The manual describes **this**
conversation surface. It has no pages about anything else, and the model is told to answer
questions about codeaf out of it rather than out of what it remembers about other programs.

## codeaf --help, and --help on any command — what does this command take, what are its flags, how do I see the usage

`codeaf --help` prints every command and what each is for, then points to
`codeaf help env` for every variable and its default. **Any single command answers for itself the same way:**

```
codeaf do --help
codeaf logs --help
codeaf exec --help
```

Each one prints that command's own line — the shape it is called with, and what its exit
codes mean where it has any — then its flags, one to a line, with what each does and what
it defaults to. It goes to **standard output** and the command **exits 0**: asking for help
is not a failure, so `codeaf do --help` inside a Makefile or a health check reads as a
command that worked. `-h` says the same thing.

A flag that does not exist is the other answer: the refusal said once, then that same usage,
both on the **error stream**, and a non-zero exit.

Flags are written with two dashes for a word and one for a single letter — `--json`,
`--timeout`, `-w`, `-o`. Either spelling is accepted whichever way you type it.

## A command name I typed wrong, and a command I gave nothing to

A word codeaf does not have is answered with the nearest one it does:

```
there is no `codeaf lgos`. did you mean `codeaf logs`?
run `codeaf --help` for every command
```

Two lines, not the whole book — the command list is behind `codeaf --help`, and the
environment table behind `help env` on the same door, where either can be read without the
answer scrolling off the top.

`codeaf do` and `codeaf plan new` with nothing after them say `no goal given` and print
**that command's** line, not every command's. Pipe the task in instead if it is long:
`echo "the task" | codeaf do`.

## Reopening a closed chat is a key rather than a command

There is no slash command that reopens a tab you closed. **`ctrl+shift+t` does it**
— the last tab you shut comes back, and pressing it again walks further back
through the ones before it. The keys page has the whole of it under *Reopen a tab
you closed*, including what a terminal that cannot send the key does instead.

`alt+k` is the other way back: it lists every conversation on this machine, closed
tabs included, and opening a row brings the tab and its draft back too.

## Dismiss task notifications

Routine task completions stay in Tasks automatically, including older conversations.
`/dismiss` hides manually dismissible settled notifications; `/dismiss undo` restores
those dismissals without making routine task completions appear in chat. Pending
`your call` decisions stay visible. Dismissal does not stop work, accept a result,
delete a task, or remove its output. Open Tasks to read results and run details.
With an empty message box, select a task notification and press `delete` to dismiss
just that notification.

## Process history and logs — /processes

`/processes` opens this conversation's running and finished processes. Click a row or
select it with the arrow keys and press Enter to read its log. `/processes <id>` opens
a known process directly. Escape returns from a log to the list, then back to chat.
The sidebar itself only shows running processes, without a completed count.

## Desktop engine methods for cache, autonomy and harnesses

Desktop clients can read the machine build cache through `cache.status` and clean
it through `cache.clean {confirm: true}` after asking you first. Cleaning uses the
same directory and safeguards as `/cache clean now`; builds start cold afterwards.
Conversations and settings are not removed.

`autonomy.get {agent}` lists the terminal's eight question kinds and their saved
rules. `autonomy.set {agent, kind, rule}` accepts ask, decide or recommend with an
optional duration. Confirmation and clarification always ask. These rules belong
to the conversation's project and follow its engine connection to another machine.

`harness.list` lists the latest saved shapes with descriptions and run history.
Choosing a shape belongs to the client's draft tray: there is no `harness.use`
engine method. The terminal panel's selection shows a card; its picker sets a chip.
`agents.run_harness {id, name, text, client_id?}` runs that saved shape with your
next message as its input, through the same runner as the terminal picker.
It returns a turn and ordinary reply events. A running turn refuses as busy;
an unknown name refuses before a turn starts. An engine without the door says
`harnesses are unavailable here`. Attachments stay for an ordinary message.
The optional `client_id` correlates the user entry, as with `agents.send`;
sending it twice still starts two runs when the conversation is free.

Cache and saved-harness listing are machine-local. Running a saved harness uses
the conversation's engine connection when that engine supports it.
## /setup — prepare this machine so a conversation can run here

A conversation carries a record of the tools and services it has used (codeaf builds it by
watching what ran; the agent cannot write it). `/setup` compares that record with this
machine and lists three kinds of line: what is already here, what the agent can install
("needs jq — agent can set it up"), and what is impossible on this machine (a GPU, a
Mac-only toolchain, a service on another network). Impossible lines are shown and never
attempted. For a chat that moved here from another machine it also lists `not brought along:`
the install folders a lockfile rebuilds (`node_modules`, `.venv`) with the command that brings
each back (see "What a moved chat left behind" in home). When nothing is installable and
nothing was left behind, `/setup` says so and does nothing.

## /setup now — install missing tools after a move, with ordinary network access

`/setup now` starts a **setup turn**: the agent installs the installable items and brings back what a move left behind, into user space. A new chat's commands already have the network and this computer's ordinary access; `/setup` is not needed to open the network or to install outside the workspace. Each setup call asks first unless approvals are open (`--yolo` or the allow posture), or the arrival card already approved that exact listed command. The setup approval floor still applies in a host-bound chat. Calls are recorded as external and the turn says `Setup` in `codeaf cell log`.

Limits: a setup turn is never replayed on another machine (the agent does it again there), never attempts impossible items, and can be rewound like any turn. When it ends, codeaf looks at what is now on this machine and updates the record. Existing cells keep their declared class: an older sandboxed cell still has its folder limits and opens its network for the setup turn only. Moving chats and pairing are available by default on Linux, macOS and native Windows on every build with a compatible engine. Pair both computers first. A compatible furrow engine is required. Without a cell there is nothing to set up.

## Why pairing commands do not turn on relay storage — request access in Devices

Hosted relay storage is off by default while its privacy terms are being finished. Pairing alone does not enable it: saved keys, preferences, shared memories, teams, idle handoff and task copies wait. Chats and their files do not wait: they move by blind pass-through between your paired computers while both are running codeaf (*Blind pass-through*). Pairing, device presence, remote control (once it is turned on) and live `--at` still work. After pairing, press enter on **Settings → Devices → relay storage** to ask for approval. A self-hosted relay with `--store` needs no request.
