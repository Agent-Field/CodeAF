# Conversations and teams

## All, team overlays, Teams dropdown and stable tabs

Ordinary Home, saved-session and conversation-switcher navigation opens the original conversation
with no team overlay selected. Clearing the team's visual overlay does not end
membership, change reporting authority, or stop background work.
The composer has no team-recipient hint and the sidebar uses the ordinary task view.

With no overlay, the strip shows **Teams ▾**, even before you have a team. Selecting a team replaces it with a coloured
team chip and a separate **x**. Click the name to switch teams; click x to remove the
overlay and restore ordinary Chats. Clearing selects **All teams** in Teams without
changing membership or background work. The dropdown lists actual teams, with no **None** option,
and, with no team selected, ends with **+ New from this session**, which makes a team of the conversation in front.
The **▦ All** button still opens the independent conversation grid.

The Teams dropdown is the only team selector in Chats; there are no membership buttons
below the strip. Choosing a team restores that team's last conversation and selects the
same team in the Teams sidebar. Selecting a team in Teams selects its Chats overlay
without opening a conversation from the overview. Returning through the Chats navigation
word retains that selection and restores its conversation. Clearing the overlay in Chats selects the All teams
overview. All teams in Teams selects the All teams overlay when the optional global
manager exists; otherwise Chats remains without an overlay. Following a member or interaction from
Teams selects its originating overlay, including conversations shared by several teams.

An overlay shows every member as a tab, manager first, using aliases. Saved members have tabs
before this window attaches their conversations; selecting one opens it and reports unavailable
or locked sessions honestly. Team tabs have no close action: `ctrl+w` keeps them visible and
points to removal in Teams. Without an overlay, ordinary tab close never removes membership.

Each overlay remembers selection and strip browsing separately. Drafts and reading positions
belong to the conversation and are shared across overlays. New members do not steal focus.
Removing the selected membership selects the nearest remaining tab; if none remain, the view
returns to ordinary Chats. Narrow strips keep their scroll arrows and a fixed `▦ All` grid button.

## The conversations view (the wall): how do I see all my conversations at once?

The **conversations view**, opened with `/wall` or `alt+v`, shows every saved, non-deleted conversation,
including dismissed tabs and older archived conversations. It reads the same catalog
as `alt+k`, without the switcher's visible-row limit. Browsing saved cards never
starts work or opens their tabs. Live held conversations update; other cards show
saved previews. Over a hosted connection, saved previews may be unavailable.

## All — the tabs in this view

The permanently right-aligned **`▦ All`** button opens a grid of the conversation
tabs in the current strip, including tabs hidden by horizontal overflow. It does
not add older saved chats, dismissed normal tabs or chats open only in another
window. With a team selected, it shows that team's tab row, including its manager;
without a team, it shows the normal open conversation tabs. Work-room tabs and
an untouched new-chat placeholder are not conversation cards.

The dock's `▦ All` opens the same view. Its heading says `Conversations · open tabs`, followed by the selected
team's name when applicable. The hover hint is
`The grid of tabs in this view`. Use `/wall` or `alt+v` (also `√` on some Mac
keyboards) to browse the full saved library instead.

Cancel with `esc`, `Back`, or `▦ All` to restore the conversation and draft.
Opening a card in All keeps the selected team; opening a card from the full Chats
library enters ordinary Chats. Closing a normal tab removes its card from All;
it remains saved in the full library, and running work continues. Team tab membership follows
the selected team's strip. The toolbar offers `+ New team s`, `Filter /`,
`Columns − +`, `Help ?` and `Back`.

## The tabs dock under the message box

Once a second conversation is open, the row under the message box ends in `▦ All`, the
same door the tab strip has, then one square per open conversation, in the same order as
the tab strip. The square in front is `▣`. The others are `■`, coloured the way the strip colours
a tab: the live colour while it is running, amber while it is waiting on you, and dim
while it is idle. Amber is only for waiting on you. One open conversation draws no dock.

Rest the pointer on a square and that square takes the hover ground. The hint line says
`Go to Shipping the parser · running · click`, with `waiting on you` or `idle` in the
middle. On the square in front it says `Shipping the parser · you are here`. On `▦ All`
it says `The grid of tabs in this view`, as the strip's `▦ All` does,
and the hover ground covers the glyph and the word together: they are one button.

A press on a square goes to that conversation and does not open this view. A press
anywhere on `▦ All` opens the current strip's grid. A press on the
square in front does nothing. On a narrow row the word `All` is the first thing to
go, leaving `▦`. The squares stay, then fewer of them with a `+N`, then the dock is not drawn.

## Reading a tile: title, what it is doing, and the newest lines

A tile reads top to bottom:

- **the title** on the top border, the brightest thing in the tile, after the dots of the
  teams it is in (up to three, then `+N`)
- **one dim line** saying what the conversation is doing now, like `running bash · 2m`,
  `writing` or `? waiting on you · 3m`, or when it last moved, like `updated 5m ago`, and at
  its right end **what the conversation has spent**, like `$0.42`: the same figure its own
  status line shows, the work it started included. A conversation that has spent nothing
  shows no figure, and on a narrow tile the figure gives way before the words do
- **the conversation's own newest lines**, drawn the way the conversation draws them, fading
  with age so the newest are where your eye lands; lines that just arrived are lifted for a
  moment and then settle. A turn a team started shows what the team sent (`◆ manager →
  @api  do` and its words) and the reply, never the note codeaf wrote to start the turn, the
  same as the conversation itself
- a small **activity line** on the bottom border while there is activity to show

A conversation this window can only show as a saved copy (over a shared connection only the one
in front is live) says `seen 6m ago` and draws no spinner.

**A tile that needs you** has the amber border, the only amber in the view, and its body ends
in the question and an `Answer ↵` button. `n` jumps to the next one waiting on you, and the
title bar's `needs you` count does the same when pressed.

## Pointing, focusing and opening a tile

A press on a tile opens its conversation immediately, with no expansion animation.
The first frame shows the full chat and its composer.

The pointer resting on a tile lights it and turns its bottom border into its **action row**:

`Open ↵ ── Select ␣ ── Close x`

`Open` becomes `Answer` on a tile waiting on you. The keyboard has its own **focus**, drawn as
a heavy border; the arrows (or `h j k l`) move it, and the pointer never does. The focused tile
shows its action row too.

## Selecting several conversations

`space` (or `Select` on a tile) picks the focused conversation. Once one is picked, every
tile shows its box, `☐` or `☑`, and a press toggles its selection instead of opening it.

The tray offers `Create team` and `Clear esc`. Outside explicit New team selection, it also
offers `Close views` when a picked conversation has an open tab. Closing views removes those
tabs; the work keeps running, and work in flight is asked about first. Saved conversations
stay in the grid. Clear or `esc` unpicks them all. During New team selection, cards offer only
selection controls, including cards waiting for an answer.

## Teams: named groups of conversations

A **team** is a named group of conversations, such as `harbor`. A conversation can belong
to several teams. The Chats overlay shows all the selected team's members, manager first;
the `▦ All` grid shows the conversation tabs in that selected team's strip.

Create a team with **+ New team** below the Teams sidebar list. **+ Add subteam** beside
Add chat creates one under the selected team. A dedicated dialog over Teams offers Name,
Colour, and an optional searchable Name/Project member list. Click several rows to select them;
filters keep earlier selections. Leave the list unselected to create an empty team and use
Add chat afterward. `tab` changes fields, arrows move through members or colours, `space`
selects the highlighted member, `enter` creates, and `esc` cancels. Manager assignment stays
separate. Duplicate team names are refused; Rename is in Settings.

## Create a team from conversation cards in Chats

In Chats, open **▦ All** and click **+ New team** (or press `s`). The grid enters selection
mode with no conversation automatically picked. Card clicks and `space` toggle members;
filtering keeps selections hidden by the filter. Click **Create team** or press `enter` to
name the team and choose its colour. Zero selections creates an empty team. The naming card
suggests a name; typing replaces the suggestion, `ctrl+r` shuffles it and its colour, and
arrows change colour. `enter` creates and opens the new overview in Teams, without resuming
its members. `esc` cancels naming, then selection, then the grid. Cancelling does not change
memberships or the conversation's draft. Both creation routes use the same saved catalog and
creation rules.

Use **+ Add chat** in the team's overview to add an existing conversation or create one.
Use the member card's **x** to remove that membership with confirmation. Current work finishes,
and the conversation survives with its other memberships. Assign another manager before
removing the current one. **Choose AI manager** selects an existing member; to use a new
conversation, add it first, then choose it. A manager may manage its team's descendants but
cannot also manage an unrelated team or be both the global and an ordinary team's manager.

Selecting a team in the Chats dropdown enables its overlay; the chip's x removes it. Starting a new
conversation while an overlay is selected joins that team; returning to an existing one
changes no membership. Team colours mark memberships and overlays, not the global grid button.

## Team settings and teams inside teams

**Settings** at the right of a selected team's overview opens its name, colour, inherited
settings and overrides. Move a team with
`m` or a drag in the Teams sidebar; each move can be undone briefly. The sidebar and Chats
Teams dropdown show the hierarchy. All teams nests smaller subteam cards inside parent cards.
The grid offers no team settings or hierarchy controls.

## Moving a conversation between teams is written to Traffic

Moving a conversation from one team to another writes one Traffic line on each side:
`@web moved to harbor` on the team it left, `@web joined from ops` on the team it joined.
Moving a whole team under another writes the same kind of line on the team that moved and on
its new parent. A move that does not go through writes nothing. The manager of a team that
gained or lost a member is told on its next wake, from the Traffic it already reads.

**Disbanding a team.** Select it on Teams and choose **Disband** (`c`). The confirmation
names the selected team and every subteam. The conversation grid has no disband shortcut.
Current work finishes. Conversations and other memberships survive; lost reporting memberships
leave conversations independent. The bottom `Show closed` toggle reveals read-only history.
Disbanded teams cannot be reopened. Permanent team deletion removes team records and history,
never their conversations. Permanent conversation deletion removes all its memberships instead.

## Organize: teams suggested for your conversations

Choose **All teams** on Teams and press **Organize**. Its card suggests groupings of open
conversations. Nothing changes until Apply. Suggestions come from two sources:

- **Folders:** two or more conversations sharing a project folder become a suggestion
  named for it. An existing team of that name receives only missing conversations.
  A folder already held together by one team needs no suggestion. This pass is free.
- **The naming model:** one request uses conversation titles, folders and current teams
  for other groupings or additions. Folders win disagreements. It has ten seconds;
  `thinking…` shows while it works, and its reported usage cost appears below when known.

When no naming role is set, the app uses the model you chose and the terminal uses the
conversation’s model; organizing never refuses for want of a naming role.
If the model is unavailable, the card shows `suggestions from folders only`. With no
suggestions it says `Everything is organized` beside Close. Rows start selected.
Arrows move; space or a press toggles; enter or Apply takes the selected suggestions.
Escape, Cancel or a press outside leaves everything unchanged. New teams use the offered names and colours.

After Apply, All teams shows **Organized** and offers **Undo** briefly. Undo removes the
new groups and membership additions from that organization pass. The card may also offer
**Disband 3 quiet teams** for teams idle for a week with nothing waiting. Apply disbands
them; Undo does not reopen them. Organization otherwise only adds memberships: it does
not rename teams or remove conversations. Nothing runs automatically. Press Organize
again to refresh suggestions. The conversation grid has no Organize or Undo control.

## The team switcher on the tab strip — the Teams dropdown and + New from this session

The dropdown is first on the Chats tab strip. With no overlay its label is **Teams ▾**;
with one selected it shows that team's name, colour and a separate **x** to clear it.
The dropdown offers **All teams** when a global manager exists, then the active team hierarchy.
All teams selects the global-manager overlay; it is separate from the team-agnostic `▦ All` grid.
A root without a manager or with a known missing manager transcript has no All teams choice.
The picker has no None option or management actions. With **no team selected**, its last row,
under a rule, is **+ New from this session**: it makes a team at once with the conversation in
front as its manager, selects it, and puts `/helpers` and a default ask in the message box,
replacing what was there (that draft is kept in `/drafts`); enter sends the ask (see *Turn
this conversation into a team* on the team manager page). So
the chip is there even with no teams yet; it is absent only over `--host` to an engine without
teams. With a team selected the row is not offered: it makes a top-level team, and a team inside
another is `+ Add subteam` on Teams.
Closed teams are available through Show closed on Teams, not through this picker.

Selecting a team restores its conversation and horizontal strip position. A new overlay
keeps the current conversation if it is a member, otherwise selects the manager first.
The chip's x restores ordinary Chats and selects All teams in Teams. With no overlay,
the keyboard starts on the first available team; none of the radio marks is selected.
`↑` and `↓` move, `enter` chooses, and `esc` or a press
outside cancels. Long pickers scroll with the arrows or wheel, keeping the selected row visible. On very narrow strips the dropdown gives way to the current tab and
the fixed right-edge `▦ All` button. The grid button shows the current strip's conversation tabs;
it keeps the selected overlay.

## A team's manager

A **manager** is a conversation that runs the team: you talk to it, it sends work to members
and reports progress. Teams offers **Choose AI manager** for existing members and **+ Manager**
when a team has none. In the conversation you are working in, **`+ New from this session`**,
last in the Teams dropdown, makes a new team with that conversation as its manager, and
**`/helpers`** asks it to propose helpers for you to accept, change or cancel. Add a new member first when you need a new conversation to replace
an existing manager. All teams has a dedicated Global manager card. `+ Global manager` creates its optional
conversation. Its reports are the managers of open top-level teams; subteam managers
report to their parent. Its card's `x` deletes the global-manager conversation with the
normal confirmation, preserving every team and its manager. The creation control returns.

In a selected overlay the manager's tab is pinned at the left. It reads `◆ Manager`, or
`+ AI manager` while there is none. The grid does not pin managers or relabel their tiles.
`alt+m` goes to the selected team's manager. A manager can manage descendants of its team,
but cannot manage two unrelated teams. Ordinary memberships in multiple teams are allowed.

A team chat's sidebar offers Tasks and Traffic. A traffic row names its sender and recipient;
in a member's chat that member reads as `you`. Clicking a row opens the interaction in its
conversation. `←` and `→` switch the sidebar view, and `alt+l` shows or hides it.

The **team manager** manual describes manager capabilities. Teams (`/teams`, `alt+2`) shows
member cards, saved updates, recent interactions and decisions waiting on you. Member aliases
and interaction links open Chats with their originating overlay.

## What clicking a team name in a chat does, and how team names and handles are links

In a conversation that is in a team, every **handle** of a member of that team, like
`@security`, is a link wherever it appears: in a reply, in a team's quoted card, in the
surface's own notes and in a team tool's call such as `team_send @security`. So is a team's
name where it is written as a team: `team harbor`, `the harbor team` or `"harbor"`. The
pointer on one puts a ground under it and the hint line says what a press does, like
`Open @security · project branch code… · click`. A press opens that member, resuming it
first when this window does not have it open. A press on a team's name opens the **teams
page** with that team selected: the rail's cursor on it and the pane showing it. The hint
says `Open harbor on the teams page · click`. A closed team is selected with Show closed enabled. Over `--host`, against an engine that has no teams doors, the teams page
cannot open, so the press opens the team-agnostic conversations view instead and the hint says
so. An `@word` that is no member's handle is left as plain text.

## Mention a team or another conversation with @

In the message box, `@` opens the same list files use. Teams are a section of it,
each row a coloured dot and the team's name. Conversations are the next section:
the ones open in this window first, in the tab strip's order, then recent ones. A
conversation in no team is on that list.

The first row is the words **team**, **chat** and **file**. Each is a button with a
background under the pointer and a one-line hint (`only teams · click`). A press
types `@team:`, `@chat:` or `@file:`, and the list keeps only that section.

Choosing a team inserts `●harbor` in its current colour, on home's box too;
a team edit or adoption is reflected on every box.
Choosing a conversation inserts `@handle`, or a short slug of its title when it
has none, and the row's hint is the full title. After you send, both stay links.
A press on the team opens the teams page with it selected. A press on the
conversation opens that conversation. Over `--host`, against an engine with no
teams doors, a press on the team opens the team-agnostic conversations view instead.

The model receives a short digest of each reference: for a team, its members,
handles, states and recent traffic; for a chat, its title, its state and an excerpt
of the last reply. It does not receive the transcript. Mentioning a conversation
does not message it and does not wake it. Your transcript keeps the words you typed.

## Which conversations the @ list offers, and why the one I am in is missing

The `@` list offers every open tab, including other projects, except the chat you
are typing in. Only the window's own front is absent if unnamed with nothing sent,
even if its draft names its tab. Held, restored and side tabs have no such
check. Home and the new-chat page (`+` or `ctrl+t`) leave no eligible chat off: their
sentences open a new one, so the chat behind them is a reference too.

After the tabs come the twenty most recent conversations in this project. They
are read once per opening when no read is pending: a new `@` token, typed or pasted,
or the next letter after `esc`. Openings during a read share one follow-up; the
older answer cannot settle their search. Letters, caret moves and automatic closes
start no read. A prefixed multi-word chat search waits with `looking…` for its
fresh read. Removing the token ends it; the next `@` asks again. After `esc`,
a space or punctuation keeps even a bare `@` closed.
Over `--host` those are the far machine's. An older conversation, or one in another
project, is offered only if it is already an open tab here; otherwise use `/resume`.
The same transcript appears once, even when its folder has a symlink spelling.

The bare `@` keeps eight teams and eight conversations beside the tasks and files;
`@chat:` and `@team:` keep up to thirty-two rows in their section and scroll.

Home has the same sections and prefixes; its first-row words are not buttons, so
type the prefix. Typing or pasting starts the same reads. New rows select the best match unless
you chose a row with the arrows since the query last changed; that choice stays
selected while still offered. A changed query returns to the best match.

Over `--host`, home's unpinned file list offers this machine's files, as a
conversation's list does. The foot and sent sentence use the far workspace.

## Searching the @ list with spaces — @chat:who is

A bare `@` token ends at the first space: `cc @ara on this` is prose, and Enter
sends the whole sentence. `@ ` is no token. Spaces belong to prefixed searches
only: `@chat:who is` finds `who is kim jong il`, `@team:har bor` finds `harbor`,
and `@file:tui3 app` finds `internal/tui3/app.go`. The token may hold up to three
spaces and never crosses a newline, on a conversation's box, home's box and the
new-chat page's box.

Teams, conversations and files match every word, in any order. A word matches
by prefix, substring or letters in order; only the word still being typed
may match by letters in order. Finished words match whole. `@chat:deploy worker`
finds `Cloudflare worker deploy`. Conversations match their title, handle and
slug, never their transcript. Tasks keep their own scorer for the whole query;
they do not use this every-word rule.

A prefixed search of several words that matches nothing closes after its catalog
has been read. Before that it stays open with `looking…` and starts the read.
One word that matches nothing says `no team matches`, `no conversation matches`
or `no file matches`. After a chosen mention, a space or punctuation such as
`,`, `.`, `;`, `:`, `!`, `?` or `)` keeps the list closed: you are writing on.

## Where teams are kept

Teams are saved in your profile, in `teams.db`, every time one changes, and never in
`config.json`. Over `--host` that is the far machine's profile, where the conversations run.
A change writes only the teams it touched, and nothing but a full disk limits how many
teams, members or briefs the store holds. A `teams.json` or `spaces.json` from an earlier
build is not read: teams made before the store start over, and the old file is left where
it is. A teams store that cannot be read is moved aside as `teams.db.unreadable-<number>`
rather than written over, so nothing you made is lost.

## The wall said my team was not saved

A change to your teams shows in this window at once and is saved a moment later. What says
it happened waits for the save: `Made harbor · 2` on the Teams row, `Organized · 1 new team`,
and on the teams page `harbor is closed` or a move's words. When the save is refused (another
codeaf holding the file, a file that would not read, a far machine whose teams kept changing),
those words never show. The row says `harbor was not saved · <the reason>` instead, and the
teams page says `the close of harbor was not saved` or `the move was not saved`. The change is
still in this window, and Undo is still offered where it was.

## Every key in the conversations view

`?` (or `Help ?`) opens a sheet of all of these, and every row on it is a button that does
what its key does.

| Key | What it does |
|---|---|
| `alt+v` | Open or close the conversations view |
| `esc`, `q` | Back one step: the list or card that is up, then the selection, then the filter, then the view |
| `?` | The help sheet |
| arrows, `h j k l` | Move the focus |
| `g`, `G` (`home`, `end`) | First and last conversation |
| `pgup`, `pgdown` | A screen of rows; the wheel moves one row |
| `n` | Next conversation waiting on you |
| `enter` | Open the focused conversation; in team selection, name the selected set |
| `space` | Pick the focused conversation, or put it back |
| `s` | Begin team selection; with selections, open the naming card |
| `x` | Close the focused view, or the picked ones; the work keeps running |
| `tab`, `shift+tab` | Next or previous conversation in the grid |
| `/` | Filter conversations by name; `esc` clears it |
| `-`, `+` or `=` | Fewer or more columns |
| `0` | Columns back to automatic |

In the new-team card: type the name, `ctrl+r` another name and colour, `←` `→` the colour,
`enter` create, `esc` cancel.

In the Organize card: `↑` `↓` move, `space` tick or untick, `enter` apply, `esc` cancel.

## Does deleting a team close its conversations?

No. Permanently deleting a team removes the selected team and every descendant record and
their saved interactions and decisions. Active teams are disbanded first. Their conversations,
context and current work survive as ordinary sessions. Other memberships survive too.
The confirmation names every affected team. Deleting a conversation itself is separate:
`/delete` stops that conversation, deletes its transcript and removes all its memberships.

## Incomplete conversation deletion: retry and recovery

Permanent conversation deletion waits for the conversation and its task-run writers to stop before
removing records. If they cannot stop within the deletion grace, the transcript and memberships
remain and you can retry. A local owner without the safe deletion stop capability refuses:
`This conversation cannot be safely stopped for deletion`. Symlinked task records that point elsewhere are refused before deletion.

After deletion has been committed, a durable cleanup receipt survives any filesystem failure.
Recovery covers both ordinary folders and conversations stored in cells.
The next local start retries those receipts through the same scope and ownership checks. Home
keeps a `(deletion incomplete)` row until cleanup finishes, even if its journal has already gone.
Open that row or use `x` to retry deletion; it cannot reopen the deleted conversation. Pending
cleanup is omitted from the saved conversation grid and membership pickers.

## Does conversation deletion forget saved memories?

No. Deleting a conversation removes its transcript, task records and team memberships. Memories
already saved for a user, project or machine remain available, with their source identity.
Use the Memory tab to forget a saved memory separately. Deleting a team also preserves those memories.


## Ask the chat to start another chat on a different model

Ask “start another chat on kimi-k3 to read the README.” Load the `chats` capability group if needed. The `start_chat` tool takes
`brief`, the complete first message, and `model`, a catalog ID or unique model name.
Omitting `model` saves the requesting chat's configured model in the new chat.
When that model is not listed, the new chat runs for now on the replacement the
requesting chat is using, or else on the first listed model, without saving it.
An unknown or ambiguous name is refused before any chat opens. The new chat opens behind the current one,
with its model and approval posture set before its first message. Your focus stays
in the original chat. Its receipt confirms the request; the terminal reports whether
it actually opened with `started chat · <model>`, naming the model the new chat runs on. This needs an attached interactive terminal that can open chats; app-only sessions do not offer this tool.
Only one attached window can claim each request, so delivery to several windows or
replay does not open copies. A failed launcher is not retried automatically; ask again
to issue a new request. A new independent chat does not report its answer back here automatically; use a task
when that is the desired handoff.

For a teammate, the manager's `team_start` also takes `model`, including for a new
sub-team's manager. Omitting it keeps the profile default. Neither tool rewrites the
profile or changes the requesting chat's model.

## Do my teams show on my other computer?

Team sharing is on by default for paired computers and needs relay storage approval on the hosted service (Settings → Devices → relay storage). Use
**Settings → General → share teams**. Sharing includes teams, members, handles, the
manager and team settings, plus recent Traffic as read-only history. Team changes
show within a few seconds, even with no chat open. The Teams dropdown, Teams page
and `@` list refresh without a restart.
Both computers need to be running codeaf and able to reach the relay. An
unpaired computer or a computer with sharing off keeps its teams to itself.
Turning it off on either computer stops sharing between them: that computer
stops sending and receiving teams and Traffic. What was already exchanged stays,
including teams and encrypted copies in the vault. Unpaired computers are unaffected.
The desktop shows another computer's crew grouped and read-only in its chats.

Opening a remote member from terminal Teams raises `Move this chat here?`
on Home (`move here` moves and opens it; `leave it there` changes nothing).
By default (`idle handoff` is off by default; turn it on in **Settings → General → idle handoff** or with `CODEAF_IDLE_HANDOFF=1`), selecting a released chat on Home also asks **Move here**. With `idle handoff` on, selecting a released chat on terminal Home (`enter`), or opening a
`can_open` row via `agents.open` in the app, opens it directly with no
Move-here step; a live hold or a lapsed hold still asks, including when its holder
was working. Unshared chats, or members under
`--host` / `--at`, name the other computer (`the other computer` until known):
open them there. Local members open like Home without an extra ownership lookup.

A send to one member or manager known to be on another computer is refused until
you bring that chat here. A room post or multi-member send reaches local members
and names anyone skipped (`Not reached: @web (on desktop).`); if all are
elsewhere, nothing is written. Local messages still work when the relay
is down, and may wait briefly while an earlier change finishes uploading.

## Will deleting a team on my laptop delete it on my desktop?

Team sharing is on by default for paired computers and needs relay storage approval on the hosted service (Settings → Devices → relay storage). With **Settings → General →
share teams** enabled on both computers, a deleted team stays deleted. A desktop that was
offline catches up when it reconnects. Renaming its old copy while offline does
not bring the team back. Deleting a team does not delete its conversations.
Turning it off on either computer stops sharing between them. An unpaired
computer keeps its teams to itself.

Edits to different members or different parts of a team can both survive. If
both computers change the same detail, the later change wins. Teams appear in
creation order on both computers. Conflicting handles and parents are repaired
consistently, and a removed member cannot remain the manager.

## Does Traffic sync between computers?

On the hosted relay this needs relay storage approval (Settings → Devices → relay storage).

Traffic sharing is on by default for paired computers through **Settings → General →
share teams**. Turning it off on either computer stops sharing between them.
Traffic from another computer shows its newest history, up to 32 lines per team and at most 16 KiB per team. Across all teams, each computer shares
at most 64 KiB, with the most recently active teams first. It can take up to
about 2 minutes to appear. Text longer than 2 KiB is shortened, with ` …` at
the end. Your original local lines keep their full text.

This is history only: it cannot be answered or acted on here. It never delivers
a directive or question, starts or stops a chat, or wakes a member here. Replies
within the shared history stay linked. As a computer shares newer lines, its
older lines leave this view. They remain on the computer that wrote them until
its ordinary log rotation.

A send only to chats known to be elsewhere is refused. A send with local
recipients is written once and names those not reached. Bring a remote chat
here first (choose **move here** by default, or with `idle handoff` on a released chat opens directly on Home or through
`agents.open` while a live hold or a lapsed hold asks for **move here**, including when
its holder was working) before sending to it. Under `--host` or `--at`,
open it on its computer. Decision details, spending records and working copies
do not travel with Traffic. A decision or escalation whose recipient is
elsewhere is refused before it changes anything. An unpaired computer or one
with sharing off keeps its Traffic to itself. A history link that cannot find its message says it is
on the other computer's history.

## How do I turn on team sharing?

Team sharing waits for hosted relay storage approval (Settings → Devices → relay storage); pairing alone does not enable it. A self-hosted relay with `--store` needs no request.

Team sharing is on by default for paired computers. If it was turned off, open
**Settings → General → share teams** on that computer and choose **on** to resume.
Sharing exchanges teams, members, manager choices and settings, and recent Traffic as read-only history
while the switch stays enabled on both paired computers.
This setting belongs to each computer and does not follow synced preferences.
An unpaired computer or one with sharing off keeps its teams to itself.

Once both computers share teams, team changes arrive within a few seconds while
codeaf runs and can reach the relay; recent Traffic can take about 2 minutes.
Turn **share teams** to **off** to stop all team sharing immediately. Teams already received stay as they are.

## Stop sharing teams with my other computer

Team sharing is on by default for paired computers and needs relay storage approval on the hosted service (Settings → Devices → relay storage). Open **Settings → General →
share teams** on either computer and choose **off**. Turning it off on either computer stops sharing
teams, members, manager choices and settings, and recent Traffic between them immediately.
That computer stops sending and receiving teams and Traffic. Teams already received
stay as they are, including encrypted copies in the vault. Local chats and Traffic
remain available. Retained history from the other computer is hidden until sharing resumes.
This choice stays on that computer and does not follow synced preferences.
An unpaired computer keeps its teams to itself.

To resume sharing, choose **on** on any computer where you turned it off. Both
computers need to be running codeaf and able to reach the relay. Team changes
arrive within a few seconds; recent Traffic can take about 2 minutes.

## First team sharing: backup, duplicate names and global managers

On the hosted relay this needs relay storage approval (Settings → Devices → relay storage).

Paired computers exchange teams automatically while **Settings → General →
share teams** is on, its default. An unpaired computer is unaffected. Before the
first exchange, this computer keeps a copy of its teams as
`teams.before-sharing.json` beside the original, once, never replacing an earlier
copy. If that copy cannot be saved, incoming team changes wait and a sync notice
says it will try again.

If both computers had a team with the same name, both appear with their names
unchanged. Rename one in its Settings to tell them apart.

If both computers had a global manager, the older global team stays global. The
other becomes an ordinary team under it and keeps its active manager. That
manager is not added to former-manager history just because the team changed.
When a conflicting appointment must be cleared, it is recorded in former-manager
history only if that slot is empty or already holds the same appointment. An
existing former appointment stays; the copy made before the first exchange keeps
the original teams. Review manager choices in Teams.

## Does a shared team's spending cap cover both computers?

On the hosted relay this needs relay storage approval (Settings → Devices → relay storage).

A team's spending cap counts spending on each computer separately. Sharing the
team and its cap does not combine the usage meters. A member continued on the
other computer is metered there, while members still running here count here.
For example, a $5 team cap uses separate local totals on the two computers.
Review spending on each computer when work is split between them.

## Pairing with replace: what happens to my teams?

With share teams on, pairing with `--replace` puts this computer's teams aside,
and the newly joined computers supply the team list. Local chats and Traffic stay
here. The receipt says where the teams went:
`This computer's teams were set aside to <path>.`
That copy is named `teams.db.unreadable-<timestamp>` beside the original (or the
older layout's equivalent name). Keep it to recover the original teams.

The chat and a terminal ask before replacement, even when this computer has teams
and no chats: `Pair with your other devices? This computer's existing chats stay
here but stop syncing; shared memories and settings are cleared; with share teams on, teams are set
aside while the other devices supply theirs. Provider keys saved on this computer
stay here.` Only an explicit yes proceeds (`y` or `yes` in a terminal). Without a
terminal, `--replace` goes ahead without asking and prints the receipt. With share
teams off, replacement leaves this computer's teams as they are.

## Preview an agent archive on desktop

The archive preview lists the agent's running work, outstanding tasks, and
automations made in that conversation. Each automation has its own timing.
Archive checks the agent's work again when you confirm. Resolve any outstanding
conversation tasks before putting the agent away.

## Check the price of desktop Organize suggestions

The desktop Organize card can show a price estimate before asking the naming
model for suggestions. Approve the estimate to make the request. Folder
suggestions are free. A changed selection or an expired estimate needs a new
price before the request can run.

## Share a local Afi transcript with an organization member

Use the local transcript's sharing action and choose an organization member.
The copy contains the saved messages from you and Afi at the time you share.
The copy is read-only and you can revoke it. The upload can contain up to 200
messages and must fit within 1 MiB.

## Can Afi look at files on my computer? The Afi tab, Afi's panel, task chats and project files

No. Afi's conversations in the desktop app (the Afi tab, the Afi panel on a
task or a project, and a task's private chat) have no shell, no file or folder
tool and nothing that runs on this computer. They never search your disk, so they never
make macOS ask for Desktop, Documents, Downloads or another folder. The panel's
"What I can see here" says so: "Files on this computer, unless you attach
them."

Afi reads a project's files through the app: `work_files` lists them and
`work_file_read` reads one. A document reads as its text with its comments, a
text upload reads 40,000 characters at a time, and a link reads as its
address. A file of your own reaches Afi only when you attach it to a message:
Afi is sent the file's words under its own name (up to 200,000 characters, and
told when the file is longer), a picture as the picture, and for anything else
a note that it cannot be read here. Your folders and the file's place on disk
are never sent. Work that needs a folder on this computer belongs in an
ordinary chat started in that folder.

These conversations also start no task on this computer: Afi does not hand a
reply over to a task, and moving one into a task is refused with the reason.
A crew member such a conversation's manager starts is kept off this computer
too. An Afi conversation from an older version of the app is kept off it the
next time you use it.

The Afi tab keeps more than the panel does. It still reads and sends your
mail and calendar through the accounts you connected, searches the web and
reads pages through codeaf's reader, and remembers what you told it, and it
still starts and directs crews. Those crews are kept off this computer too.
A connector that runs as a program on this computer (a custom MCP server
started from a command) is not offered to it. Coding, fixing tests or editing
files on this computer goes as a Factory job, or as a task or an ordinary chat
in the project that holds the files; Afi says so when you ask it for one.

### Afi and a crew you started yourself

A crew you started yourself can use this computer, so Afi asks you first, each
time, before its words reach one of its members. When Afi would message such a
member (`team_send`), post to its manager (`team_post`), answer or send up a
question (`team_decide`, `team_escalate`), raise a conflict (`team_raise`) or
read a member's conversation (`team_read`), a permission card shows in Afi's
chat: who it reaches and in which crew ("Send this to @web in harbor?"), and
the exact words. Approve sends it once. Deny sends nothing, and Afi is told you
said no. Nothing is remembered: the next message asks again, and the card has
no "always". If someone joins the crew while you decide, nothing is sent and
Afi asks again. A question Afi asks comes to you rather than to such a crew's
manager. Crews Afi starts itself are kept off this computer like Afi, so it
messages them without asking. The same holds for Afi's panel and task chats,
and for any agent kept off this computer.

Afi adds to a crew it runs only a saved conversation that is kept off this
computer too (`team_add`). Its list of saved conversations names each by id
and title, never by where it is saved, and its search reads titles. A
conversation you started yourself joins one of Afi's crews only when you add
it in the app, and each message Afi sends it then asks you first.

The app opens a conversation kept off this computer only in its own engine.
If one is open in a terminal's codeaf, where it has the terminal's tools, the
app does not join it there: it says the conversation is open in another
window. Close it there, then open it in the app.

## Hand a chat to Factory

Choose the Factory, repository, job title and owner. The job goes into the
backlog with the named local chat's saved messages and a link to its source.
Use the Factory's usual start action when you want it to begin.
