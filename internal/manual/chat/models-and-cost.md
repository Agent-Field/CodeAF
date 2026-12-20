# Models, context, and what it costs

## A fallback list naming only the current model — keep the answer on that model

The `fallback models` row is your list of other models a failed request may try.
If it names only the current model, there is no other model to try: codeaf does
not replace it with a suggestion from the catalog.
Repeating the same model or adding blank rows does not change that choice.
A list containing only blanks leaves the catalog free to suggest another model.

## Lost internet, Wi-Fi disconnected, DNS errors, and waiting for connection

When DNS or a connection attempt fails before the request is accepted, codeaf
shows `waiting for connection`. It pauses requests on that client and checks
whether the configured endpoint is reachable. This is a small request without
your prompt or API key; it does not ask a model to generate anything.

Waiting calls share a check. After each failed check, codeaf waits about one to
one and a half seconds before checking again. Each check has a two-second limit.
When the endpoint first answers, your request resumes immediately. If the check
answers but your request still cannot go out, codeaf waits a little longer
before each further try. A response proves endpoint reachability, not that every
internet service is healthy. No separate public ping service is involved.

Connection recovery waits up to two minutes, or less if that call already had
a shorter deadline. Esc or Stop work cancels your call immediately; other calls
still waiting keep their shared check. If the connection does not return, codeaf
says `connection is still unavailable; try again when connected`.

A picture, video, speech or transcription request shows `waiting for
connection` against the model it asked for, just as a chat reply does. If its
checks answer but the request still cannot go out, codeaf eventually gives up
with `connection is still unavailable; try again when connected`.

Chat, auxiliary requests, document parsing and authenticated media requests use
this recovery for pre-send connection failures. A cut-off reply still follows
the existing stream recovery rules. A lost response to an accepted media job
does not automatically submit that job again. Rate limits keep their existing
recovery policy; invalid credentials, invalid requests and certificate errors are
not repaired by a connection wait.

## Why a longer conversation does not get a full cache discount

When choosing a provider, codeaf can estimate that it still holds some of this
conversation's earlier input. That estimate is capped at the input length the
provider previously reported receiving for this conversation, and at the current
request's estimated length. An unknown earlier length earns no discount. Requests
running at the same time keep their own conversation identity and usage together.

This affects routing estimates; it is not proof of a cache hit. A provider may
evict cached input, and compaction or a rewrite can change earlier text even when
the conversation identity stays the same.

## How do I pick a different model — which model am I talking to, which model is it using right now, and how do I switch or change it

The model in use is the first thing written on the legend line directly above the message
box, with the endpoint answering for it in brackets (`glm-5.3-flash (deepinfra):high ·
◇ asks`; on a `--host` session the machine leads it). There are two doors to the picker:

- type `/model` with nothing after it, or
- press the model's name on that line above the box.

If you have turned the mouse off (`ui.mouse`), only the command works.

**The name you press is the model you move.** Out in the conversation that is the
conversation's model. Inside a running task's room the status line at the very bottom
names *that task's* model — `task <name>` — and pressing it opens the same picker aimed at that task alone,
from its next request onward — and the first time that step has to be rescued, it is
rescued onto your pick. Nothing else moves: not the conversation, not any other task.
See "Changing the model for one task while it is running" on the tasks page. Inside a
task that has finished the name is still there to read and cannot be pressed.

If the task's work is being checked when you press, there is no request left to move:
the pick is saved for the next run and the row keeps naming the model the work actually
ran on. The room shows `next model <id>` while that choice is held.

The picker is a filter box in the input line's place with a short list of models under it.
It is bottom-anchored: the conversation shrinks above it, so nothing pops up over what you
were reading.

Choosing a model does four things: the model is set on the session, the machine running
the session learns that model's context window for compaction, a note appears reading
`model · <model>`, and the choice is written into your profile and the conversation's
saved configuration immediately. Other windows can see that saved model without waiting
for another message.

Over `--host`, the picker and its prices are this laptop's catalog, while the context
window used for compaction comes from the far machine's catalog. The machine doing the
work owns that execution limit even when the two catalog caches differ.

## Desktop chat model picker: main and fallback models

A chat that has used Gmail or Calendar can continue with any model through
OpenRouter (with Zero Data Retention required), or with a local model. See [which models can use Gmail and Calendar data](accounts.md#which-models-can-use-gmail-and-calendar-data).

Each desktop conversation has its own Main and Fallback model. Both use the
searchable model list in the same dropdown; Fallback can be None. The default
pair comes from Settings → Models. Factory managers and steps start with the
same defaults, then keep their own choices: changing one chat does not change
the job, another chat or a later step. A saved pair survives reopening.

Every new request starts with Main. If it fails through the existing bounded
recovery path, the engine can try only the selected Fallback. Successful or
failed fallback use does not replace Main: the next request starts there again.
Same-model retries and budget guards still apply. A one-model launch cannot use
a fallback, and the picker explains that restriction.

The dropdown button names this chat's active model, including provider-confirmed
concrete names. Between requests it shows Main. It never borrows a step's identity
for its manager or prints a list of previous and future models. Missing catalogue
rows keep known ids; an unknown identity is reported as unavailable.

Changing either slot never interrupts a request, including one waiting for its
first token. The new pair applies to subsequent requests. Main/Fallback edits,
using Fallback, and returning to Main produce chronological, dismissible info
notices in that conversation. Notices are durable journal facts outside the
provider transcript. Background titles and memory do not replace chat identity.
Factory Auto/Manual approval automation is separate from model selection.

## Which model is the default — Ollama only, a removed model, or no available models

On a local launch, the opening model comes from the same available chat list as
`/model`. A saved choice, environment value, command-line choice or shipped preference
is kept only if that model is listed. Otherwise codeaf selects the first available
chat model in provider order. With only Ollama connected, that is an installed Ollama
model. With several providers, the default still belongs to their combined list.
Availability replacements apply only to this run. They do not overwrite the
conversation's saved model, main/fallback pair or profile model settings. When
the configured model is listed again, codeaf returns to it automatically.
Until then the replacement stays while it is listed; a refreshed list that puts
another model first does not move the conversation. A hidden chat reconciles availability when it next comes to the front.
Choosing a model yourself, including the replacement already running, saves that
choice as usual.

While every catalog is cold or empty, no default model is displayed and a message
stays in the draft. The picker opens with:
`no available model · connect a provider or refresh /model`.
When a provider's list arrives, codeaf selects an available model. Press Enter again
to send the draft. The replacement is displayed immediately, and each send waits
for that chat's model switch to finish. A failed selection reports
`could not change model · <reason>`; the message still sends once on the engine's
current model, and the next availability check retries the selection.
Refreshing a list or removing a connection also replaces a model
that is no longer listed; existing requests finish on the model they started with.

Remote sessions keep the engine's opening model; this laptop's catalog does not
choose a default for another machine.

## Default models without OpenRouter — ChatGPT only, Claude Code only, Ollama only

codeaf's built-in defaults are OpenRouter models: the conversation model and
the `fallback models` row. Each one is used only while a connected provider can
send it, and lists it when that provider publishes a model list. Without an
OpenRouter key, every default you have not chosen comes from the providers you
did connect instead:

- the conversation opens on the provider's preferred model; when the account does not
  list it, on the first model the account lists, and on a provider that names none
  (Ollama, a custom endpoint), on its strongest;
- the fallback is a different strong model, on the same provider when it offers
  one, else on another connected provider; with only one model, the fallback is
  that model, so a failed reply stays on it rather than moving to a provider you
  did not connect. A provider that publishes no model list offers its preferred
  model and the model its connection check uses (Qwen's `qwen3.8-flash`), so the
  fallback still has a second model.

The **reflex**, **small work** and **knowledge** rows ship empty and follow the
conversation model, so titles, routing, the memory pass and the Library run on
whatever model the conversation opened on.

Strength is read from the provider's published intelligence score or price,
then from the model's name (mini, flash or haiku against pro, opus or max), its
size (8b, 70b) and how many thinking levels it takes, each counted only when every
model in the list has it. With several providers, every default follows the
conversation model's provider: the one you chose, else a hosted provider before a
local server. A model you chose yourself is never replaced.
With an OpenRouter key, or with nothing connected at all, the built-in OpenRouter
models stay exactly as they are.

## Sign in with ChatGPT and use my Codex plan — models, context window, price, limits and expiry

Open `/connect`, choose **Codex**, and finish the browser sign-in. This signs in the way
the Codex CLI does; OpenAI's terms for a ChatGPT plan apply to what runs on it. The
service reads the model list belonging to that account, and a new connection moves this
conversation to `codex/gpt-5.5` when the account lists it, otherwise to the first model the
account lists. Every model from it is qualified as `codex/<slug>`. Without an OpenRouter
key a crew seat on the plan may use any model the account lists; with one, crew seats on
the plan use `codex/gpt-5.5`.

A Codex model's context window is the one that account's model list gives it — `272k` on
every model it lists today — so the status line reads `…/272k` on `codex/gpt-5.5` and
compaction fires from that figure. When the list cannot be reached at sign-in, the four
models codeaf already knows (`gpt-5.5`, `gpt-5.6-sol`, `gpt-5.6-terra`, `gpt-5.6-luna`)
carry that same `272k`. Over `--host` the far machine still compacts at `272k`, but
this screen's meter reads this laptop's own list. When that list has no Codex rows, the
meter keeps the figure of the model you switched from, or shows none if the conversation
opened on Codex. The
conversation file's `call` lines name `Codex` as the endpoint that served each request.

A Codex call has no dollar price codeaf can know. The spend page therefore shows no
invented `$0.00` or unknown-price label; when the backend reports usage, it still counts
the prompt, completion, cached-prompt and reasoning tokens. The plan is paid for outside
codeaf.

## Codex sign-in — cancel while waiting, plan usage limit reached, sign-in expired

While the browser sign-in is waiting, `esc` cancels it and closes the waiting listener;
the conversation stays on its previous model and `enter` on Codex tries again.
The Codex row in `/settings` uses the same cancellation: the first `esc` cancels
the pending sign-in while keeping Settings open; later `esc` presses use the
page's ordinary back-out behavior.

When the ChatGPT plan's allowance is exhausted, the turn says exactly:

```
codex reached your chatgpt plan's usage limit · it resets on its own
```

An expired sign-in says:

```
codex sign-in has expired · /connect or codeaf connect codex signs in again
```

Codex is available on the first-run provider chooser and later through `/connect`.
This sign-in does not add an OpenAI API key, cannot connect a custom endpoint, and does not replace codeaf's own instructions with the
Codex CLI's base instructions. Use the custom-service row for an OpenAI-compatible API.

## Can I switch models while it is replying — I changed the model in the middle of an answer, does it change now or wait?

**Your word wins at the next request, within a second, and never at the next turn.**

It depends on one thing only: whether the request in flight has given you anything yet.

- **Nothing has come back.** It is still reaching a machine, waiting out a pace, or
  walking away from a refusal — the screen has your question on it and nothing else.
  That request is **let go of at once** and asked again on the model you chose. Nothing
  is lost, because nothing had arrived.
- **Something has already come back.** That request **finishes on the model it started
  on**, and everything the work asks for after it is on the new model. Killing a reply
  you are reading would throw away words you have paid for and waited through.

**Thinking counts as something coming back.** If the model is showing you its thinking —
the `thought for …` line, or the thought itself open under `ctrl+e` — that is on your
screen and it is not taken away from you, so your pick rides the next request rather
than cutting this one. It is the same rule and the same reason: codeaf never withdraws
something you are looking at to obey you faster.

The same rule holds inside a task's room, where it matters most: a task step is one turn
and can run for twenty minutes, so "the next turn" would mean your pick did nothing today.
The room tells you which of the two you got — `switching now`, or `the next request takes
it`. See "Changing the model for one task while it is running" on the tasks page.

**If it was already moving, it moves to yours.** When a model stops answering, codeaf
moves the work to another one on its own — a rescue, not a preference. A model you name
while that is happening is the head of that chain: the move goes to yours, the line you
read names yours, and everything after it is read off yours. This holds even when codeaf
has nowhere of its own left to go; naming a model is itself somewhere to go, so the turn
moves instead of ending on "there is nowhere else to try".

**What it does not do.** It does not stop the turn, and it does not throw away anything
already in the conversation: a partial reply that had arrived stays where it is. It does
not reach work that has already finished — a task being checked, or one that has landed,
saves the pick for the next run instead. And it is not the same rule as the thinking
level: a level you change lands on the next thing you ask, because setting a level is not
redirecting work you are watching.

## Does codeaf remember the model I picked, or does it go back to the default?

**It remembers.** The model you last switched to is the model the next `codeaf` opens on,
whether you chose it in the picker, typed `/model <slug>`, or set the conversation row in
`/settings` — all three are the same road.

The order a launch resolves is: `--model <slug>` on the command line beats everything for
that session alone; then the model you last chose; then `CODEAF_MODEL`; then the built-in
default. `CODEAF_MODEL` seeds a model for somebody who has never chosen one and does not
override somebody who has — which is why the settings row stays editable while it is set.

Two things do not persist. Over `--host` the switch takes for the session and is not
written anywhere: the model a remote session opens on is resolved on that machine, from
that machine's profile. And reasoning effort is kept per model for the session, not
written to the profile.

Enter on a model switches to it and closes the picker. Your half-typed draft and the
frame return as they were; the filter text is forgotten. Esc closes the picker without
choosing another model. To go back to the model you were on, open the picker and choose it.

## Moving and filtering in the model picker

Type to filter. The keys:

| Key | What it does |
|---|---|
| ↑ / ctrl+p, ↓ / ctrl+n | move a row |
| pgup / pgdown | move 12 rows |
| left, right, home, end, ctrl+u, ctrl+w | edit the filter text |
| ctrl+t | walk the reasoning effort of the model under the cursor |
| tab, → | open the providers — the providers serving the model under the cursor — and move the cursor into them |
| tab, ← | close them again, back on the model |
| enter | choose the highlighted model and close the list; on an open provider, pin it and keep its controls open |
| esc | close the list without choosing another model; provider changes already made stay done |
| alt+s, alt+shift+s | order the list by the next column, and turn that column round |

## Why left and right arrows do the wrong thing in the model picker — the caret and the providers share one pair of keys

`→` and `←` belong to the providers **unless you are mid-typing**, where they move the caret
through the filter instead. Mid-typing means within 0.6 seconds of the last change to the box,
and every keystroke pushes that out — so the arrows are the caret's while you type and the
tree's once you stop. They are the tree's at the very end and start of the text regardless,
where there is no character to step over, which is why an empty box never waits.

**This is what made coming back out of a fold cost four presses.** With `deep` typed and the
providers open, `←` used to step through `p`, `e`, `e`, `d` before it would close anything.
Now you pause and press it once.

**Any edit takes the caret back** — a letter, `backspace`, `ctrl+w`, a paste — and so do
`ctrl+b`/`ctrl+f`, which are never the providers' keys and so move the caret without changing
your query. `↑`/`↓` do not count as editing. `tab` always opens and closes.

**This is one list with two doors.** `/model` opens it, and so does the **your model**
row at the top of the Models category in `/settings` — the same rows, the same name
search, the same providers under `→`, and `enter` on a provider pins it either way. The media
choices on that tab (**drawing**, **speaking**, **looking** and the rest) open the same
component over their own models, but they have no provider row behind them, so nothing
unfolds under them and the foot does not offer the key.

When a connected provider has an empty cached list, codeaf fetches its model list once
at launch. `ctrl+r` in `/model` asks for a fresh list; the settings rows use the list
already known.

## How do I get back to editing the filter after the arrows started navigating

Type a letter, use `backspace` or `ctrl+w`, or paste: any edit returns the caret to the filter. `ctrl+b` and `ctrl+f` move the caret without changing your query. The model picker's left/right arrows control providers after you stop typing; up/down navigate rows.

## Where the model picker cursor opens — Enter confirms, refresh and ctrl+u return

Every model list opens on the model it holds. `/model` opens on the model in use,
highlighted and on screen on the first frame, so enter with nothing typed confirms.
The settings choices and roles, a task's model word, home's draft, the task composer's
`alt+o` and a lane list or chip follow the same rule. A refresh returns the cursor to
the held model with the typed filter kept; `ctrl+u` emptying the box returns there too.
If that model is absent, the first selectable row is used, skipping unavailable
notices. `/model <query>` and typing a filter start the narrowed list at its first row.

The model in use is bold in the accent with no band of its own. The band belongs to
the cursor, and a pointer hovering another row lifts that row too. Every model list
owns the mouse wheel while it is up: `/model`, settings choices and roles, home's draft
and the task composer walk three rows a notch, clamped at both ends, while the page
beneath stays put. The cursor's row stays on screen with headings and extra lines
included in the window's size.

**Enter on a model chooses it and closes the list immediately.** This applies to the
conversation, a task's model, settings choices and roles, home's draft and the task composer.
The keyboard returns to the draft or page you opened the list from. To compare another
model, reopen the list. With no matching model, Enter leaves the list open and changes
nothing. Enter inside a provider fold keeps those controls open, including when it opens
the machines under OpenRouter.

## Which models appear — only connected providers, Ollama without OpenRouter, multiple providers

Model lists offer only models from connections with a key, a signed-in account, or an
explicitly anonymous endpoint such as connected Ollama. A public catalog or a leftover
cache does not connect a provider. With only Ollama connected, only its installed models
appear; with only OpenRouter connected, only its models appear. With several providers
connected, their lists appear together in provider groups. Removing a connection or its
key removes its models from subsequent lists. A cold catalog never adds built-in guesses.

This applies to `/model`, task rooms, settings choices and roles, Home drafts and the task
composer. Each field still keeps only models with the capabilities it needs. A provider
that cannot list models has a non-selectable notice; `+ add a provider` opens connection
setup and is not a model. That menu includes every built-in provider from initial setup, including
OpenRouter, and labels each `connected` or `not connected`. You can add OpenRouter after
Ollama without repeating onboarding; both catalogs then appear together. `ctrl+r`
refreshes the known lists.

## Searching the model picker by name

**The model picker's box searches the model's name and nothing else.** Filtering splits what you type on
whitespace; every word must match, each scored by the fuzzy alignment every picker on this
surface shares — a word that starts an id, or lands right after a `/` or a hyphen, outranks
the same letters sitting loose inside it. So `ds v4` finds `deepseek/deepseek-v4-flash` and
`claude 4.5` finds `anthropic/claude-sonnet-4.5`, and a tight prefix sits above a scattered
match. Twelve rows show at a time. No word means anything but itself — the speed, price and
capability terms this box used to take are gone, and the section "You cannot filter the
picker by speed, price or capability" says what to read instead.

At launch, codeaf fetches a connected provider's model list once if it has an empty cached list.
Pressing `ctrl+r` in the picker asks for a fresh list (the *commands* page,
"Refreshing the model list"). Otherwise
the list comes from what is already known, in this order: the
catalog the door passed in, or that provider's cached list while discovery is warming.
A known catalog is authoritative. A cold list offers no
built-in guesses; connect a provider or refresh to discover its models.

**The `/model` you typed stays in the box**, drawn as the chip it was, with the filter after
it: `› /model filter by name`. The list is a different box from the one you typed the command
into, and without the chip the line was a `›` and a grey phrase that could have belonged to
any list on this surface. What you type goes after the chip and the chip cannot be edited.

The placeholder in the empty filter box is the only place the overlay explains itself:
`filter by name · ctrl+r refresh` — it says `by name` because that is the whole scope of the
box, and on a frame too narrow for it the words fall back to `filter`. The keys themselves are named on the foot under the list,
where they stay while you type and say what they do on the row the cursor is on

There is no mouse commit on the picker's rows.

## What each row in the model picker tells you — the columns, and what the headings mean

The list is a **table**. The model's id is on the left under the heading `model`, and the
facts about it stand in columns, each with a dim heading that names the unit so the figures
under it do not have to:

| Heading | The column | Spelled |
|---|---|---|
| `via` | the machine that would serve it | `cloudflare` |
| `first` | the wait before the first word | `0.8s` |
| `in/M` | what a million prompt tokens cost | `$0.09` |
| `out/M` | what a million completion tokens cost | `$0.18` |
| `window` | how much it can hold | `1M`, `128k` |
| `t/s` | how fast it writes once it has started | `58` |
| `elo` | its Design Arena score | `1290` |
| `inputs` | what you can put in besides text | `image`, `image file` |
| `outputs` | what comes back besides text | `image`, `speech` |

That is also the ORDER, and it is the order the columns are given up in when the window is
narrow — `outputs` goes first, `via` last. **A column nobody on this list published is not
drawn at all**, heading and all: a catalog with nothing measured behind it shows no `via`,
no `first` and no `t/s` rather than three headings over three hundred blanks.

**An empty cell means the catalog published nothing.** Every row shows every column the
table drew, so a gap is never "it did not fit" — that is the one thing the old ragged row
could not tell you. A price shows only when both halves are known; a zero means "nobody
said", never "free".

A name that begins with `~` — `~deepseek/deepseek-v4-flash-latest` — is not a typo and not
a home folder: `~` is the router's own marker for a *floating* name, one that points at
whichever build of a model is current rather than at a fixed one. The *lanes* page, "A model
name that ends in latest, and the tilde in front of it", says what that costs and where the
speeds behind it are filed.

**The names are measured first and the columns take what is left**, so the id is never
shortened to make room for an arena score — a column goes instead. A name is shortened only
when the window cannot hold the longest one on the list, and then it loses its author first
(`nvidia/nemotron-3.5-lightning` becomes `nemotron-3.5-lightning`) — unless two models on
the list share that slug, which is the one case where the author is what tells them apart.

**Under sixty columns there is no table.** There is no second column to put anything in, so
the row falls back to the ranked tail it always drew: the facts in the same order, joined
with `·` on a line of their own under the name, each in the longest spelling that fits —
`$0.09/$0.18 per M` becomes `$0.18/M` becomes `$0.18`, and `via cloudflare` becomes
`cloudflare`. Nothing is ever half a number either way.

The heading line costs the overlay a line of its own rather than costing you a model:
twelve models still show at a time.

Only models you can hold a conversation with are listed: text in, text out. A model that
publishes `["image","text"]` out (a drawing model that captions) is excluded, and so is a
transcription model (audio in, text out). A row that publishes nothing about itself is judged
by its id against a narrow list of generation and sidecar words.

## Why the via name keeps changing on the model list

It does not, not while the list is open. `via <machine>` on a `/model` row is which
host would typically serve that model, frozen when the list opened — so a turn
running underneath cannot make the names jump, and the `▲0.5s` and `58t/s` next to them
stay still too. Close the list and open it again to see the latest.

The `via` beside the model above the message box is a different fact: that one is who is
answering the turn that is in flight, and it is allowed to move. It carries no rate: how
fast the stream is producing stands at the right of the status line beside the state word
while the turn writes, as `38 tok/s`. An unknown rate or one below 1 token per second
draws nothing; the line never says `0 tok/s`. The work pulse and model rows keep
their rounded `t/s` rates, with a rate that rounds to zero absent there too.

## Why does the model picker keep jumping

The `/model` list you are reading is a saved copy. Typing in the filter still narrows it;
the `via` and the speeds do not rewrite themselves while you look. A turn running
underneath can still update the status line. Close the list and open it again if you
want the latest machines.

## What the inputs and outputs columns mean — image, audio, video, file on a model row

`inputs` is what you can put into the model besides text, and `outputs` is what comes back
besides text, each in the catalog's own word:

| Word | Under `inputs` it means | Under `outputs` it means |
|---|---|---|
| `image` | it takes pictures — screenshots, photos | it answers with pictures |
| `audio` | it takes sound | it answers with sound |
| `video` | it takes video | it answers with video |
| `file` | it takes attachments, a PDF among them | — |
| `speech` | — | it answers with a voice reading words |
| `music` | — | it answers with music |

A model that takes several says them in one cell, separated by a space and commonest
first: `image audio video file`. **The order is codeaf's, not the catalog's** — the catalog
publishes the same set three different ways on neighbouring rows, so echoing it would put
one fact in three places down a column.

**`text` is never shown on either side.** Every model on the `/model` list reads and writes
it — that is what makes it a model you can talk to — so the word would be the same five
cells on five hundred rows, and what a cell is for is what the model can do **beyond**
holding a conversation. **Two empty cells therefore mean text in, text out**, which is also
what a row that published no modalities at all means.

**A word this build has never seen is still shown**, after the ones it knows: the catalog
carries `embeddings`, `transcription` and `rerank` today and will carry something else
tomorrow, and a row that said nothing about a family codeaf did not recognise would be
indistinguishable from a plain text model.

**`outputs` is usually not drawn at all, and that is not an accident of width.** A list
here is always a filtered view of one catalog, and what each list filters on is a
modality — so a modality column can end up saying the same thing on every row, which is
the list's own definition written out once per row rather than a fact about any of them.
Where that happens the column is dropped, head and all:

| List | What `outputs` would say | Drawn? |
|---|---|---|
| `/model` | nothing, on every row — a model you can converse with answers in text and nothing else, so a drawing model that also captions is off the list entirely | no |
| **drawing** | `image`, on every row | no |
| **speaking** | `speech`, on every row | no |
| **filming** | `video`, on every row | no |

`inputs` survives the same test on most lists because it genuinely varies: on `/model` it
has eleven different values across three hundred-odd models, and in the **filming** field
some models take a picture to animate and some take a clip.

**This is only asked of `inputs` and `outputs`,** because they are the only columns a list
is ever chosen by. A price or a window that happens to be the same on every row of a short
list is a coincidence, not a definition, and those columns are always drawn.

**The cells report only what was published — they never read the id.** A model whose name
says `vl` or `vision` but whose catalog row lists no modalities draws two blank cells,
because a cell is a fact about the catalog and not a guess about a name. The **looking**
field does fall back to those two words in a name when a row published nothing, so a silent
`…-vl` row can be offered there while showing nothing under `inputs` here. The two are
asking different questions: the cell says what is known, the field has to decide whether to
offer the row at all.

**On a line with no heading over it the side is spelled out.** `codeaf models`, a frame too
narrow for the table, and a phone all draw the facts as a `·` tail instead — `inputs image
file · outputs image` — and a plain chat model says nothing there either.

## Older names for these — sees, draws, speaks, films, hears, watches, and the reads and makes columns

Rows used to carry one invented verb per modality — `sees` for image in, `hears` for audio
in, `watches` for video in, `draws` for image out, `films` for video out, and `speaks` for
all three of speech, audio and music. They are gone from every row: a verb had to carry
the side as well as the thing, which is six words to learn before a row could be read, and
`speaks` folded three different kinds of product into one word.

For a short while the two columns were headed `reads` and `makes`. They are `inputs` and
`outputs` now.

**None of them survives anywhere.** `sees` and `draws` outlived the rest for a while as
filter words in the model picker's box — typing `sees` kept the models that read images —
and that box now searches names only, so `sees` is four letters to look for like any other.
It still finds `deepseek/deepseek-v4-flash`, because those letters run through that id in
order; it no longer finds a model because of what the model can see.

## Switching model by name in one command

`/model <slug>` switches straight to that slug — no list, no confirmation.

The words after `/model` are read for their **shape**, not for a flag:

| What you type | What happens |
|---|---|
| `/model` | the picker opens |
| `/model deepseek/deepseek-v4-flash` | switches to that slug |
| `/model @cloudflare` | pins the provider that serves your model — the model does not change |
| `/model auto` | gives the choice of provider back to codeaf |
| `/model deepseek flash` | opens the picker with `deepseek flash` already in the filter |

**Anything with a space in it opens the list already narrowed**, because a slug has no
spaces in it — so two words were never a name, and the two sensible words to do with them
are to search names with them. A **single** word is always taken as a slug. Until
2026-09-17 a single word the picker's filter grammar recognised (`fast`, `cheap`, `tools`,
`<1s`, `>50t/s`, `$<0.3`, `fp8`) opened a narrowed list instead; that grammar is gone, and
`/model fast` is now a request to switch to a model called `fast`.

There is one check, and only one. If the slug **is** in the catalog and cannot hold a
conversation — a drawing model, a speech model, a transcriber — codeaf refuses in one line
and the conversation does not move:

```
openai/gpt-4o-mini-tts cannot hold a conversation — it answers with speech. Still on moonshotai/kimi-k3.
```

A slug the catalog has never carried is still **taken at its word**, exactly as before:
codeaf may be offline, or you may be naming a model this build has never listed. In that
case the context window is left alone.

## I changed the model but my task is still on the old one — change the model inside a task

In the conversation, `/model` changes the model you talk to. Inside an ordinary task, `/model` opens the picker for **that task only**, and
`/model <slug>` changes that task. Clicking its model in the status line or
**Task setup** opens the same picker. A filtered `/model` search keeps that
same task scope. The change takes effect at the task's **next request**, which is
within a second of your press and never a whole turn — a task step is one turn
and can run for twenty minutes. If the request the step is inside has given you
nothing yet — still reaching a machine, waiting out a pace, walking away from a
refusal — that request is let go of at once and asked again on the model you
chose, and the room says `switching now`. If anything has come back, including
thinking you can see, it finishes on the model it started on and everything
after it is on the new one, and the room says `the next request takes it`. Other
tasks and the conversation stay as before.

For a completed, incomplete or `your call` ordinary task, the picker saves the
model for when you continue. It does not restart work or change the completed
attempt's recorded model. A queued task takes the choice when it starts.

An adaptive run or its nodes, and a task being read through
another conversation cannot use this model-changing door. `/model` says
`this task's model cannot be changed here` instead of changing the conversation
behind that page. Provider pinning with `@provider` or `auto` remains available
from the conversation's `/model`.

Changing the conversation model does not move existing tasks. A new task's
worker comes from an explicit choice, then the task model setting, then the
crew's **worker** seat — a pin, or the model the crew picked for that task —
and only when nothing answers, the conversation model.

## The crew — which models a task runs on, and /crew

When a conversation opens with a saved default model or `CODEAF_MODEL`,
that choice pins its text calls, including the task worker, planner, checker
and auxiliary calls. A saved default takes precedence over `CODEAF_MODEL`.
Task and daily spending limits still apply.

The crew is three seats: the **worker** that does the work, the **planner** that
structures it, and the **checker** that reads the result. With no default model
pin, all three start in Auto.
codeaf picks each seat for each task: it reads what kind of work the task is — a
**bugfix**, a **complex fix**, **open-ended** work, or **other** — and picks the model for
each seat from what its catalog row says about it, weighed against what the model costs.
Every model a connected provider serves is a candidate, frontier models included, as long
as the allowed models admit it. A model that publishes any index — the intelligence, coding
or agentic index, or an arena rating — is scored on those alone, through learned weights
that ship with codeaf, for that seat on that kind of work; price never counts as ability, so a model
no dearer than another and at least as good on every index they both publish is never ranked
below it. A model that publishes none is scored from its context, release date, licence and
family, never above the average model, and less surely. Each seat weighs a model a little
below its score by how unsure the score is, and a row is scored again when the catalog next
lists new figures for it. How this install's own tasks ended — accepted, kept, redone, failed — moves
a model's score in a seat a little each time, within a bound, and never freezes it. A task it
cannot read with confidence counts as open-ended, because that is where a weak crew costs
the most.

The pick stops where more money stops buying much. Every seat pays for ability, and
open-ended work pays more for it than a fix does, so a small fix usually runs on a cheap crew
and open-ended work buys a stronger model sooner as prices rise. On open-ended and other work
that upgrade goes to the **checker** first — the seat that accepts the work — and the planner
stays on the base model; `--best` upgrades every seat. The worker and the checker are never
simply the cheapest model: their score must reach the ability of the weakest model seen doing
the work, whenever an allowed model's does, and `--cheap` takes a clearly stronger worker when
it costs no more than half again as much. A fix whose report shows **reach** —
more than one file, an API or protocol, language rules, a long report or several repros,
a security defect, existing tests that must keep passing, two of these at least — is a
**complex fix**: its worker is one rung stronger than a simple fix's; its planner and
checker are the fix's own, the line still says bugfix, and a worker you pinned stays
pinned. An issue's own labels count most:
a `bug` label in any spelling (`bug :bug:`, `type/bug`) makes the task a bugfix. The price is the one you
would actually pay: a model you reach through a subscription plan you connected costs
nothing extra, and a local model costs nothing at all, so the crew prefers those routes
whenever one serves the model.

The crew is three seats because those are the calls a task spends most of its money on.
codeaf also makes smaller calls on your behalf — naming a session, the safety gate, memory
— and those follow **the model you chose**. Two rows in `/settings` → Models, **reflex**
and **small work**, let you point them at a cheaper model; both ship empty, and neither is
part of the crew.

**`/model` is untouched.** It is the model you talk to, and nothing about the crew moves
it.

### The /crew panel

Bare `/crew` opens the crew panel: a framed panel over the conversation, with six rows you
can change and one line about the day.

```
╭─ crew ──────────────────────────────────────────────────────── esc ─╮
│› worker    auto · usually glm-5.3-flash                             │
│  planner   auto · usually glm-5.3-flash                             │
│  checker   ⌖ kimi-k3                                                │
│                                                                     │
│  models    ‹ all › (96)                                             │
│  providers ✓ openrouter  ✓ z-ai sub  ✓ ollama local  ○ my-vllm  +   │
│  cap       per task $5 · crew daily cap none                        │
│            the daily limit, $500, still covers everything codeaf    │
│            spends · /budget                                         │
│                                                                     │
│  today $1.84 · 14 tasks                                             │
╰─ enter change · esc close · ? keys ─────────────────────────────────╯
```

- **the seats** — `auto · usually <model>` for a seat codeaf picks, naming the model the
  recent tasks — the last eight — ran there most (`likely` before there is any history,
  and whatever the router would pick now when the usual model is no longer reachable); or the pin mark `⌖` and the
  model, with `@provider` when a route is pinned too. A pin nothing connected can run says
  `unavailable`.
- **models** — which models a seat may be picked from, walked with `←`/`→` in place:
  `all`, `open`, `price`, `custom`, with the number of models each admits in brackets. The
  number counts only models a provider that is on still serves.
- **providers** — one chip per connected provider: `✓` on, `○` off and dim. An API key is
  its plain name, a subscription says `sub`, a model on this machine says `local` when there
  is room, and a custom endpoint is the name you gave it. The `+` at the end opens
  `/connect`. On a narrow window the chips fold to `3 of 4 on`.
- **cap** — `per task $5 · crew daily cap none`: the most one task may spend, and the most
  crews may spend in a day, `none` for no crew daily cap. Under it, the daily limit on
  everything codeaf spends (the first-run screen's **Daily limit**, `/budget`) is named with
  its figure — `the daily limit, $500, still covers everything codeaf spends · /budget` —
  because the crew's cap being `none` does not mean nothing limits the day.
- **today** — what crews spent today and how many tasks ran. Spend that is nothing is not
  drawn (`today 1 task`, never `$0.000`), and a day with nothing in it has no line.

**The allowed models are the models rule less every model no provider that is on serves.**
Turning a provider off takes its routes away, never a model: a model another provider still
serves stays allowed on that route, and the crew's routing and its route costs only ever
use providers that are on. Which providers are off is saved beside the rule, not inside it,
so walking the models row to a new answer never turns a provider back on. A provider you
connect later is on the day you connect it. **At least one provider must stay on**: turning
off the last one is refused under the rows with `at least one provider must stay on`, and
turning off the last one that can route a seat — leaving on only a custom endpoint, which a
pin reaches and the crew never picks — is refused with
`at least one provider that can route a seat must stay on`, unless every seat is pinned to
a provider still on. A
pinned seat whose only provider is off says `provider off` on its row.

With nothing connected the panel says `no providers connected — /connect adds one`; a pin
whose provider is not connected says `unavailable`. A rule that leaves open-ended work
without a strong checker says so under the rows:
`no strong checker among the models you allow · open-ended work will be checked weakly`.
**A pinned checker is the checker**, so the warning asks about the pin alone: a strong pin
clears it whatever else is allowed, and a weak one names itself —
`checker pinned to deepseek-v4-flash · open-ended work will be checked weakly` — even when a
strong model is allowed beside it.

Every change is saved the moment you make it, and the next task uses it with no relaunch.
The changed row wears a tick `✓`, and for five seconds the bottom edge offers `z undo`,
which puts things back exactly as they were.

## Crew panel keys — how to pin, unpin, set the cap or the allowed models on /crew

`enter` is the one verb:

- **enter on a seat** opens that seat's list: `auto — codeaf picks per task` first, then
  the router's suggestion marked with the star and `suggested`, then every model your
  providers reach with its price in and out per million tokens, spelled the way `/model`
  spells it (`$3/$15 per M`), and one provider. Type to
  filter; `enter` pins. **Unpinning is choosing `auto`** — the list opens on it, so it is
  `enter enter`. `→` on a model shows its routes (`any route · cheapest`, then each
  provider); `enter` on one pins the model to that provider, `←` folds them.
- **A model outside your allowed models** is on the list marked `not allowed`. `enter` on it
  says `<model> is not in your allowed models (<rule>) — enter to allow it`; a second
  `enter` adds the model to the rule and pins it.
- **models row**: `←`/`→` step between `all`, `open`, `price` and `custom`, saving each;
  `enter` steps forward too, the way `→` does, until `price` or `custom`, where it opens
  what that answer holds.
  On `price` the row becomes two boxes, `≤ $[ 1 ] in / $[ 5 ] out`; `enter` edits the
  first, `enter` (or `tab`) moves to the second, `enter` saves. On `custom`, `enter` opens
  a checklist of every model your providers reach — models only; providers are the
  providers row's — ticked where the rule admits it: type to filter, `space` or `enter`
  ticks and unticks, and each tick is saved as the shortest rule that says it
  (`open -deepseek`, `all -moonshotai/kimi-k3`).
- **providers row**: `←`/`→` walk the chips, `space` turns the one under the cursor off or
  on (the bottom edge says `space toggle` only on this row), and `space` on `+` opens
  `/connect` — `esc` there brings you back to this row. `enter` opens the providers list: one line per provider with how it bills
  (`api key`, `subscription`, `local`, `custom endpoint`), how many models it serves, what it
  carried today and `on` or `off`; `space` or `enter` toggles the line under the cursor, `z`
  undoes, `esc` goes back to the row. On a narrow window the list drops what it carried
  today first, then the model count, then how it bills; `on` or `off` always stays. The
  list's last line is
  `free routes  off · rate-limited, may log prompts`: turned on, the crew may also use a
  model's free `:free` route, which is rate-limited and may log what it is sent. It is off
  until you turn it on, and it is on the list only, never on the panel's rows.
- **cap row**: type a figure (a digit starts it) and `enter`; empty it and `enter` for none.
  A figure that is not dollars is refused under the rows.
- `z` undoes the last change while the bottom edge offers it; `?` shows every key;
  `esc` goes back exactly one level, and on the panel closes it.
- **Mouse**: a click on a row is `enter`; a click on `‹` or `›` steps the models row; a
  click on a provider chip toggles it; the wheel scrolls a list.
- **Filtering a seat's list** finds a model from the front of its name: a prefix of the id
  or the name comes first, then a word inside it (`flash`), then the letters anywhere inside
  it. A row whose letters only match scattered — `kim` in `grok-imagine` — is shown only
  when nothing matched better.

Typical keystrokes: pin the checker is `/crew ↓ ↓ enter kim enter`; allow open-weight
models only is `/crew ↓ ↓ ↓ →`; a $5 cap is `/crew`, down to `cap`, `5`, `enter`.

The shortcuts do the same writes from the box and then open the panel with the tick on the
row they changed:

```
/crew · /crew pin <worker|planner|checker> <model[@provider]> · /crew unpin <seat|all> · /crew models <all|open|≤in/out|ids…|+id|-id> · /crew cap <dollars|off> · /crew cap task <dollars>
```

### Pinning a seat

`/crew pin checker moonshotai/kimi-k3` pins the checker, and every task from then on runs
its checker on that model until `/crew unpin checker` puts the seat back on auto.
`/crew unpin all` puts all three back.

**A pin may name the provider too**: `/crew pin worker z-ai/glm-5.3-flash@openrouter` sends
that seat through OpenRouter even when a direct connection also serves the model. Without
`@provider` the crew picks the cheapest route that reaches the pinned model.

**A pin outside the allowed models is refused**, in words, and nothing is written — a pin
the rule would have to break is not a pin. And a pinned model none of your connections can
reach is not quietly swapped: the task does not start, and says why.

In `/settings` → Models the three seats are one row, **seats**, which says how many are
pinned, the allowed rule, how many providers are on, the per-task limit and the daily cap; `enter` on it opens the crew panel, and `esc` there
brings you back to the row.

### Which models are allowed

`/crew models` says which models a seat nobody pinned may be picked from. An unwritten rule is `all`.

- **`all`** — every model a connected provider can reach.
- **`open`** — open-weight models only, so no seat is a bet on one vendor's pricing.
- **`≤1/5`** (or `<=1/5`) — at most $1 per million tokens in and $5 out.
- **a list** — `glm-5.3-flash, kimi-k3`: exactly these. A word may be a full id, the name
  after the vendor, or a vendor or provider name.

Any rule can be followed by `+x` and `-x`, read left to right: `open -deepseek` is every
open model but DeepSeek's, and `≤1/5 +moonshotai/kimi-k3` is the price rule with one
exception let in. `/crew models +kimi-k3` or `/crew models -deepseek` changes the rule in
force by one word. A `-x` naming a **provider** — `-openrouter` — takes that provider's
routes away rather than any model; to switch a provider off for the crew, use the panel's
**providers** row, which keeps the choice when the rule changes. A word with `@provider` —
`-glm-5.3-flash@openrouter` — speaks about **one model on one provider**: GLM 5.3 Flash stays
allowed through every other provider that serves it. That is how a tick in the app's
per-provider list of allowed models is kept, so `/crew` reads exactly what the app wrote.

A rule that leaves a pinned seat outside it is **written, and the pin is kept**: until you
allow the model again or unpin the seat, tasks pick that seat as if it were not pinned, and
the panel's `gap` line says `checker pinned to kimi-k3, which the models you allow leave out
· routed until you allow it or unpin it`. Pinning a seat to a model outside the rule is still
refused. A rule that does not parse is refused with the reason — a typo that silently allowed
everything would be a setting somebody thinks is protecting them. When the allowed models
leave a kind of work without a strong enough checker, the panel says so on a `gap` line.

### The daily cap

`/crew cap 5` caps what crews may spend in a day at $5; `/crew cap off` takes the cap
away. The crew **paces toward it**: once half the day's cap is spent, a dearer crew costs
more of the day's quality to justify, so the picks lean cheaper as the cap gets close.

**At the cap a task does not start**, whatever it asks for — `--cheap` and `--best` are
refused the same, because a dollar cap is a cap. In a conversation the task is refused with
the cap, what was spent, and the ways on: raise it or turn it off with `/crew cap`, or wait
until midnight on this machine's clock, when the day's spend starts again from nothing.
`codeaf do` refuses the same way unless you pass `-yes-spend`; `codeaf exec`, `codeaf run`
and `codeaf plan` say one line about it and go ahead.

**Nor does a call that would cross it.** Every call a task makes — its seats', and the
helpers around them, such as the run's closing summary — is priced before it is made:
what the day has spent, plus every call still on its way, plus what this call is expected
to cost, which is never less than what the same model charged for its last call today.
A call that would pass the cap is not made: the task stops on `today's crew spend has reached the daily cap
of $5.00 · raise it with /crew cap`, with what it had done so far. A checker cut off this
way ends on the same sentence.
At the cap, a call whose price codeaf does not know — a model the catalog lists with no
price — is not sent either, and ends on the same sentence. A call that costs nothing — a
free pool, a local model, a subscription plan — is never stopped by the cap, the per-task
limit or the checker's ceiling.

**A checker has a ceiling of its own on each task**: three times its estimate, and never
less than $0.05. A check that reaches it stops there, on `the check stopped at its spend
ceiling of $0.26, three times its estimate, before it finished`, and the task ends
unchecked rather than on a bill ten times its estimate.
Only the checker's own calls count toward that ceiling, whatever model the worker or
planner runs, including a crew whose three seats use one model. The ceiling follows
the checker when it moves to another model.
Each check in a run starts with its own checker ceiling. An earlier check's actual
cost does not raise the estimate held against a later check's ceiling. Every check's
spend still counts toward the whole run's per-task limit and the day's limits.

This cap is the crew's own. The day's limit under `/settings` → Spending counts everything
codeaf spends, and still applies.

### The per-task limit

No ordinary task may cost more than its limit: **$5** unless you set another. `/crew cap task 10`
sets it to $10; on the panel it is the first figure on the **cap** row
(`per task $5 · crew daily cap none`) — `enter` on the row, `tab` to the per-task box, type, `enter`.
A task always has a limit: `none` and `0` are refused, and an emptied box is $5 again.

Every priced call of one task — each seat's, on every model, and the helpers made for it —
counts against one figure: what the task has spent, plus every call of it still on its
way, plus what this call is expected to cost. A call that would pass the limit is not made,
and the task stops on `this task reached its $5 limit · raise it in /crew`, with what it had
done so far. The checker's own ceiling still applies inside it. A raise you give one task
in the app, when its models need more than the limit, is that task's limit, even while it
runs, and the sentence names the raised amount.

`-yes-spend` does not lift it. `codeaf do` holds every run to the same limit, with or
without a routed crew; the flag answers the day's questions and the plan-price question,
not this one.

### Saved routing choices — when the crew is picked by the pareto engine

The crew is normally routed by the learned router, and **nothing else seats a crew unless
you configured it**. In Settings, you can choose a file of fitted routing choices.
Configured, it points the pareto selection engine at the same models your providers reach,
and it picks one model per unpinned seat — the worker seat from its worker class, the
checker from its checker class, the planner from its planner class.

What stays yours, whatever the file says: **a pin always wins** — a seat you pinned never
reads the engine; **a redo routes as before** — `redo stronger` and a redo of a task that
never started are the learned router's to seat; **a learned offset still applies** — a
repository whose class was redone starts above the engine's pick; and **the engine can
only seat what you allow** — its pool is exactly the candidate list the router already
priced and health-checked, so a demoted route, a turned-off provider and an out-of-credit
account all hold for it too.

What happens when the file is missing or bad: the crew is routed **exactly as if no
saved copy were configured** — no half-crew, no refusal, no note. A path that does not load
is refused when you choose it; one that stops loading
later silently falls back. A seat the engine cannot seat (no allowed model passes its
capability gate for that seat) keeps the router's own pick for that seat alone. With no
saved copy row the engine never runs at all, and every crew is byte for byte the crew the
router picked before it existed.

### How hard to try one task — --best and --cheap

The panel says what persists. **How hard to try one task is said in the ask, and sticks to
nothing**:

- `/task --best <brief>` puts the strongest crew the allowed models make on that task.
- `/task --cheap <brief>` puts the cheapest crew that still does the work on it.
- In a conversation, just say so — "do this properly", "cheapest is fine" — and the task
  codeaf hands off carries the word as its `effort` (`best` or `cheap`).
- From a terminal, `codeaf do --best` and `codeaf do --cheap` do the same (see *Running
  from the terminal*).

The next task is back on the ordinary pick.

### What a task says about its crew

A routed task says its crew in ONE line, under the line that says it started, and the line
is rewritten in place while the task goes. When the task lands the line moves to the end of
the conversation, beside the landing, so the cost is where you are reading. When it starts:

```
task 12 crew · open-ended · worker glm-5.3-flash (openrouter) · planner kimi-k3 · checker ⌖ kimi-k3 · est $0.121
```

and when it lands, the same line with what it actually cost beside the estimate:

```
task 12 crew · open-ended · worker glm-5.3-flash (openrouter) · planner kimi-k3 · checker ⌖ kimi-k3 · $0.108 (est $0.121) · not right? /redo stronger
```

The estimate is what crews like this one cost: each seat's token profile for that kind of
work at the model's catalog prices, then moved by what this install's own paid tasks of the
kind cost against their estimates. A seat on a plan, a local model or a free pool adds
nothing to it. No crew estimated over the per-task limit is picked, `--best` included: the
pick is the best crew under it, and the line says `held under the $5.00 task limit` when that
changed it.

A pin sends exactly the id you wrote when the catalog lists it. An id the catalog lists
only as a variant — a dated saved copy — is sent as that variant, and the line says which:
`checker ⌖ deepseek-v4-flash → -0731`.

The first word is the kind of work the task was read as. The worker's provider is named
because it is where the money goes; the planner is named when it is another model than the
worker; a seat you pinned wears the pin mark `⌖`. A task that failed leads its line with
`failed — /redo stronger runs it again on a stronger crew`, and one that spent nothing
names no money. `/task --best` that changes
nothing says `best · already the strongest crew allowed`, and one that does names the rung
(`worker glm-5.3-flash → kimi-k3`).

An explicit stop is different from a failure: its crew line starts with `stopped` and
does not offer `/redo stronger`, because stopping teaches the router nothing about the
crew.

**A seat whose model cannot start moves, inside the task.** When a seat's first call is
refused, the seat goes down its ladder: the same model on its next route, then the next
model for the seat at a similar cost, then the model the last good crew here used, then the
model you are talking to — each of those last two only when your allowed models admit it on
that route, and never a rung on an account that has just said it is out of credit or refused
its key. The line says so first — `running on fallback crew · worker
glm-5.3-flash → deepseek-v4-flash (credit unavailable on openrouter)` — and with nothing left
the task stops on the one thing to do, which leads its line in place of `/redo stronger`
(a stronger crew would meet the same wall): `failed — add credit on openrouter to
continue`, `reconnect openrouter with /connect`, or when the limit resets. What each route did is kept: a route
that refused a model is left out for a week, one at its limit rests until its reset, an
account out of credit is skipped until a paid call on it answers again. Free routes are
off unless you enable them, including after a payment refusal or a low-balance reading.
With free routes off, the task tries eligible connected alternatives or stops with
`add credit on openrouter to continue`; your work stays saved. You can add credit,
connect another provider, or explicitly enable free routes in `/crew`. When enabled,
the line says `free routes in use (may log prompts)`. A rescue never takes a model
whose name says it was tuned for one domain (finance, medicine, law) or is too small for
a seat's work, and a seat tries at most three free pools in a task; a pool at its limit
is not waited on — the seat moves on at once, and with nothing left the task stops on
its action within seconds. A pool that answered at its limit is not asked again in that
task by any seat, and no helper call reaches a route that refused — it is refused before
it is sent. A model the catalog lists at no price that is not a free pool (a stealth or
preview model) is never picked unless you pin it, and neither is a model whose catalog row
carries too little to score it: with no index, rating, release date or lineage to read there
is nothing to rank it on but its price. The line says each seat's net move and
its first cause — `worker glm-5.3-flash → gemma-4-31b-it (credit unavailable on
openrouter; +3 tried)` — and the router's log keeps every rung. A seat that cannot start moves to a model at a similar cost before a
dearer one. A task that ran on an account out of credit and failed ends on the credit action,
not on `/redo stronger`. A free pool can be pinned by name —
`/crew pin worker vendor/model:free` — and picking a model's `free` route in a seat's
list pins that pool, not the paid route beside it.

### When no allowed model can take a seat, or a pinned seat cannot be reached

**The task does not start, and nothing is swapped in.** When no model you allow can do a
seat — every one is left out, unpriced, on a provider that is off, signed out or out of
credit, or resting — the task is refused naming the seat and the one fix, such as `no allowed
model can do the checker role · widen /crew models or pin one with /crew`. It is never started
on the model you are talking to, nor on a model you did not allow. The same is true of a seat
**pinned** to a model you allow whose provider is not connected, is turned off, refused its
key or is out of credit: the task asks you to reconnect, add credit or unpin the seat, and
never moves the seat to another model or provider. (A pin you no longer allow is the one
exception: that seat is picked as if unpinned, and says so.) Closing the conversation
does not start the task and does not drop it. Opened again, it is still waiting on
that same role, with the same reasons and the same pin, and it starts only when you
retry it; stop ends it as not started. Nothing is sent to a model while it waits, and
a pin whose provider is still out of reach stays that pin.

**A direct provider's route is weighed at that provider's own price.** A model a direct
connection serves is a route the crew may pick only when that provider's own model list
published a price for it; a price OpenRouter publishes says nothing about another provider's
bill. Without one the route is not picked by the crew — a pin still runs it.

### Route health

**What each route did is kept, and the next pick reads it.** Every seat's first call is
logged with how it ended, and routes are weighed by it:

- a route that **refused a model** outright — no such model, not allowed on this key — is
  left out for a week;
- a route **at its rate limit** rests until the reset it gave;
- a route that **fails often** is weighed at what those failures cost, so a cheaper route
  that rarely answers can lose to a dearer one that does;
- an **account out of credit** or a **key refused** is skipped by helpers, and the next
  task's first seat call asks it again, once: an answer puts it back at once;
- an **OpenRouter balance read as low** (*OpenRouter credits and free models*) steers
  automatic seats toward free routes only if you enabled them. With free routes off,
  a small positive balance remains usable until a payment refusal or a known-zero
  account says otherwise. With free routes enabled, the crew may use them and its line says
  `free routes in use (may log prompts) · credit unavailable on openrouter`. The balance is
  read again at every launch while it is low, so a top-up puts routing back to ordinary.

Helper calls — summaries, briefs, a landing's answer — never go to a route health says will
not answer: they are handed the router's own pick for the seat, or its rescue, instead.

### Redo stronger

`/redo stronger` runs the last task again ONE RUNG stronger: every seat keeps what it ran,
and the one seat whose next model up buys the most moves to that next model — never to the
top of the catalog in one step. The line says the rung it took (`checker glm-5.3-flash →
deepseek-v4-flash`); a second redo takes the next rung. It is one task's ask — your pins and
your allowed rule are untouched — and a crew already at the strongest the allowed models
make says so and starts nothing. A task still running cannot be redone; stop it first.

**A task that never started is asked again, not escalated.** When no seat answered a single
call — the route refused it, the account was out of credit — nothing ran to be too weak, so
the redo takes the next-best models at the same cost.

**It also teaches the crew.** A redo says the crew under-served that kind of work in that
repository, so the next task of the same kind there starts a rung higher — at most three
steps — and a step comes off after one accepted task of that kind, so work that was
under-served once is not overpaid for ever. A task counts as accepted when it finished and
its result was not refused: merged, kept on its branch, or an answer with nothing to land.

Every decision and how it ended — accepted, redone stronger, or not kept — is written to
the router's log beside your settings, `router-events.jsonl`, which is what the panel's
recent tasks and today's spend are read from.

### A profile from before the crew was picked per task

Earlier builds set the crew with a preset word, a model family and a pick word. A profile
that still carries them is migrated once, on the first launch of this build, and told in
one line:

```
your crew is auto now · codeaf picks the worker, planner and checker for each task · /crew to see it
```

The preset and pick words, and a seat row that said `auto`, become auto. A seat holding
any model id stays pinned — even an id an old preset shipped, since nothing on the row
says which hand wrote it — and a profile with pins is told so instead
(`kept your pins: worker …, planner …, checker …`). A profile with nothing retired on it
is not touched. A family of
`open` becomes the allowed rule `open`; the default family needs no rule.

### The roles under each row

Directly under the **pinned roles** row, `/settings` → Models lists **every registered
role**, grouped under the row answering it, saying which model comes out:

| role | row | what it is |
| --- | --- | --- |
| `reflex` | reflex | reads each finished turn — what to remember, and where the work stands |
| `title` | small work | the name a session gives itself |
| `worker` | worker | one node of an adaptive run, and the worker of every task |
| `guardian` | small work | is this one tool call plainly safe |
| `router` | small work | whether a turn should have been work |
| `taskname` | small work | the two or three words a task is called |
| `insight` | small work | the model every page AI writes with (the desktop app's repository notes, answers and themes) |
| `insight_notes` | small work | a repository's notes since you last looked; unpinned, it follows `insight` |
| `insight_ask` | small work | an answer to a question about a repository; unpinned, it follows `insight` |
| `insight_themes` | small work | the themes in a repository's backlog; unpinned, it follows `insight` |
| `insight_pipeline` | small work | a pipeline's steps written with AI; unpinned, it follows `insight` |
| `insight_views` | small work | a factory's topic views; unpinned, it follows `insight` |
| `insight_factory_read` | small work | the read of what arrived in a factory; unpinned, it follows `insight` |
| `insight_factory_scout` | small work | a closer look at what arrived in a factory; unpinned, it follows `insight` |
| `checker` | checker | whether finished-looking work is actually finished (older pins may keep their former spelling) |
| `vision` | checker | reads images for a model that cannot see them |
| `shaper` | checker | the brief a task you started yourself is given |
| `careful` | checker | a part of a task that needs judgement |
| `repair` | checker | the second go at work a check found gaps in |
| `planner` | planner | the plan that steers an adaptive run |
| `designer` | planner | writes and reviews a harness page |
| `routerconfirm` | planner | a second look before work starts itself |
| `markreader` | planner | what is left of an answer that is being taken out of your hands, drawn as parts |
| `handoff` | planner | the instruction a handed-over turn gives whoever finishes it |
| `division` | planner | the parts a worker hands its own work out in |

The list is built from what is registered in the running binary, so it is the truth about
this build rather than a table someone kept up to date. Stop on a row and the line under the
list is that role's own description followed by which row it follows. A role on a crew seat
that has no task in front of it — a title, a check outside any task — is answered by the
seat's pin, or by the model the crew would pick for work of no particular kind.

**What the planner's roles have in common is that one answer decides what all the other
calls do.** A planner that cuts badly spends a whole run on work nobody wanted; a designer
that writes badly puts a wrong answer on the menu with a name on it; `routerconfirm` stands
between a cheap model's "that should have been work" and a task starting itself, and it is
asked on nothing else, so it costs a call only where something was about to be spent;
`division` reads a task's parts before any of them exists, and every turn every part ever
takes runs on the brief it leaves behind.

`markreader` and `handoff` are the two calls a long answer makes (*Tasks*). `markreader` is
asked **at most once during an answer** — only when that answer can no longer work where it
is: its context full, the loop watch already spent, or the wall run out — plus once at the end
of any answer that touched a tool at all. It reads the account of the work and says what is
left of your question. **It runs beside the work rather than stopping it**: the next step of
the answer goes out immediately and the reading happens alongside it. What it draws is the
list the work carries on with; the step it lands beside is stopped either way, because the
decision to stop was taken before it was asked. **A long answer no longer buys one of these
every ten rounds**: the two earlier moments cost no call at all now — codeaf tells the model
what its answer has run up and the model decides for itself (*Tasks*, under *An answer that
runs long is told*). `handoff` writes the instruction the task
opens on when an answer is handed over. Both sit on the planner for the same measured reason:
a cheap model asked "is this finished" answered `(done)` about half-finished work 15 times out
of 18, and that is the one answer that quietly drops a handover you were owed. There is no
cheaper reading of that question — there is only a wrong one.

**`careful` is not a call at all** — it is the model a *part* of a divided task runs on when
the worker graded that part careful (*Tasks*). It sits on the checker beside the audit for
the same reason: the failure it guards against is work that looks finished and is quietly
wrong.

## The model family row — open or all, and the /crew models rule it became

Until 2026-09-24 a crew could carry a **model family** row alongside the preset word. It
said `open` or `all` — which shelf of models the preset drew from: `open` meant only the
open-weight rows, `all` the whole table. The row is retired: no build reads it any more,
and a profile that still carries one is migrated on its first launch under this build.

- A family of **`open`** becomes the allowed-models rule `open` — `/crew models open` —
  because that is exactly what it meant: the models the person would accept.
- A family of **`all`** becomes nothing: it is the default, and the default rule needs no row.

The same choice lives on today in the **models** row of `/crew`, walked `←`/`→` through
`all`, `open`, `price` and `custom`, or as `/crew models <rule>` — the **models** row
and the old `model family` row mean the same thing: which models the crew may pick
from. A profile that once said
`open` reads as the rule `open` there; one that said `all` reads as the default `all`.

**Why the crew word can read `custom` after a flip.** Flipping the family row never
rewrote the class rows already on disk — they kept their model ids. While those ids match
no preset in the family you flipped to, the crew is your own arrangement, not any preset,
so the word reads `custom`. Re-apply a preset word, or set the **models** row to the rule
you meant, and the crew reads a word again.

## Picked from table, catalog or learn — the old pick row, and what "learned" meant

Until 2026-09-24 a crew could carry a **picked from** row (`models.crew.pick`) saying where
the seats nobody named were computed from, in one of three words:

- **`table`** — the shipped preset tier table: the ids this build measured and shipped, the
  same ones every preset word drew from. This was the default.
- **`catalog`** — recomputed from today's published prices and scores, at the crew's budget,
  on every read; nothing is stored.
- **`learn`** — the catalog computation plus the Model Pool's measurements and your own
  judged runs, carried as a quality rating the better-measured models read on top of their
  published scores.

The row is retired: every seat nobody pinned is routed per task now, and all three words
read as `auto`. An old row that said **`learn`** meant the learned router — this install's
own judged runs over the Model Pool's measurements — picked the seat. A receipt that says
**`learned`** (as in `crew balanced, learned`) is that router's pick, named so you can tell
it from the plain table.

## I changed the crew but the model at the bottom did not change — does /crew change my chat model

No, and nothing is broken. **`/crew` does not change the model you are talking to**, and
the readout at the bottom of the frame is that model — the conversation's. The only things
that move it are `/model`, the model row in `/settings`, or naming one with
`/model <name>`. A pin confirms by naming the model you are still on:
`checker ⌖ moonshotai/kimi-k3 · every task until you unpin it · you are still talking to
deepseek-v4-flash — /model changes that`.

`/status` prints `model` and `crew` on neighbouring lines so the two dials read as two:
`crew  auto · codeaf picks the worker, planner and checker for each task`, or
`auto · pinned checker moonshotai/kimi-k3` when you pinned a seat. The phone status sheet
says the same, and the hint line under the model picker says `crew auto` beside its keys,
so the picker you opened looking for the change tells you the crew is a separate thing.
The one session with no `crew` line at all is a **remote** one opened with `--host`: that
crew lives on the other machine.

## How do I change the model the task worker uses — pin the worker, not /model

A task's **worker** is the seat that does its work, and unless you choose it the crew picks
it for each task from what kind of work it is. `/model` does not move it: `/model` changes
the model you talk to, and nothing about a task.

To choose the worker yourself:

- **`/crew pin worker <model>`** — every task from now on, until `/crew unpin worker`.
  `/crew pin worker <model>@<provider>` pins the route too. `/crew` shows the seat.
- **the `task model` row** under `/settings` → Tasks — the worker for every task that
  names no other model; blank, it reads `the crew's worker`.
- **for one task** — name the model in the ask ("do this on deepseek"), or from a terminal
  `codeaf do --pin worker=<model>` or `--model <model>`.

A model named in the ask wins over the `task model` row, and the row wins over a `/crew`
pin. The task's crew line says which worker it got.

## Is my code sent anywhere that logs it — OpenRouter data collection, training and free routes

Your prompts, files and command output go to the model provider serving the call.
For every OpenRouter request, codeaf sets `data_collection` to `deny` and asks only
for providers that do not collect or train on user data. Requests carrying Gmail or
Calendar data can use any OpenRouter model and also require Zero Data Retention
endpoints only (`zdr: true`), so a model with no zero-retention host is refused by
OpenRouter; direct providers never get Google data. This covers chat, tasks,
memory, images, speech, transcription, video, music and document reading (document
reads with Google data use only local extraction and native model handling, not
external parser plugins). The rule applies only to OpenRouter and is always on. A
service you connected directly follows its own policy and your account settings
there. codeaf's usage counts carry no content.

If no provider serving the model meets the rule, codeaf shows this message.
`no provider serving this model promises not to keep or train on your data, and codeaf only uses providers that do. pick another model with /model`

Most OpenRouter `:free` routes are refused for the same reason. The `free routes`
switch in `/crew` lets the crew try them when enabled, within your allowed models
and spend limits, up to three pools per seat per task. A low balance or payment
refusal leaves that switch off if it was off. Picking a named `:free` model in
`/model`, a helper row or a crew pin permits just that route even with the switch
off. Turning the switch off also takes free models out of automatic fallbacks.
The OpenRouter rule still applies when the crew line says
`free routes in use (may log prompts)`. If no configured connection can serve a
task, its work stays saved and its line explains how to continue.

## Why does my OpenRouter activity say AgentField AI or codeaf dev — which app a request names

Every model call codeaf sends through OpenRouter — the chat, tasks, transcription and
images — names the app it comes from, and OpenRouter's activity page, app pages and
rankings group usage by that app. Which app it is depends only on the version the codeaf
running the conversation was built as (with `--host`, the other machine's codeaf). No
setting and no environment variable moves it:

- a **stable release** or a **release candidate** (`codeaf version` prints a `v…` tag)
  is **AgentField AI**, `https://agentfield.ai`;
- a **staging build** (`staging-…`) is **codeaf staging**,
  `https://staging.codeaf.agentfield.ai`;
- a **dev build** (`dev-…`), and what `make build` makes from a checkout, is
  **codeaf dev**, `https://dev.codeaf.agentfield.ai`.

All three are filed under OpenRouter's `cli-agent` and `programming-app` categories. The
app is the only thing these headers say: no prompt, no file and nothing about your account
travels in them. A service you connected directly rather than through OpenRouter is not
sent the app, only codeaf's name as its user agent.

## Which model are you using, and what does a task cost — the chat model and the crew

The model you are talking to is on the status line at the bottom, and `/model` changes it.
It answers you and runs this conversation's own tool calls.

A task you hand off does not run on it. Each task gets a **crew** — a worker, a planner and
a checker — picked for each task from what kind of work it is; `/crew` shows the seats and
`/crew pin` fixes one.

What a task costs is on its result page in Tasks, together with the routed crew,
its estimate and actual spending. Starting or finishing does not append a separate
crew receipt to chat. Every task is held to the per-task limit, and all crews together
to the crew daily cap when one is set (both on `/crew`'s cap row). `/cost` says what this
conversation has spent, and `/spend` the whole machine.

## Which model does a task run on — why did my task run on glm-5.3-flash and not my chat model

**The crew's worker**, unless you said otherwise. The ladder, first answer wins:

1. a model named in the ask — "do this on deepseek" — or picked on the proposal's chips;
2. the `task model` row under `/settings` → Tasks, when you have set one;
3. the crew's **worker** — your pin, or the model the crew picked for this task;
4. the model you are talking to, only when nothing above answers.

The task's result details, its row on the roster and its room's status line
name the model it actually ran on. The seats are settled when the task starts, so
changing the crew — or `/model` — half way through does not move work already going. A
second task handed off while one is still running joins it and rides its crew.

## Does my crew reach a run from the shell, or only this conversation — what models a headless run uses

**It reaches both.** The pins, the allowed rule and the cap you set here are the ones
`codeaf do`, `codeaf exec`, `codeaf run`, `codeaf plan new`, `codeaf plan revise` and
`codeaf plan run` use, and each of those runs is routed for its own task the same way.
*Running from the terminal* has the flags and the models line a run opens with.

## Asking a seat to think harder — a level on a pin

A pin, or any model row, may carry a thinking level as well as a model:

```
moonshotai/kimi-k3:high
```

`:low`, `:medium` and `:high` are the three. Nothing codeaf picks adds one; a level travels only when you add it.
The level is not part of the model id. It travels as its own request option, exactly as
the picker's **ctrl+t** effort does, so the example sends model `moonshotai/kimi-k3` and
asks for high thinking separately.

- **Any pin and any model row takes one**, though the planner is the seat it is for:
  `/crew pin planner moonshotai/kimi-k3:high`. On the worker in a conversation it reaches
  the one-shot role calls only, never the work inside a task. At a headless door —
  `codeaf do`, `exec`, `plan` or `run` — the pin fills a seat instead, and every request
  the seat sends carries its level.
- **An Ollama tag is part of the model's name**, not a level: `ollama/flint:latest` and
  `ollama/qwen3:0.6b` are taken as written, and a level goes after the tag
  (`ollama/qwen3:0.6b:high`). A word that only means a level, such as `:off` or
  `:max`, is still refused on an Ollama model.
- **Any other suffix is refused**, in words: *"off" is not a thinking level. Add `low`, `medium`,
  `high` to a model id, or leave the level off*. It is a different request shape — it asks the
  provider to suppress thinking outright — and some endpoints refuse it. `:max`, `:none`,
  `:xhigh` and the other near-misses are refused the same way. That refusal is about this
  notation alone — the effort ladder has rungs called `xhigh` and `max`, and they are a
  separate thing from a suffix on a pin (see *Making the model think harder, deeper,
  or less*).
- Where a level is set, the role rows print it after the id, `kimi-k3:low`, which is the
  same notation the model picker and `/status` use.

The **planner** row in `/settings` → Models is a text box because a picker hands back a
bare id, while this row may hold an id with a thinking instruction on it.

## Why is my crew thinking at low — the pin is being ignored, effort=low in the log

A level written onto a pin is a pin too, and it reaches the wire on **every** request the
seat that holds it sends — the conversation's one-shot role calls, and every call of a
`codeaf do`, `exec`, `plan` or `run`. It is not a preference something further in gets to
reconsider.

So a row in the model-call log that reads a level you did not ask for has one of two
explanations, and the row says which. `codeaf logs` prints the word that **actually
travelled**, and where something overrode the pin it prints `pinned <word>` beside it — the
level that did not go out. A row with no `pinned` word is a row where the pin travelled, and
that is almost all of them.

One thing can displace a pin, and it names itself that way: a model whose published row
says it takes no reasoning knob at all is sent none, pin or no pin — a knob that breaks the
call is worse than a knob that did not travel. (A **reflex** call no longer switches
thinking off or caps its answer; it asks for a few words of JSON in its prompt and leaves
how the model thinks to the model.)

One reading that is *not* an override: a model that cannot have its thinking switched off is
sent the lowest level it offers instead of a switch-off it would refuse, so `off` becomes
`low` on the wire and the row says `low` with no pin word beside it. That is the section
*A model that cannot stop thinking*.

## Which model names my chats, summarizes, and builds the Library — background work and small jobs

Calls you did not type and no task asked for run in the background: the title a
conversation gives itself, the reflex pass after every turn (the running summary and what to
remember), task and job names, the step captions, the router that asks whether a message
should have been a task and its second look (`routerconfirm`), suggested replies, the safety
gate, the page AI, Afi mail triage (`afi`) when enabled, and the compiler that
builds your Library. These calls usually follow the model you chose, or the
organization's model on its server. On the Z.ai Coding Plan, the small-work
and reflex tiers default to `glm-5.3-flash`.
Builds before 2026-11-16 ran some of them on models of their own (a gemini row for the
reflex, an older deepseek for titles and the router); if Spending still shows those, the
rows are from before, or from a small work, reflex or pin you wrote.

You can still make them cheaper on purpose:

- **small work** and **reflex** in `/settings` → Models (or Small jobs in the desktop's Task
  Models) point those calls at a model you name.
- A role's own pin (`models.roles`, e.g. `title:vendor/model`) moves that one call;
  `afi:vendor/model` moves every call Afi's brain makes, and the brain's status names it.
- **knowledge** (`knowledge.model`) moves the Library compiler.

What does **not** move them: the crew's worker, checker and planner. Those rows belong to
tasks; a background call never reads them, even when the crew's router has picked a model
there. With one model turned on, every background call uses that one model.

Spending lists each background call by its role (`title`, `reflex`, `router`,
`routerconfirm`, `reply_suggestion`, `knowledge`), so you can see what each one cost.

## Which model sorts and summarizes Gmail — Afi mail triage and the afi role

**Afi mail triage** is off until you turn it on in the desktop app's Settings
or in **Settings → Privacy** in terminal chat.
When it is on and Google is connected, Afi sends new mail's sender, recipients,
subject and text to the `afi` role's model through OpenRouter (with Zero Data
Retention required), or your local model to sort and summarize it; direct
providers never receive it. The brain's status names the model in use.

## When does the Library build? Memory calls that keep running after I stop chatting — they wait until a chat goes quiet, and whose spending they are

The Library is built in the background from your saved chats. A chat that is still
being written in is **not compiled yet**: its new lines are read, but the compiler waits
until that chat has had **no new writes for two minutes**. While another chat is still
being written in, a chat that has gone quiet waits for it too, for **up to ten minutes**,
so the chats of one sitting are compiled together in one pass and the Library's learning
steps are paid for once. When the last of them is compiled, the Library makes no more
calls until a chat changes again: an engine left running with nothing new costs nothing.
Pressing **Build** on the Library compiles everything at once, busy chats included,
because that is you asking rather than background work deciding.

Before this, the compiler ran about every two seconds while any chat was growing, so a
conversation was compiled in many small slices while you were still in it, and each
slice paid again for the Library's learning steps. One measured session of twelve chats
made 175 Library calls in 42 passes and was still compiling minutes after the last
request. Then it was one compile per chat, after each chat went quiet; now it is one
compile per sitting. A scripted replay of that session's shape went from 46 Library calls
to 12, and then to 2, with none in the idle hour after.

Each Library call is charged to a conversation: a pass that compiles one chat's lines
puts every one of its calls, the learning steps included, on that chat's line in the
spending ledger. A pass that compiles several chats at once (a Build) belongs to none of
them, and the ledger files it under the Library alone.

## Why reflex has its own model class

`reflex` is the role called **after every finished turn**: one call that updates the
conversation's state card and, on a turn you typed, decides whether you said anything that
should hold in every conversation (what-i-remember, *Noticing*). **It is never waited for**
— it runs after the answer is already on your screen. There used to be a second reflex call
in front of every answer, picking which remembered lines belonged in it, and the answer was
held behind it for a measured mean of 4.3 seconds; it is gone, because every remembered line
now rides every conversation. Because it runs on every turn, it has a class of its own
rather than sharing "small work", and it is the one row where a large model is an expensive
mistake rather than a preference. The call is folded into the session's total, not into the
message that triggered it, so `/cost` includes it without any one message reading as twice
the price of its neighbours.

## Which model the vision role uses

For `vision`, the **looking** row further down the Models category is the front door
for which model sees, and it wins over this role's class. The `vision` pin is the second rung
of that ladder — set the looking row for the ordinary case, and pin the role only when
you want a pin that also binds the older surfaces.

## Which model is planning my adaptive run — what `planner:` means on that page

An adaptive run's page pins one line at the top, and it names the model doing the thinking
next to the money it is spending:

```
◐ main ▸ ship the parser fix · planner: kimi-k3 · $0.87 / $100.00 · working
```

`planner: <model>` is the model amending the plan after every node — resolved once when the
run started, from the model whatever started the run named, then the `planner` role's pin,
then the crew's **planner** — its pin, or the model the crew would pick — then the model you
are talking to. That is usually *not* the model in the rest of this conversation, which
is why the run's own page says it rather than leaving you to work it out. You cannot name it
yourself from a conversation, because a conversation cannot start a run at all — see
*adaptive runs*.

It never changes while a run is going: the ladder is walked once, at the start.

On a narrow screen (**under 60 columns**) the segment comes off that line and is drawn dim
on the first row of the page instead, above the chips. It is moved, not dropped — what the
header sheds first is the goal, which you can still read in the conversation.

The nodes under the planner run on the `worker` role, which sits on the crew's **worker** —
a different model, and not on this line. `/settings` → Models lists both.

## Pinning one role to its own model, and unpinning it

In `/settings` → Models, move onto any row of the roles list and press **enter**. That
opens the model picker — the same one `/model` opens, same filter box, same ranking — and
what you choose is **pinned** to that role alone. The row then reads
`<model>  pinned`, and the legend at the foot offers **del unpin**. Press
**del** on a pinned row to clear it; the role goes back to following its row.

The picker a role opens asks that role's own question. `vision` offers only models that
can see; every other role offers the models you can hold a conversation with.

Every pin lives in the one **pinned roles** row, written as
`planner:openai/gpt-5, worker:openai/gpt-5-mini`. Pinning from the list and typing into
that row are **the same setting** — a pin you typed by hand shows in the list as pinned,
and pinning from the list rewrites the row without disturbing the other pins in it.

**A third door: just ask.** "Use `deepseek/deepseek-v4-pro` for planning and for designing
harnesses" is a sentence codeaf acts on — it looks the row up with `settings` and writes it
with `change_setting`, into the same `models.roles` row, after asking you. The reflex and
small work rows of the Models category, and the crew's worker, checker and planner pins behind
its one **seats** row, are writable that way too — a pin outside your allowed models is
refused there as it is on `/crew`; only the role **choices** further down the Models category are not,
because those are bindings the running session holds rather than values in your profile.

So the ladder for any role, most specific first: **its pin**, then **its row's model**,
then **the model you are talking to**.

The page AI's roles add two rungs after their own pin. Every `insight_` override
(`insight_notes`, `insight_ask`, `insight_themes`, `insight_pipeline`, `insight_views`,
`insight_factory_read`, `insight_factory_scout`) reads **the `insight` pin** next, so one pin on `insight` moves every page.
Then the page AI follows the small-work tier. An empty tier uses the connected
plan's small-work default when available, then the model you chose.

Two things worth knowing:

- **A change is live.** The next call codeaf makes on its own uses it — whether you changed
  it in the panel, with `/crew`, or by asking. It used to land on the next session, and it no
  longer does. A turn already in flight finishes on what it started with: nothing you change
  lands in the middle of one. The one thing that *can* move a turn mid-flight is codeaf
  rescuing it from a model that has stopped answering — see *The model went quiet*.
- Naming a model in the sentence outranks all of it for that piece of work. `make a
  harness for triaging flakes with opus` designs on opus. The roles decide only when you
  named nothing. (There is no such sentence for an **adaptive run**: a conversation cannot
  start one at all — see *adaptive runs* — so a run's models are whatever started it.)

## Does codeaf learn which model is good at which kind of work — codeaf models, ratings, why a part ran on the careful model by itself

Yes, from the checks it was already running. **Every task that settles is written down**:
the model it ran on, the name the work was given, how it ended in plain words — `landed`,
`not accepted`, `did not finish`, `your call`, `stopped` — how many times the work was handed back, what
it cost and how long it took. The check at the end of a task had already read the work and
said whether it holds, so that answer *is* the grade: **nothing extra is spent, and no
second model is asked to judge anything.** Work nobody could check teaches nothing, which
is the honest answer rather than a guess.

`codeaf models` in a terminal is where you read it back. It prints a row per model per
kind of work, with the rating, the chance of it holding, and how many settled tasks stand
behind the number — that last column matters, because a rating with two behind it and one
with two hundred are different claims. A row that is not yet driving anything says so at
the end of the line: `under the gate — a part moves up once 2 of this kind have settled`.
Until something has settled at all it says
`nothing measured yet. Ratings appear once calls have been graded.`

**What codeaf does with it** is one thing only: when a task splits itself, a part the
worker called ordinary work is minted on your **checker**'s model instead if work
named like it has been turned down twice or more on the model the task is on. That is the
whole of it — no model is ever swapped out from under you, and your chat model is
untouched. The crew learns from the same record in one more way, which you ask for:
`/redo stronger` (see *The crew*). *Tasks*, under *When a task turns out to be too wide for one
worker*, has the rest.

The record lives with your settings, in `router-ledger.json` and `router-events.jsonl`.
Several codeaf windows write to it at once and it is kept across restarts.

## What happens when a crew model is down, or a pinned model stops answering — the ladder falls through one rung

The calls codeaf makes on its own — the session's name, the two or three words a task is
called, the judge that reads a turn, the planner sizing a piece of work — used to be
abandoned outright when the model the ladder picked could not answer: a role pinned to a
small model that was down cost you the name and said nothing, while the model you were
talking to sat there able to do it.

Now the call **falls through one rung of the same ladder** and asks again: pin, then the
row's model, then the model you are talking to. That last rung is the floor, and it is a
model that demonstrably works — it is the one answering your own turns. The cost lands
against the model that actually answered, not the one that refused, so `/cost` and the
usage rows reconcile.

**One rung, and then the failure is real.** A ladder walked to the bottom on every errand
would turn one bad minute at a provider into three charges and three waits for an answer
nobody asked for. Nothing is said on screen either way — these are errands you did not ask
for, and there is no state for "a small thing did not work".

**Each of these calls also has its own patience**, taken from its row rather than from a
per-call setting: a reflex call has **45s**, a small-work call **2m**, a checker call
**5m**, and a planner call **10m**. Some calls set something tighter still and keep it —
the guardian answers in ten seconds or not at all, and the two readers at the end of an
answer get **20s** and **30s**. What this replaced was the ordinary
five-to-fifteen-minute bound a completion carries, which is right for your own turn and
absurd for eight words of title.

## I reconnected or added credit and my pinned model still will not start — when a refused key or an empty account is tried again

A pinned role, or the one model for every task, is never sent to a provider whose key was
refused or whose account ran out of credit: the task is refused at the start with the one
fix — `reconnect openrouter with /connect, or unpin the worker from glm-5.3-flash`, or
`add credit on openrouter, or …`. What lifts that refusal is a fact, never a timer:

- **A different key or sign-in.** A refusal is remembered against a short one-way print of
  the key the refused call was sent with — never the key itself. Connecting a new key with
  `/connect`, a new key from the desktop app, or signing in again, is a different key, and
  the next task is admitted on it. Pasting the **same** key again changes nothing: it is
  the key that was refused, and the refusal stands.
- **A key changed while the call was in flight** is not blamed: the refusal belongs to the
  key the call carried when it was sent.
- **Credit read after the refusal.** For a payment refusal, a balance read that finds
  credit, begun after the refusal, lifts it. A read begun before it does not, even if it
  answered after, and a fresh reading of none keeps it.
- **A task already running, or carried on,** recovers the same way: its next call on the
  pinned model is sent on the new key or the topped-up account, on the same model. Nothing
  is sent just because the key changed, and other failures on the task still stand.

A refusal written by an older build named no key. It is lifted when the key is seen to
change after it. The first key this build sees is where it starts counting, so a key you
changed **before** updating is not known to be new and the refusal still holds it: unpin
the role, or switch Task models back to Auto, and the next call that answers on it clears
it. Every refusal also leaves the record after fourteen days. Closing and reopening codeaf
keeps all of this.

## Use one model for everything for one run — `--one-model`, and why a run spent money on a model I did not pick

`codeaf chat --one-model` and `codeaf resume --one-model` run **every text call on the model
you are talking to**, for that session only.

Without it, the calls codeaf makes on your behalf go to the crew, which is the point of the
crew — but it means a session started with `--model X` did not spend all of its money on X.
Measured on one trivial task: 22% of the dollars went to a model the run never named. That is
correct behaviour and a surprise to anyone reading a bill, so this is the flag for the case
where **one model has to answer for the whole run** — comparing two models against each
other, timing a benchmark cell, or attributing a cost.

It settles four things on your model: the crew's three seats and the two small rows, any role you pinned, the model
that work leaving the conversation runs on, and the fallback chain codeaf would otherwise
move to when a model cannot answer. That includes every seat of a `/task` run — its worker,
planner, checker and probe — whatever your crew rows say, and `CODEAF_CHECK_MODEL` stands
down too. Under this flag **nothing hops** — not on a refusal,
not on a reply that keeps stalling, not on rate limiting that will not clear — because a
run whose cost is being attributed to one model cannot have finished a single reply on
another. That includes codeaf's default: with no `fallback models` row written, an
ordinary run defaults to DeepSeek V4.1 Flash (with OpenRouter or nothing connected;
otherwise a model your providers offer), and this flag withholds that too.

**The two calls that ordinarily refuse the conversation's model ride it too.** The reader that
decides whether a long answer is moved to a task, and the writer of the brief that task opens
on, normally run on the crew's planner and on nothing else: with no planner they are skipped
rather than handed to the model that just wrote the answer. Under this flag they run on your
model like everything else, because you have said your model is the crew. Without the flag and
without a planner to seat, a move that needs them says `no second model is set`.

**Model Pool judging waits for an ordinary launch.** Its judge must be independent
of the crew, so `--one-model` runs neither the task-landing judge nor the startup sweep
of pending judgments. It does not substitute your worker as its own independent judge.

**It changes no setting and writes nothing.** Your pins and rows are untouched, `/crew`
still says what it said, and the next session without the flag reads them exactly as before.
It is a posture for one run, not an edit.

Two things it deliberately does not do:

- **Drawing, seeing, speaking and filming are untouched.** Those roles need a model that can
  do them — the model you are talking to may be text-only, and pointing `view_image` at it
  would not make the run single-model, it would make it fail.
- **It cannot travel over `--host`.** The session is built on the far machine and that
  machine's rows are the ones answering, so combining them is refused rather than quietly
  ignored: `--one-model settles this machine's model rows; over --host the far machine
  answers them, so the two cannot be combined`.

Automations never take this posture, whatever the window that set them up was started
with. They run on their own clock, in the `codeaf clock` process, long after your run ended,
and your own model rows answer for them (*Automations*).

## What the screen says under `--one-model` — why does the status line say one model, where did my crew word go, no crew line when a task starts

**The crew line names the flag, because the flag is what seats the call.** Under
`--one-model` the crew line of `/status` and the phone sheet reads `one model` rather than
`auto`, and `/status` answers its crew line with `one model · every call rides the model
you are talking to`. The model picker's hint field and the welcome line under the wordmark say
the same word. All of them read one answer, including windows attached to an engine or
opened with `--host` or `--at`, so none of them can disagree with another.

**Your crew is not gone, it is overridden.** Your pins are untouched on disk — this flag
writes nothing — and the next session started without it draws `crew auto` again exactly as
before. What the flag refuses to do is print a crew that is not seating anything this run,
so no task says a crew line under it either: nothing was picked.

## What temperature does codeaf use — sampling settings like temperature, top-p and seed

**None of its own.** No call codeaf makes sets `temperature`, `top_p`, `top_k`, a seed
or any other sampling knob — the request simply omits them, and the provider's own
default answers. OpenRouter passes an absent sampling parameter through as absent rather
than substituting a value of its own, so what you get is whatever the endpoint's model
ships with.

There is no setting and no flag to change this. If a reply reads as too predictable or
too wild, the dials codeaf does have are the model itself and how hard it thinks (the
effort rungs below).

## Reasoning effort — making the model think harder or faster

Reasoning effort is set in the model picker with **ctrl+t**, on the model under the cursor.
Each press walks it round: `auto → low → medium → high → xhigh → max → auto`. `auto`
hands the dial back to whatever is under it.

- On a model whose catalog row does not accept a reasoning knob, ctrl+t does **nothing at
  all, silently** — the level would be a 400 at the next turn. A row that published nothing
  counts as "does not accept", so the knob is missing rather than offered wrongly.
- The level lives on the session, **per model id**. It survives switching away to another
  model and back. `/new` forgets it.
- Where the level is set, it is shown after the id as `<id>:<level>` — in the picker row, and
  on the `model` line of `/status`. It is **not** spelled that way on the line above the
  message box: that line carries one thinking rung, and that rung is the resolved one —
  the level you dialled here is folded into it, because a level on the model wins.

**A level set here wins over everything else that asks for thinking.** It is the most
specific thing anybody said about how hard this model should work, so it beats the
conversation's own rung, a task's rung and the **thinking** default — see *Making the model
think harder, deeper, or less*. This is the same walk the task control and the settings row
use, and all five rungs are reachable here.

## Desktop effort rungs and clearing the conversation choice

The desktop's `agents.set_effort` uses the same conversation dial as `/effort`. Engines advertising
`agents.set_effort.rungs` accept `auto`, `low`, `medium`, `high`, `xhigh` and `max`;
`auto` clears the saved conversation choice. Older engines accept only low, medium
and high. The reported `effort` is omitted when the conversation choice is unset;
another scope can still supply the effort actually used.

## Making the model think harder, deeper, or less — the effort ladder from low to max

How hard the model thinks is one dial with five rungs, cheapest first: `low`, `medium`,
`high`, `xhigh`, `max`. There is also **auto**, which is the dial left alone — codeaf asks
for nothing and the model thinks however it thinks. Auto is the **shipped** setting, and
`auto` is what the line above the message box reads until something is dialled; no rung
is the shipped one.

**The default is `auto`.** It is the **thinking** row in `/settings`, among the model rows
beside the model you talk to, and its choices are `auto, low, medium, high, xhigh, max` —
the same six the `/effort` ladder offers this conversation. The row is written to the
profile as `effort`. Existing explicit settings remain in force.
Move it down to make the model think less, which is what gives you faster and cheaper
answers; move it to `xhigh` or `max` when you would rather wait and get the careful one.

Several things can name a rung, and the most specific one wins:

1. **The level dialled onto the model in use** — the model picker's **ctrl+t**, or
   `--reasoning` on the command line. It beats everything under it.
2. **This conversation's own rung.** It is sticky: it is kept in the session's own
   `meta.json`, so it is still there after you close codeaf and come back.
3. **The piece of work's own rung** — a task carries one in `tasks.json`.
4. **What the call is for.** The errands codeaf runs beside your turn — naming a
   conversation, summarising it, judging where a request belongs — ask for nothing whatever
   anybody set, and so does a watch's yes-or-no on what it saw. Your own turn, the task
   workers you hand work out to, and an automation's scheduled work take the default.
5. **The default** — the **thinking** row, which is `auto` until somebody chooses otherwise.

**`alt+e` moves the rung of whatever you are standing on.** In the message box it moves
**this conversation's** rung, which is named on the line above the box, beside the model:
`glm-5.3-flash:high`. On a task — the roster row under the cursor, or the page you are
inside — it moves that task's rung. A conversation's rung, a task's rung, and the level
`ctrl+t` dials onto one model in
`/model` all climb one step each press and come back to `auto` off the top — that is how
you hand this chat, this piece of work, or this model back to whatever stands above it.
(This conversation's rung joined them on 2026-09-15; its wheel had five stops until then
and wrapped from `max` to `low`.) `/effort auto` and the top row of `/effort` still clear
this conversation in one move from any rung. An automation has no rung for it to move.
The **thinking** row in `/settings` stays what it is: the answer for every conversation
that has not been dialled by hand. The keys page has the whole of it — see *What is the chip above the message box — the thinking chip, `alt+e`, `/effort`, and how to make this one chat think harder* and *alt+e — how hard the
thing you are looking at thinks*.

**Three doors, one rung.** `alt+e`, a press on the rung itself, and `/effort`:

| What you do | What happens |
|---|---|
| `alt+e` | one step up the ladder, and back to `auto` off the top |
| press the rung on the line above the box | the same one step, the same six stops, and it lights under the pointer first |
| `/effort` (or `/thinking`, `/think`) | six rows — `auto` and the five rungs — with what each one buys and the one in force marked |
| `/effort max` | that rung, outright |
| `/effort auto` (or `/effort off`) | clears this conversation's rung and hands it back to whatever stands over it |

A word that is none of the six changes nothing and prints them all. This is
**this conversation's** rung in every one of those forms, and it reaches the work this
conversation hands out: a task worker starts at it.

**It works over `--host` too.** The rung is set on the machine the conversation is running
on and the word on your line is the one that machine resolved — `auto` included, on a
hosted conversation nobody has dialled. Against an engine too old to know the ladder there
is no rung on the line and neither the chord nor `/effort` offers one — a capability that
cannot work is absent rather than broken.

## Auto reasoning — use OpenRouter defaults instead of forcing high

The **thinking** row in `/settings` defaults to `auto`. It omits the reasoning override
entirely, leaving the selected model's defaults to OpenRouter. It does not disable
thinking or force a token budget, and the model may still spend time reasoning.
Existing explicit conversation, task, model and install levels remain in force.
On the chat dial, the legacy word `off` clears the override just like `auto`.
The headless environment settings `CODEAF_REASONING=off` and
`CODEAF_EXEC_REASONING=off` retain their existing meaning: they explicitly ask
the provider to disable reasoning.

`--reasoning auto` clears the launch override and inherits the conversation or install
setting; choose auto in `/settings` to change the install default. Scoped overrides
still take precedence.

**An automation carries no level of its own.** Nothing on its card sets a rung, and
`alt+e` has nothing to move on one. Its scheduled work runs as a fresh conversation of
yours, so it thinks at the **thinking** row; no rung dialled in the conversation you set
it up in reaches it. A watch's yes-or-no on what it saw is one call on the **small work**
model (the `sentinel` role) and sends no reasoning field at all, so an install dialled to
`max` does not turn every look into a deep pass (*Automations*).

## Thinking between tool calls

A completed model reply keeps the reasoning supplied by that model alongside its
tool calls, so the next step can continue from the same work. Streamed pieces of
one text or summary block are joined before that history is sent back. Separate
blocks stay separate, and encrypted reasoning is retained without rewriting it.

This does not choose a thinking level or add a token budget. An unfinished attempt
does not supply a completed reasoning continuation, and switching models does not
send one model's private reasoning to another.

## What a request carries when nobody has chosen anything

Nothing about how the model generates. A turn you have not dialled goes out with the
model, your conversation, the tools on the belt and the usage receipt — and **no output
cap, no temperature, no `top_p`, and no reasoning object**. Every one of those is
optional upstream, and leaving it out is what makes the model answer at its own published
default rather than at a number this program picked for it.

That is true of the headless doors too (`codeaf run`, `codeaf do`), which used to impose
a 32,768-token output ceiling and send `reasoning: off` on planning and execution.
Neither happens now.

What still travels is what somebody asked for: a level you dialled, an explicit
`--reasoning` level, `CODEAF_REASONING` and `CODEAF_EXEC_REASONING` at a headless
door, a pinned value like `moonshotai/kimi-k3:high`, and a rung on a task.
`off` on the headless environment settings really does send the
disable; `off` on the chat dial is the legacy spelling of `auto`. Errands the
session runs for itself — naming a conversation, judging a route — still ask for
nothing, because your dial is not spent on a title.

codeaf also leaves generation defaults alone on its own auxiliary calls: task and
conversation names, the reflex reading, task planning and checks,
automations, document parsing, saved harness execution, and resident work all omit output and
sampling controls unless an operator-facing option supplied one. Context reserves,
response byte limits, task budgets and deadlines still bound the local process; they are
not sent as instructions for how the provider should generate.

## What low, medium, high, xhigh and max actually ask the model for

`low`, `medium` and `high` are the provider's own three words, and they are sent as they
are.

`xhigh` and `max` send **a thinking budget instead of a word** — 32,000 tokens for `xhigh`,
64,000 for `max`. `high` is the top of the word ladder every provider shares, so the two
rungs above it say "more than high" the only way that travels: as a number. The request
carries the word or the number and never both — a request carrying both is refused with
`Only one of "reasoning.effort" and "reasoning.max_tokens" can be specified` — and the
provider translates whichever one it was given for a model that reads the other. An
endpoint that cannot be given a number at all falls back to `high`, which is the honest
answer: it cannot think harder than its own ceiling.

**Budget repairs are automatic; unsupported thinking can still fail an ordinary turn.**

- A model whose endpoint refuses the thinking budget has the budget dropped and the refusal
  remembered, so it costs one rejected request for that model and never a failed reply.
- A model whose catalog row says it takes no reasoning knob at all is sent nothing about
  thinking.
- If an unlisted endpoint says its model does not support thinking or reasoning,
  only opted-in task clients retry once without the knob and remember the refusal
  in that client. Ordinary clients return the refusal and keep the requested
  effort; they do not inherit a task client's memo.
- On a small context window the budget shrinks to the room the conversation leaves beside
  an answer. When less than 1,024 tokens of thinking would fit, the budget is dropped and
  the rung travels as `high`, so `xhigh` on a 32,000-token window is never refused for the
  size of its own thinking.

These rungs are not the same notation as a thinking level written onto a pin
(`moonshotai/kimi-k3:high`), which still takes only `low`, `medium` and `high`.

DeepSeek's own API is the one exception to this shape: see *Thinking levels on DeepSeek's
own API*.

## Thinking levels on DeepSeek's own API — `codeaf connect deepseek` and its `reasoning_effort` field

When DeepSeek is connected directly (`codeaf connect deepseek`, the service at
`https://api.deepseek.com/v1`), a thinking level travels as DeepSeek's own top-level
`reasoning_effort` field, not as OpenRouter's `reasoning` object. DeepSeek's API ignores
that object, and its model list names the three words it does read: `low`, `high` and
`max`, with `high` its default.

| Rung | What DeepSeek's own API is sent |
|---|---|
| `auto` | nothing — DeepSeek thinks at its default |
| `low` | `"reasoning_effort":"low"` |
| `medium` | `"reasoning_effort":"high"` — there is no word between low and high |
| `high` | `"reasoning_effort":"high"` |
| `xhigh` | `"reasoning_effort":"max"` |
| `max` | `"reasoning_effort":"max"` |

No thinking budget is sent there and the `reasoning` object never rides beside the word.
Asking a model that cannot stop thinking to stop sends `"reasoning_effort":"low"`, the
lowest word it takes. A `deepseek/...` model reached through OpenRouter is unchanged: it
gets the `reasoning` object, word or budget, and OpenRouter translates it. Before
2026-11-22 the direct service was sent that object too, so every level ran at DeepSeek's
default and `max` was unreachable.

## The model went quiet, or stopped answering halfway through — the request is cut when nothing comes back, and how long it waits first

A request that has been accepted and then produces nothing is cut and sent again. Two
clocks decide, and only the **model writing** moves either of them — a token of answer, a
token of thinking, a piece of a tool call.

| The clock | Hosted wait with default settings | What it catches |
| --- | --- | --- |
| first word with keepalives | **1m30s** | accepted the request and never started |
| a gap mid-reply | **45s** on an endpoint codeaf has not timed, less on one it has | started writing and stopped |

On a conversation turn, the no-answer-byte limit after headers without
keepalives is 10 seconds for a hosted endpoint. A local endpoint gets ten
times the hosted waits with `response.patience: auto` (the default). A number
in `response.patience` uses the same multiplier and rescue policy for every
endpoint. Set `1` to get the old behaviour exactly.

There is a third clock for the opposite problem — a reply that keeps writing and never
finishes. It is not a fixed number, so it has its own section below: *A reply that never
finished*.

The first bound is generous on purpose: a reasoning model at a long context legitimately
thinks for a minute before its first token, and cutting a request that was about to answer
costs the whole prompt again. The second is shorter because the question is different — a
model that has started writing has finished deciding.

**And the second one gets shorter still on an endpoint codeaf has measured.** Forty-five
seconds is what a stranger gets. Once codeaf knows how fast an endpoint writes — the
`t/s` figure the status line shows you beside the state word while a turn writes — the gap it will sit through is how long *that*
endpoint would take to write about three and a half thousand tokens: roughly **15 seconds**
on one sustaining 250 tokens a second, **42** on one sustaining 83. A minute of silence from
an endpoint that has been writing two hundred and fifty words a second is not patience, it
is a dead stream, and waiting it out costs the same minute on every retry. It never goes
the other way: a slow endpoint gets the full 45 seconds with hosted `auto` before
any extension for keepalives.

**Keepalives buy patience, never progress.** Some endpoints assemble a whole answer — most
often one large tool call — on their own side and deliver it in one piece, sending
keepalive comments the entire time. That quiet is not a dead connection, so while
keepalives are still arriving the wait is extended, up to a hard cap of **2m30s** of total
quiet with hosted `auto`. Past the cap the request is cut whatever the endpoint is
saying, because an endpoint that speaks forever and answers never has failed too — the error then honestly
names the longer wait, `went quiet for 2m30s`. An endpoint that delivers its answers this
way is also remembered as a slow one and sorted behind the endpoints that stream, so it
stops being the first pick for the next request.

A cut request is asked again **twice**. When the router named the endpoint that went
quiet, that endpoint is avoided on the retry so another endpoint serving the same model
can answer. The screen says `trying again · 12s` while it is (see *What is on the
screen*), and a dim row lands in the conversation saying which — `nothing came back from
the model · asking again · 2 of 3`, or `the model went quiet mid-reply · asking again ·
2 of 3`.

**If all three attempts come back with nothing, codeaf finishes the reply on another
model** — the next one in your `fallback models` row, or codeaf's default when you have written no row: DeepSeek V4.1 Flash with OpenRouter or nothing connected, otherwise a model your providers offer. It is said out loud before it happens, naming
where the rest of the answer is coming from:

```
the model went quiet mid-reply · moving to gpt-5-mini
```

The turn finishes there and the cost lands against the model that actually answered. **It
is a rescue, not a choice you made**: your model is untouched, `/status` still shows it,
and your next message goes back to it. If it keeps stalling, `/model` is how you move for
good — and it does not wait for the stall to finish: name a model while nothing has come
back and that request is let go of and asked again on yours.

Only when there is nowhere to go — you are on `--one-model`, or no chain resolves, **and
you have not named a model yourself** — does the turn end instead. (The one exception is a
conversation against **your own server**, which never ends this way while you watch it: see
*My own server keeps going quiet* below.)

```
error: nothing came back from the model in 1m30s, three times. a different model may answer — /model, or set models.fallbacks so this can move on its own
```

And when the fallbacks could not finish it either, the sentence says so rather than
repeating advice already taken:

```
error: nothing came back from the model in 1m30s, three times. openai/gpt-5-mini and anthropic/claude-sonnet-4 could not finish it either — /model to pick another one yourself
```

These retries are **their own budget**, and they are the only count left in the request
path. A request nobody answered is not evidence that the endpoint is failing, so it does
not spend the patience a real provider error gets — which is a length of time rather than a
number of tries (see *How long codeaf keeps trying*).

**Sometimes it moves after two attempts instead of three.** Three attempts are worth
making only when they can reach *different* endpoints. If the stream died before naming
which endpoint served it, or you have set `routing` to `off` or `simple` on the **Models** category, then
nothing is being routed around and the next attempt lands in exactly the same place — so
codeaf stops asking and moves to the next model a try earlier. Setting `routing` to `off`
or `simple` switches off **endpoint** steering; it does not switch off moving to another model.

## My own server keeps going quiet — a local model or my own base url, and codeaf keeps asking instead of giving up

When there is only one machine behind a request, a quiet reply is handled differently.
That means your own base url or a local server with no router in front of it, a single
connected service, or a model pinned by hand to one lane. Another endpoint and a pause
cannot help there, and giving up would only hand you the retry to do by hand.

With `response.patience: auto`, a local endpoint gets ten times the hosted
wait before a request is cut. codeaf waits for a request to a single-host
local endpoint to end before asking the same server again. A numeric setting
uses the same rescue policy for hosted and local endpoints.

So in a conversation you are watching, with no fallback model left to move to, **codeaf
keeps asking that machine until it answers or you stop it**. It waits before every ask:
1 second, then 2, 4 and 8, then every **10 seconds** from then on. The wait never grows
past ten seconds, because what you are waiting for (weights loading, one busy field)
finishes at a moment nobody can predict. The give-up deadline does not end it either. The
status line says how long it has been:

```
  ··· trying again · no answer 7 times in 2m · still asking · esc stops
```

`esc` stops the turn. `/model` moves it to another model at the next ask.

A task running on its own, with nobody watching, does not wait like this. It asks the one
machine at most **four** times, with the same waits between them, and then moves to a
fallback or ends. So does a watched conversation that still has a fallback model to go to. A router's pool is **never** treated as one machine, whatever your `routing` row
says: it keeps the short allowance above, because the next ask can land on another machine.

## Pending receipts at exit

Shutdown waits for admitted receipts across chats together, including closed chats, retired children and successful Factory answers. This wait lasts at most 70 seconds, followed by the bounded ledger drain. On timeout, quit proceeds with `codeaf: receipt settlement timed out; spending may be incomplete`. Unavailable provider or disk responses can leave spending incomplete.

## Was I charged for a reply that got cut off — money on a stream that was cut, stopped, or lost the race

Yes, a provider may still charge for the prompt and the tokens it produced before a stream
was cut. The last usage block never arrives in that case, so codeaf does not guess from the
text it happened to receive. When the stream named the provider's generation id, codeaf asks
for that generation's own receipt in the background. Your reply does not wait for this.
A stop before the first word keeps the stream open at most a tenth of a second, until the
provider names the generation, so its receipt can still be asked for.

When the receipt arrives, its own cost and token counts move the conversation's meter and add
one late line to the machine's usage ledger. That line is marked `reconciled`, meaning its
figures came from the receipt rather than the cut stream. A losing rescue arm is recorded as
hedged waste from its own receipt too; it is real provider money, but it is not added twice.

codeaf asks for the receipt at once, then again about 1, 5, 20 and 40 seconds after the call
ended. The receipt for a call cut in the middle usually takes the router about twenty seconds
to price. A call senior-dev made that arrived whole but with no usage block is asked about
the same way.

When no generation id arrived, the base has no receipt route, or the receipt still cannot be
had after that schedule, codeaf writes an `unbilled` marker with no invented
price or token count. The marker survives a restart. `/cost` counts missing prices for this
conversation and its tasks; `/spend` counts the markers in its selected time window. Both
say, for example, `2 calls the provider charged for and could not be priced`. At zero they
say nothing. Settings→Spending also shows missing receipts learned during this process.
Receipt workers exit when their queue is empty and start again when another receipt arrives.

Factory jobs and their page helpers also request receipts for successful answers
without usage. After a failed stream, the final receipt replaces interim usage
for billing: a $0.10 interim figure followed by a $0.12 receipt charges $0.12 once.
A receipt without a price keeps measured interim spend; an explicitly priced zero
replaces it. Each call is booked once.
Missing receipts keep their job attribution. Job usage and Spending expose the
missing price as unbilled, never as a measured $0. A saturated ledger queue writes
through instead of discarding charges; a caller never waits on the disk.
Filesystem write failures still appear as missing records.


## A reply that never finished — the turn ran for half an hour, codeaf looked frozen, nothing happened for ages, the model kept writing and never stopped

The two clocks above are both about **silence**. A reply that keeps producing a token every
few seconds resets both of them forever, and for a long time nothing in codeaf ended a
request like that: a turn could sit there for half an hour with the reply still technically
arriving, and the session log recorded nothing at all while it did.

So every request also carries a **wall**. **A long reply that is still writing at its
endpoint's normal speed is not cut at the wall** — only a reply that has stopped keeping
up, or one that reaches the upper limit. The figures below are for a hosted endpoint with
default settings. With `response.patience: auto`, a local endpoint gets ten times as long.
A number in `response.patience` sets the multiplier for every endpoint.

**The wall is not a fixed number.** It is worked out from what that endpoint has actually
done for you: **five times the longest reply it has finished** in this session, never less
than **2m30s** and never more than **20 minutes**. Two endpoints serving the same model
therefore get two different walls, and one that routinely writes long answers earns a
longer one by writing them.

**When a reply reaches the wall, codeaf checks its speed before it cuts.** If the reply
wrote at least a fifth of what that endpoint normally writes in the same time, it is a long
answer and not a stuck one, and it gets another wall's worth of time. It is checked again at
the end of that, and again, up to **20 minutes**, which is the one limit nothing extends. A
reply that is dripping — a token every few seconds from an endpoint that writes forty a
second — is cut at the first wall. The speed of an endpoint codeaf has not timed yet is
taken as 30 tokens a second, so the check is six a second.

**A long file write is a long reply like any other.** A tool call that writes a whole file
streams its contents the way an answer streams words, and it counts as the reply arriving.
Before this, a model writing one large file on an endpoint that had only ever finished short
turns was cut at 2m30s every time, on every retry, while it wrote at full speed — the wall
was too short for the file, and the endpoint could never finish a long reply to earn a
longer wall.

**A model codeaf has not spoken to yet gets 5 minutes**, because there is nothing measured
to work from. That figure used to be the floor under *everybody*, which meant the
measurement could never make anything shorter than what a stranger got: an endpoint whose
longest finished reply was twenty-four seconds still sat there for five whole minutes, and
two hung streams in one measured run did exactly that. It is the outer bound for a stranger
now, and an endpoint you have timed is held to its own history instead. The numbers are
forgotten when codeaf closes, so a fresh session starts from the 5-minute bound again.

The lower clamp is 2m30s and not less, because that is the longest an endpoint is allowed to
go quiet while assembling an answer on its own side (above). A wall shorter than that would
cut a reply the silence clocks were still being patient with.

When a reply is cut at the wall it is asked again exactly like a reply that went quiet —
the endpoint is avoided on the retry, and a dim line lands:

```
the reply kept going and never finished · asking again · 2 of 3
```

and if it keeps happening, the turn moves to your next fallback model:

```
the reply kept going and never finished · moving to gpt-5-mini
```

with the same ending when there is nowhere to move:

```
error: the reply ran past 15m0s without finishing and was cut, three times. a different model may answer — /model, or set models.fallbacks so this can move on its own
```

The time in that sentence is the whole limit the reply reached — after extensions, if it
got any — and the session log records how many tokens had arrived before the cut, a file
being written included.

**Nothing you can set changes the wall.** It has no settings row, because a number you had
to pick would be a number nobody could pick correctly — that is the whole reason it is
measured instead.

**A reply that is not streamed is held to the same wall once it has been measured.** The
calls that arrive whole rather than token by token — the headless run's planner and its
workers, `codeaf do` — carry a total deadline sized from the room the reply was given (one
second for every 64 tokens it may write, never less than 5 minutes and never more than 15).
Once that endpoint has finished a reply for you, the measured wall applies to those calls
too, and whichever of the two is shorter is the one that cuts. A model codeaf has not heard
back from yet keeps the room-sized deadline, because a first reply from a model that thinks
at length may need all of it. **That wall is never extended**: a reply that arrives in one
piece has no speed to check until it is over. For a server that ignores streaming, the
hosted wait once it has answered once is 2 minutes 30 seconds. A local endpoint gets ten
times as long by default.

**A cut reply is thrown away whole**, like every other cut: none of the text reaches the
conversation, and the retry starts the reply from the beginning.

## I keep getting rate limited — 429, "too many requests", the provider telling codeaf to slow down

A provider that answers `429` is pacing codeaf, not failing. What happens next depends
entirely on **who** it says is out of room, and the two answers are different roads.

**A rate limit that names a machine is a move, not a wait.** Routers usually do name one —
the limit is some provider's shared pool rather than your account, and it arrives as
`(via Wafer: … is temporarily rate-limited upstream.)`. That endpoint is taken off the next
request and another machine serving the same model is asked **at once, with no wait at
all**, for as long as the turn's own patience lasts — **90 seconds** for a turn you are
sitting in front of, four and a half minutes for a task's own call or an unattended/headless run, nine for a watch's
yes-or-no on what it saw. There is no count of attempts anywhere in this; see *How long codeaf keeps trying*.

**A rate limit that names nobody is your whole account**, and there is no machine to step
around: every machine behind the model is behind the same ceiling. codeaf waits **once**,
for exactly as long as the answer itself asked for — capped at a minute, so a provider
naming tomorrow morning does not park your turn, and not at all when it asked for nothing —
and then moves to another model. A second machine would only spend the same allowance
faster; a different model is not on that allowance at all. On your screen it reads
`we are being asked to slow down`. *The providers behind a model* in the providers page is the
longer account of both roads.

**A subscription with one provider has no other machine and no other model to move to**,
so a task's or unattended/headless run's call that meets a `429` there waits instead of ending: it backs off up to a
minute between tries and keeps trying for **ten minutes** from its first `429`, then fails
with the provider's own words. A turn you are watching still gives up at 90 seconds.

**And a machine that goes on answering after you have stepped around it ends the walk.**
When the next request says "not that one" and that one serves it anyway, routing cannot
help this request, so codeaf stops asking and hands the refusal up rather than buying the
same answer a third time.

**When the patience runs out, the refusal goes back to your turn**, which moves to the
next model in your `fallback models` row — the next section is what that looks like.

*Until 2026-09-11 a named rate limit took the account road too: the identical request went
back to the machine that had just refused it, behind a wait that doubled each time — 0.7s,
1.4, 2.8, 5.6 and on — for the whole of the give-up. One measured task spent eight sends on
one machine over ninety seconds while six other machines on the same model were answering
in under five.*

There used to be a second, quieter move here: the call itself would switch models and say
`Retry 1/1: Falling back to openai/gpt-5-mini`. That is gone. **Your model is changed in
exactly one place now**, by the turn, out loud, and the line you read for it is the one in
the next section. Two things moving one model meant a turn could pay for the same fallback
twice and skip another entirely, and one of them carried the old model's pinned machine
across to the new model, which the router then refused.

With no chain to move to, you get the provider's own words and the status:

```
error: after 4 attempts: API error (429): rate limit exceeded
```

The number in that sentence is what the call actually spent, not a ceiling it was allowed:
there is no ceiling, only the deadline. That patience is the *call's* own, inside one
request. What happens when the whole request
keeps failing — several 429s in a row, a `502` between them — is the next section.

**Picking another model is worth doing while this is happening, and it is the fastest way
out of it.** A call that is only waiting has given you nothing, so it is **let go of at
once** and asked again on the model you named — within a second, in a task's room and in
the conversation alike. A step being paced no longer just sits there. If the answer had
already begun arriving, it finishes on the model it started on and the step's next request
is on yours; either way the move goes to **the model you picked**, rather than to the next
name in your `fallback models` row, and it says so in the run's own log. Before 2026-09-11
a rate limit was the one failure that moved nothing at all, so a pick made over a stuck
step was read only after something else had already rescued it. See *Can I switch models
while it is replying* above, and *I changed the model but my task is still on the old one*.

## The model kept refusing and codeaf moved to another one — 429 and 502 in a row, my turn died while another model was working, does a refusal reach my fallback models

Yes. **A model that will not take your request at all is given up on the same way a model
that goes quiet is: codeaf finishes the reply on the next model in your `fallback models`
row**, or on codeaf's default when you have written no row: DeepSeek V4.1 Flash with
OpenRouter or nothing connected, otherwise a model your providers offer.

This is what happens. A request that fails outright — a refusal from the machine serving
your model, a `502`, a torn connection, a deadline — is asked again, with a dim line each
time:

```
the model would not take the request · asking again · 2 of 4
```

**There is no count of tries.** The `2 of 4` is which machine behind your model is being
asked, out of how many codeaf knows of — so it counts down real places left to go, and it
draws no number at all when nobody has named a set. What bounds the whole thing is the
give-up above, one deadline in your own time. With hosted defaults, it is 90 seconds on a
turn you are sitting in front of and four and a half minutes for a task's own call or an unattended/headless run. A local
endpoint gets ten times as long by default. A machine that named a comeback is
waited for exactly that long; a fault nobody named a wait for is asked again behind a wait
that doubles.

When that give-up is gone, the turn does not end. It moves, and says so before the next
words appear in a different voice:

```
the model would not take the request · moving to gpt-5-mini
```

The new model gets a whole give-up of its own — what the last one did says nothing about
this one — and the cost lands against the model that actually answered. **It is a rescue,
not a choice you made**: your model is untouched, `/status` still shows it, and your next
message goes back to it. **But a model you name is the head of that chain** — pick one with
`/model` while the moving is happening and the next move goes to yours instead of to the
next name in the row, in the conversation exactly as in a task's room. *Changing the model
for one task while it is running* on the tasks page says what a room adds to that.

**It did not use to.** Until this changed, only a *cut* reply reached your fallback models;
a refusal walked the four tries and then ended the turn, so a measured conversation on
2026-09-10 took one `502` and three `429`s inside seventy-five seconds and died — while a
second model in the same session was answering every call put to it.

Only when there is nowhere left to ask does the turn end. With no chain, it ends on the
words it always did:

```
error: after 3 retries: API error (429): rate limit exceeded (via Together)
```

and when the chain was walked and could not answer either, the sentence names every model
that was tried rather than advising a move you have already made:

```
error: the model kept turning the request away: deepseek/deepseek-v4.1-flash was asked four times, and openai/gpt-5-mini could not finish it either. /model to pick another one yourself
```

## A model with no machines, a key that was not accepted, a conversation too long — what codeaf says instead of the router's error

**You never read the router's own sentence about a failed turn.** `API error (404): 0
endpoints out of 1 requested are available matching your guardrail restrictions and data
policy` is a true thing to write in a log and a useless thing to hand somebody whose reply
just stopped: it names machinery you have no access to, about a decision you did not make.
So every ending is said in words about your conversation, with the provider's own text kept
on the record for an autopsy.

These are the sentences and what each one means.

| what you read | what happened | what codeaf does |
| --- | --- | --- |
| `that model is not being served any more` | the router has no machines behind that model id at all | moves to your next fallback model at once, with no tries wasted |
| `your key was not accepted for this model` | a key that is missing, not permitted for this model, or out of balance | stops without retrying; for the default provider, names the key source, never the key itself |
| `this conversation got too long for the model` | the transcript is past the model's window | reduces the request and retries within a bounded recovery episode |
| `this conversation is too long for the model even after shortening it` | it still did not fit | stops; start a new conversation, or `/model` to one with a bigger window |
| `the request could not be sent as it was` | the router read the request itself and refused it | the request was already retried with its optional parts taken off; nothing else will help |
| `nothing came back from the model — asking again` | a reply arrived with no words and no tool call | asks again on the same budget as any other failure |

**A model with no machines costs you nothing to discover twice.** The first turn that meets
one moves on and codeaf remembers it for as long as the program is running, so every later
turn skips it before a single request goes out and never offers it as a fallback. An answer
from that model clears the memory again — a model with no machines this afternoon often has
some next week, and nothing is written to disk.

**The overflow move fires whatever your compaction setting is.** That setting governs the
automatic pass that keeps a long conversation trimmed; this is the recovery from a request
a provider has already refused, and it runs either way.

**Two things stop the move, and both make it absent rather than broken.** `--one-model`
settles every call this run makes onto the model you named, so nothing is ever asked of
another one. And a refusal your router made **on its own account** — a `400` that names no
machine — is your request being read and rejected, which every model would do, so it stops
at once with no retry and no move (see *"Provider returned error"* below).

## "Provider returned error" — a 400, what the error actually was, and why my reply just stopped

`Provider returned error` is your router saying that **somebody else refused** — it handed
your request to one endpoint, that endpoint said no, and the router is passing the refusal
along. On its own it explains nothing, so codeaf now shows what came with it: the name of
the endpoint that refused, and the first sentence of what *it* said.

```
error: API error (400): Provider returned error (via Baidu: input length 97445 exceeds the maximum this endpoint accepts)
```

**An endpoint that refuses is routed around.** Its name goes on the same five-minute
refusal list a rate-limited or silent endpoint earns, so the next attempt is sent to a
different machine serving the same model. Before this, three attempts in a row could be
three deliveries of the same request to the same endpoint — a measured run lost an evening
to exactly that.

**And an authentication refusal is not retried at all.** A `401` or `403` means the key or
its permission was refused, so it stops. For a model served by the default provider,
it names whether the key came from the shell's
`OPENROUTER_API_KEY`, the key saved in your profile, or a usable shell
`OPENAI_API_KEY`. On OpenRouter that last key must start with `sk-or-` and comes
after the saved key; a custom `CODEAF_BASE_URL` accepts any shape and puts it before
the saved key. `codeaf doctor` names the source and explains an ignored variable.
It is never treated as a provider `5xx`. A refusal that names no endpoint is also not retried:
if the router refused on its own account, it read the request codeaf built and said no to it —
every endpoint alive would say the same thing about the same bytes. The turn ends immediately.
Other routed refusals are not decided by status alone.

**Where to read it afterwards.** Every failed request now writes a line into the session
file — the model, the endpoint, the status, the endpoint's name, its own words, which
attempt it was and how big the request was. Nothing like this was written down before, so a
turn that died left the file saying only that it had ended.

## My reply stopped and nothing was retried — a reply that broke is not carried on, and an empty reply is asked again

A reply that ends **because a call failed** is not a reply that stopped early, and codeaf no
longer treats it as one. Two endings count as broken: the provider said it stopped on an
error, and a reply that came back completely empty — no words, no tool call, nothing
counted.

Neither is read by the second reader that carries a reply on (see *How tasks and adaptive
runs work*), because there is nothing left to carry on *to*: the failure is what is left,
and the retry above already owns it. A measured run read a broken reply three times in
fifteen seconds, paid a thinking-tier model each time, and re-opened a reply that could not
move. An empty reply is also written down as a **failed request** rather than as an empty
answer from the model, so what is on the file matches what happened.

**An empty reply is asked again, straight away, and your turn carries on.** An endpoint that
answers with nothing did not answer, so codeaf sends the same request again — up to four
tries in all — and there is no pause between them: the endpoint is up and fast and simply
broken, and waiting eight seconds gets you the same nothing. What helps is being served by a
different machine, which is what the next try asks for. Only when all four come back empty
does the turn end. Before this, one empty reply ended a whole turn, and a measured run
stopped eighteen minutes in with hours of budget unspent.

## Where do I see that it is asking again — the retry rows in the conversation, gave up, moving to another model, and the request that did not answer in time

**Every failed attempt at a request leaves a row where you are reading**, in the
dim lane codeaf writes everything about itself in. You do not have to be looking
at the status line at the moment it happens, and you do not lose the story by
looking away:

```
· the model went quiet · asking again · 2 of 4
· the model would not take the request · asking again · 3 of 4
· the model kept going quiet · moving to glm-5.3
· gave up after 4 tries · API error (429) rate limited
```

The first three are **something still being done**. A row is three things: what
went wrong, what is being done about it, and how far in it is.

- **What went wrong** is codeaf's own reading of the failure, in the same words
  everywhere: `nothing came back from the model`, `the model did not answer in
  time`, `the model went quiet`, `the reply lost its thread`, `the reply stopped
  part-way`, `the connection to the model dropped`, `the model would not take the
  request`, `the model could not be reached`.
- **`asking again`** means the same model, once more. **`moving to <model>`**
  means that model's tries are spent and the rest of the answer arrives from
  another one — a different voice at a different price, which is why it is said
  before the text starts appearing.
- **`2 of 4`** is which try this is out of how many that model gets. It is the
  budget the run is actually walking rather than a number codeaf holds, so it
  moves with your settings and with the kind of failure. **A row that is moving
  to another model carries no count**: the count belonged to the model being
  left, and beside a new name it would read as that new model's.

The last one is **the end**. `gave up after 4 tries · …` is drawn when a turn
that was asked again runs out of tries, and what follows the dot is what the
provider actually said. It is the row that used to be missing: a turn could fail
four requests over ninety seconds, give up, and leave nothing in the
conversation at all except a two-word state on the status line, which is gone by
the next redraw. If nothing is being done any more, a row says so.

**An error nobody tried again for is still just an error.** A turn that failed
on its first and only attempt — a request too large for the window, a refusal of
the request itself — draws `error: <what went wrong>`. "Gave up" is a claim about
a struggle, and codeaf does not make it about a single attempt.

**The status line has its own short form of the same event** while a second
attempt is on the wire, with a count-up beside it — the words are in *The model
went quiet, or stopped answering halfway through* above. The row and the status
line are two readings of one moment, so they cannot disagree.

**A task's own page draws the same rows.** A step of a task that is asked again,
or that gives up, says so on the task's page in exactly these words, so a task
whose work keeps failing is not a page that says nothing has arrived yet.

## My reply just stopped and nothing was said — a turn that ended with no answer, no error and no note, my answer disappeared when I opened the conversation in another window, who ended my reply, do I have to type my question again

If a reply ends without arriving, codeaf says one sentence about it. There is
exactly one case where it says nothing, and that is when **you** stopped it: the
screen already drew your stop, and repeating it back to you would be noise.

Everything else is machinery taking a reply away from somebody who was waiting
for it, and each door has its own sentence:

| what ended it | what you read |
| --- | --- |
| this conversation was opened in another window | `this conversation was opened in another window, so the reply stopped here — ask again to pick it up`, said in the window letting go. The window you moved it to asks your question again by itself — see below |
| the conversation was closed or left under the turn | `the reply stopped when this conversation was left — ask again to pick it up` |
| your stop took too long and was let go of | `the reply was let go of after the stop took too long` |
| you stopped all the work in the conversation | `everything running here was stopped, the reply with it` |
| nobody was left watching a conversation on another machine | `nobody was left watching this conversation, so the reply stopped — ask again to pick it up`. Only the unattended door says this. If the engine knew which window it thought had gone, the sentence names it: `nobody was left watching this conversation from tower, so the reply stopped — ask again to pick it up` |
| the engine holding this conversation was stopped | `the engine holding this conversation was stopped, so the reply stopped — ask again to pick it up` |

**You do not have to type your question again when a conversation moved.** If the
reply had said *nothing at all* when another window took the conversation — which
is what a long stretch of thinking looks like, because working is not kept — the
window it arrived in asks your question again for you, straight away, through the
ordinary turn door. Your question is on the page once, where it always was; under
it is one dim line,

```
  the reply stopped when this conversation moved — asking again
```

and then the answer. The stopped attempt's thinking and any half-written words
are gone, because nothing kept them.

**A reply that had already started is not asked again.** Whatever had been
written is in the transcript that arrives with the conversation, and tasks that
were running land `paused — it resumes` and start again from their checkpoint —
so nothing is run a second time. This only ever fires on the one shape the
conversation's own file ends in: your words, and then codeaf stopping the turn
that was answering them with nothing said. A turn **you** stopped is never asked
again, and neither is one that ended any other way — a conversation you left, a
window that closed, an engine that was stopped while you were still in it, or a
session on another machine nobody was watching. Those keep their sentence and
wait for you.

Whatever the door, the ending is also written into the conversation's own file
as a failed call naming the door — for whoever reads the file afterwards, not
for the screen: an error line is never replayed into a conversation, so a
reopened conversation shows what was said and not a note about how the last turn
ended. The model-call log names it too. A row that used to read `context
canceled` now reads `context canceled (turn ended: taken over)`, which is the
one thing an autopsy of a vanished reply needs and did not have. `codeaf logs`
is where to look.

**A request cut out from under a turn that is still going is asked again rather
than reported.** You see `the reply was cut short · asking again · 2 of 4`, the text that
had arrived is thrown away, and the turn carries on. Nothing is silently lost:
if every attempt is spent, the turn ends with the reason said out loud.

Before 2026-09-09 none of this existed. A turn whose reply was taken away ended
with no answer, no error, no note and an idle status line, and there was no way
— on the screen, in the transcript, or in the log — to tell your own stop from a
second window taking the conversation over.

## It said nobody was left watching but I was sitting right here — the reply stopped, bash cancelled, which window did it think had gone, the engine holding this conversation was stopped

`nobody was left watching this conversation, so the reply stopped — ask again to pick it up` is only what you read when the conversation was let go of because nobody was watching it. A goodbye of your own says `the reply stopped when this conversation was left — ask again to pick it up`. An engine stopped on somebody's word while a window is still in the room says `the engine holding this conversation was stopped, so the reply stopped — ask again to pick it up`.

A window that just did something — pressed a key, answered a card — is still watching, even if its link dropped for a few seconds. That gap is a stalled call and the redial after it, not an empty room, and the reply is not stopped for want of a watcher.

When the unattended door does take a stop, it names the window it believed had gone: `nobody was left watching this conversation from tower, so the reply stopped — ask again to pick it up`. Without a name the sentence is the one above, unchanged.

## Why did my task not move to a stronger model — trouble with the connection never buys a dearer model

Three different things used to look the same to codeaf: **the connection** failed, **the
model** was not good enough, or **the work** could not be done. Only the middle one is worth
paying more for, and codeaf now tells them apart before it spends anything.

- **The connection.** Nobody answered, an endpoint refused, a reply came back empty, or a
  tool call arrived mangled. codeaf asks again on the *same* model and lets the router send
  it somewhere else. It never ends your turn and it never buys a dearer model — nothing
  about *who served* a request says anything about *who was asked*.
- **The model.** The check read the finished work and said something was missing, and the
  run it read had no connection trouble under it. That, and only that, sends the work back
  on the careful class.
- **The work.** The job could not be done, or the request itself is what your router is
  refusing. There is nothing to buy; you get the report.

Three runs of a measured comparison read the first as the second — four bad responses in a
row, and the task moved onto a model seven times the price for the rest of the run — and
that was between 57% and 82% of each bill. The run that never rolled four bad responses in a
row cost a fifth as much.

**And a dearer model is given back.** When the next check passes, the work goes back to the
model it started on, so one bad minute at a provider cannot become the price of the whole
job. There is also a ceiling of **$2** on what the careful class may spend on one task; past
it the task comes back to you with its report instead of buying another round.

**Where to read it afterwards.** Every one of these decisions writes a line into the session
file saying which of the three it was and what codeaf did about it, beside the failed
request it was made about.

## The model was printing garbage — a reply that repeats itself, started repeating the same line over and over, or comes back as gibberish

A model can lose the thread and stop writing language: one line or one letter repeated
until the token budget is gone, or words with two and three alphabets inside them. It
happens most at long contexts, and it feeds itself — a bad reply goes back into the
conversation, and the model reads its own nonsense before writing the next one.

So codeaf watches the reply as it arrives and cuts it where it went wrong. **None of that
text is kept**: it is not in the conversation, not in the session file, not sent back to
the model, and it comes off your screen. A dim line says so —
`the reply lost its thread · asking again · 2 of 2` — and the same question
is asked **once** more. If the second reply comes apart too, codeaf finishes it on the next
model in your `fallback models` row, saying so first:

```
the reply lost its thread · moving to gpt-5-mini
```

With nowhere to go, the turn ends in the sentence that says what to do about it instead:

```
error: the reply lost its thread twice — it came back as repetition and jumbled text, so none of it was kept. a different model may hold it (/model), or /compact to lighten the conversation
```

Both doors are real. A different model is different weights on the same conversation;
`/compact` is the same weights on a shorter one, and length is the condition this happens
in — which is why `/compact` is still worth doing even after a fallback model has rescued
the turn.

**How soon.** The reply is read at two lengths as it arrives. One token or one line over
and over — the shape a screen full of `</think></think></think>` is — is cut after about
a kilobyte of it, a second or two at the rates these endpoints write; a whole paragraph
repeated needs about four kilobytes before the repetition is plain. Before 2026-09-02
everything waited for the four, which was long enough for a person to give up and stop
the turn by hand first.

**The thinking is watched too.** A model that loops one glyph inside its thinking pass
shows you nothing while it runs to the output ceiling and bills every token of it. That
is cut the same way, with the same line, and nothing of it is kept.

**If you stop it yourself.** Press esc while a reply is coming apart and the text you
watched stays on the screen, but it does not go into the conversation: a dim line says
`the reply you stopped had lost its thread — that text was not kept`, and the next thing
you ask is answered as if it had never been written. A reply you stopped that was still
language is kept as it always was, up to the word it stopped on.

**What it will not cut.** Fenced code blocks are not judged, so a page of zeros, a long
test log, a generated table or a big JSON dump is safe however repetitive it is — up to
sixty-four kilobytes of one block. A fence that opens and never closes past that point is
read like everything else, because a code block that long with no end is a model that
opened one and then came apart inside it. Neither is a reply that is simply multilingual
cut: switching language between words is ordinary writing, and only switching *inside*
words counts. A short repetitive answer is never cut either — there has to be about a
kilobyte of it.

**The endpoint that served it loses standing.** A reply that had to be cut — because it lost
its thread, because it came back as tool markup, or because it went quiet and never came
back — is recorded against the endpoint that served it as an answer codeaf could not use,
and that endpoint drops down the order for the requests that follow. So does an answer that
came back with nothing in it at all. Its row in the provider fold then reads `bad replies` (see
*What the note on a provider row means*). It is not a ban: the mark fades on its own over about
an hour, and every usable answer it serves afterwards walks it back up. Recovery is by
serving properly, which is the only evidence there could be.

**Turning it off.** The row is `reply guard` on the **Models** category of `/settings`, `on`
or `off`, and the default is **on**. Off means you see whatever arrives, and keep whatever
you stop. You can also just
ask codeaf to turn it off; it is not one of the rows it refuses. The two clocks in the
section above have no switch — a request that produced nothing at all has failed by any
reading. Setting `routing` to `off` or `simple` on the same tab stops codeaf steering between endpoints
at all, and with it stops any of this being recorded.

## I stopped a reply and the text is gone — where the reply went after I hit esc, and why pressing escape on a broken reply deletes it

Press `esc` on a reply that has come apart — one line or one letter repeating, words with
two alphabets inside them — and the text you were watching **is not kept**. It stays on the
screen where you saw it, and nothing more happens to it: it is not in the conversation, not
in the session file, and it is never sent back to the model. A dim line says so:

```
the reply you stopped had lost its thread — that text was not kept
```

The next thing you ask is answered as though those words had never been written. That is
the point of dropping them. A reply that has lost the thread goes back into the
conversation as the model's own last words, and the model reads its own nonsense before
writing anything else — one bad minute from a provider becoming a bad afternoon for the
conversation. Stopping it by hand used to hand you the mess as your own kept reply.

**A reply you stopped that was still language is kept**, up to the word it stopped on,
exactly as it always was. The judgement is the same one codeaf makes on its own while a
reply arrives (*The model was printing garbage* above), so only the text that had actually
stopped being language is dropped — and the line above is the only time you are told, which
is how you can tell the two apart.

**It does not happen at all with the guard off.** `reply guard` on the **Models** category of
`/settings` is `on` by default; set it to `off` and you see, and keep, whatever arrives —
including whatever you stop.

Nothing here is recoverable. If the half-written reply was worth having, copy it off the
screen before you ask the next thing.

## Strange tags instead of an answer — the reply was tool markup, odd tokens like `<|...|>` on the screen

Some providers serve a model without translating its private tool-calling syntax, and the
model — asked to use a tool — writes the call as visible text: angle brackets, bars, a tool
name, a run of JSON, and no answer anywhere in it. The reply is well-formed as far as the
connection can tell, so without its own guard codeaf would show it to you and keep going.

codeaf reads the finished reply's shape — mostly symbols, a tool it was actually offered
spelled inside the markup, and no real tool call attached — and cuts it. **None of the
markup is kept**: not in the conversation, not sent back to the model. A dim line says

```
the model answered in its own internal markup instead of words — that text was dropped, asking again
```

and the same question is asked **once** more. The provider that served the markup is set
aside first, so the retry genuinely lands somewhere else. If the markup keeps coming, the
turn moves to the next model in your `fallback models` row, saying so:

```
the model answered in its own internal markup instead of words · moving to gpt-5-mini
```

With nowhere left to go, the turn ends in
`the reply was the model's own internal markup instead of an answer and was cut`, and
`/model` is the door — a different model, or the same model once its provider recovers.

**What it will not cut.** A reply with a fenced code block in it is never judged — asking
what a tool call looks like gets you an honest answer full of exactly this syntax. Prose
that merely names a tool is safe: the markup has to be the substance of the reply, not a
word in a sentence. And a conversation with no tools available cannot trigger it at all.

**The switch is the same one.** `reply guard` on the **Models** category of `/settings`
turns this off together with the repetition guard above; off means you see whatever
arrives.

## What has this conversation cost me — /cost, how much this chat has cost, and why the same conversation suddenly costs more

`/cost` (also `/usage`, `/tokens`) prints what this conversation has spent, and on
what, into the conversation. `/spend` is a different command and opens the **spend place**,
which is the whole machine's ledger rather than this conversation's — it was an alias of
`/cost` until the polish wave and is not one now. Up to eight aligned lines:

| Line | What it is |
|---|---|
| `spend` | the money, printed only when it is above zero — this conversation **and every task it started** |
| `conversation` | what the conversation's own calls cost |
| `tasks` | what the work it started has cost, running or finished — tasks, the nodes of an adaptive run, and a task handed to a program such as senior-dev |
| `tokens` | `48.1k in · 3.2k out`, or one half alone, or the combined figure |
| `cache` | `31.2k read · saved $0.0180` — the money half only when a price pair was published, priced at the model that served each call and unchanged when `/model` switches models |
| `model calls` | **requests to the provider**, deliberately not "turns" |
| `empty reflex answers` | paid reflex readings after a turn that returned no answer |
| `time` | how long |

`conversation` and `tasks` are dropped together unless the work has spent something, so a
conversation that has started no tasks prints `spend` alone. When they are there they add
up to the line above them, always — that is the whole point of printing them. The
same split is shown in a new conversation and after resuming it.

Paid workers from `/task solo` and other local tasks count under `tasks` as
they spend. Their calls contribute once to `spend`; attributing them to this
conversation adds no second charge. Both split lines appear when both halves
have spent money and their sum matches `spend`.

## Reopening a task-only conversation — each model call is counted once

Reopening a conversation whose first paid work was a task does not add those
worker charges again to the machine's spending ledger. The conversation's total
includes its tasks, but restoring that total is not another model call. This also
holds when a task finished before a restart left its saved run marked running,
and when the conversation already had paid turns of its own.

## Desktop saved agent spend after stopping a reply

An agent's saved spend is the conversation's cumulative total in `meta.json`.
The desktop engine's `agents.list` reads saved `spent_usd` from its disk row.
`agents.open` reads the saved figure from disk, including for a conversation
the engine already holds or is opening. Every `agent.changed` reads it when
the event is sent, and `agents.take` carries it because it answers through
`agents.open`. Other method answers omit `spent_usd`, so the desktop keeps
its last figure. A zero figure is omitted.

The total is saved when a turn ends. If a cancelled call's receipt is recovered
later, the engine saves the updated total and sends one `agent.changed` if the
figure differs from the one last said, without waiting for another message.
Duplicate or delayed save news sends nothing if that figure has already been
said. The charge is counted once.
`agents.budget.get` reads the live meter in `engine.spent_usd`, which may include
calls not yet saved to metadata.

## Why do the tokens on the status line jump instead of counting up

They count up. While a turn is running, the money and the token figures on the status
line **walk toward the new reading** over a couple of tenths of a second — the same
ease as the reply writing in — rather than popping from one number to the next. The
books stay exact; only what the line paints is in motion.

`/cost` and `/status` print the exact books, not the figure in motion. Opening a
resumed conversation, or switching to another one, lands on that conversation's own
bill at once. A screen-reader session never eases a number.

## Does the status line's money include what my tasks are spending — yes, live

**The `$` on the status line is the whole tree: this conversation and every task it
started, at every depth, while they are still running.** It is one figure, not two, and it
is the same figure `/cost` leads with.

**Adaptive runs are in it too.** A node of an adaptive run is work this conversation
started: its money is on the row while it is still working, under `tasks` when you ask
`/cost` for the halves.

**So is a program's run.** Every model call senior-dev (or another program codeaf carries)
makes for a task this conversation handed it names this conversation and that task on the
ledger, and it is on the row as it is spent, under `tasks` in `/cost`, and under the task
on the spend place. Its tokens and its calls reach this conversation's `tokens` and
`model calls` lines as well.

It used to be the conversation's own half alone. A task's money only reaches the
conversation's books when the task **closes**, so a family working for two hours left the
row saying `$2.53` while $51.05 was being spent under it, and the true figure could only be
found by widening the task column and reading the parent row.

Where the figure comes from: every model call writes one line into the spending ledger
where the call was made, and a task's line names the conversation the work belongs to. The
status line adds that up on the same clock the rest of the telemetry moves on — so a
number is on the row within a second or two of being spent, not at the end of the task.
Nothing is counted twice: a task finishing, a hand coming home, a run's node ending — each
moves its tally into the conversation's books and writes **no** new ledger line.

Two things follow that are worth knowing:

- **It never goes backwards.** If the conversation's own books hold more than the ledger
  can account for — an old session resumed, a ledger that was moved — the larger figure is
  the one shown.
- **The warm colour follows the figure you can see.** The `$` leaves the dim at four fifths
  of this conversation's own limit, measured on the whole tree. The refusal itself still
  reads the conversation's books, which each task's tally lands in as it closes.

To see the halves, ask `/cost`. To see one task's own bill, open its card.

## Why does the row show the wrong cost after I switch conversations — the money jumped when I switched chats, the figure came from the chat I left

**Switching hands the row over completely.** `/resume`, a row of the welcome list, taking
over a conversation another window was holding — every one of those doors zeroes the
money, the tokens, the cache and the context meter, because each of those is a fact about
one conversation, and then reads the arriving conversation's own bill out of its
transcript and its work's bill out of the spending ledger. Both readings are taken before
the first frame is drawn, so the row is right immediately rather than once the task column
has come up.

There was a spell where the tree's half did not do this: the conversation you left kept
its figure on the row of the conversation you arrived in, until something happened to
recompute it — typing `/cost` was usually what did, which is why the note and the row
could disagree for a moment. They cannot: the row and `/cost` read one figure through one
function, and if you ever see them differ, that is a bug worth reporting.

## Why the same conversation can suddenly cost more — one turn can make several model calls

`model calls` is the line people misread. One thing you type can become several requests to
the provider — every step of a turn is its own request — so this figure is normally larger
than the number of times you have spoken.

It counts every request that is written down, not only the ones in your turns: naming the
session, a judge deciding where something should be routed, looking at a picture, every
request a task's own agent made on its own lane, every request a harness run made
while it walked its program, and every request a program such as senior-dev made for a
task this conversation handed it. That is deliberate, because the `spend` line above it is the
sum over exactly those requests — `spend`, `tokens`, `cache` and `model calls` read the same
ledger and conversation totals, so a post-turn call or late receipt moves the counts with the
dollars.

**One request is not written down and so is not in either figure**: the one-token
measurement sent while you are typing. Your provider bills it and codeaf does not count
it — there is a section on that below, `Spend that /cost does not show`.

`empty reflex answers` appears only when that failure happened. Those requests remain in
the token, call and spend totals because the provider billed them; the separate count says
that the money bought no reading. codeaf retries one such answer with more room,
then uses the configured low-tier model for the rest of this session if it is still empty.

**Every line is dropped when its figure is absent.** A provider that publishes no cache
accounting says nothing about caches, rather than teaching you that your cache never hits.

It will not go silent. A session with no figures at all answers exactly:

```
nothing spent yet — this session has not sent a turn.
```

## Does /cost remember after I close and resume — is the spend kept across restarts

Yes. The figures are the **whole conversation's**, not this sitting's.

Every turn that spent something, and every call made beside a turn, appends a line to the
conversation's own transcript recording what it cost. When you resume, those lines are read
back and added up before anything else happens, and that sum *is* the session's totals. So
`/cost`, `/status` and the status line the day after show yesterday's money and tokens with
today's added on top, in one figure.

**The status line has it on the first frame** — you do not have to type `/cost` or send a
turn to make it appear, and the same is true of the phone status deck and the full status
sheet. It is the same figure on all of them, because they all read the one total.

Two things follow from that:

- A conversation whose transcript has no such lines yet — one written by an older build, or
  one that has genuinely never spent anything — reports only what has happened **since you
  reopened it**. There is nothing to rebuild from, and codeaf does not invent a figure.
- `/new` starts a fresh conversation with a fresh file, so it starts at nothing. Resuming an
  old conversation is the opposite: it picks the old bill back up.

The `model calls` count is rebuilt the same way, so a resumed conversation's call count also
covers the requests made before the restart.

## Is there a record of what I spent across all my conversations, by day or by model

Yes, a file on disk, and **the spend place reads it**. Press `alt+5`, or `tab` to it from any
other place, and it draws that file: which days, which models, and what the money was for.

Every cost line written into a conversation's transcript is also appended to one file for the
whole machine, `~/.codeaf/v3/usage.jsonl`, moved by `CODEAF_HOME` like everything else codeaf
keeps. **One line per model call, written the moment that call's bill comes back** — the
requests of a turn, and the calls made beside a turn such as naming a session or judging a
route, and background knowledge compilation. Knowledge calls appear in Spend
under the model that served them, even if an answer was empty or unusable.
Each line carries `calls: 1`, so a turn that used three tools is four lines rather than
one.

**That is why the figure moves while a reply is still being written.** The line is written as
each call is paid for rather than when the turn finishes, so a turn you interrupt, stop, or are
simply still watching has every call it has made so far on the file already. It used to be
written once at the end of a turn, which meant an interrupted turn's money reached the status
line and never reached this file, and the two disagreed about the turn in front of you.
Older lines, written before that changed, may carry a whole turn's worth on one row with a
larger `calls` figure; they add up the same.

Every line records: when it happened and which local calendar day that was, which model answered,
how many requests and how many tokens in and out, what it cost, the conversation it was made
in, the piece of work or the automation it was made for, and the project directory it
ran against.

Five things are worth knowing about it:

- **The figures are the bill, not an estimate.** Until this file existed, "what did opus cost
  me this month" could only be answered by opening every transcript on the machine, and "what
  did I spend on Tuesday" could not be answered at all — a conversation's own total has no day
  in it.
- **A call that cost nothing writes no priced line.** Missing receipts instead leave
  an explicit `unbilled` marker, so a missing price is never called free. The place obeys the same law and draws
  nothing for an unpriced call rather than calling it free.
- **A call the provider charged for and the stream never priced is asked about late.** A
  cut stream that named its generation is matched to the provider's own receipt in the
  background. A found receipt writes its exact cost and token counts on a row marked
  `reconciled`; when no receipt can be had, no figure is invented and a durable `unbilled` marker is
  written instead. The reply never waits for this accounting.
- **A record that could not be written is counted and said.** Writing this file never makes a
  reply wait: if the disk stops answering, the row is dropped rather than the turn. When that
  happens the spend place's top line and the Spending tab both grow a reading — `3 spending
  records could not be written` — so a figure that is short says so instead of quietly reading
  as a cheaper day. Nothing is drawn when nothing was lost, which is nearly always.
- **Work is counted once.** A task's own requests are recorded where they were made. Its spend
  is added to the conversation that started it as it arrives, and that addition is deliberately
  not written here, or the same money would be counted twice. **That holds for every kind of
  work, not only tasks** — the nodes of an adaptive run record their own requests and are
  added up afterwards the same way. Until this was fixed they were on this file twice, so a
  day that included a run read high, and the daily limit was reached before that much had
  actually been spent.

The status line shows **this conversation and its task family**, combining the current
ledger reading with the conversation meter. `/cost` prints that same scope with its
breakdown; `/spend` opens the ledger for the whole machine.

## Does the usage file say whether a call was paid for or included in my plan

Only where the road that answered said so. Each line in `~/.codeaf/v3/usage.jsonl` written by
this build also carries:

- `id` — the line's own name, given once when the line is written and never changed, so the
  same call read twice is still one call. Older lines have none.
- `billing` — `metered` or `included`, written **only** when the billing door you connected
  through states it: a provider's plan door says `included`, its pay-as-you-go door says
  `metered`, and a paused plan that you allowed to overflow onto pay-as-you-go writes
  `metered` for the calls that went that way. `billing_basis` names the door it came from.
  A service with one road, the default router, a custom endpoint and a ChatGPT sign-in state
  nothing, so their lines carry no `billing` at all. A zero cost, a direct key or a `:free`
  model name is never read as included.
- `price` — where the cost came from: `provider` for the charge on the answer itself,
  `receipt` for a cut stream's later receipt, `list` for counted tokens times the model's
  published price. A line with no cost has no `price`.

A late receipt keeps the billing of the request it belongs to, even if the connection was
changed before the receipt arrived. Nothing here stops or limits a call; it is a record.

## The spend place — what days and models cost, and what the money was for

`alt+5` opens it. It reads the machine-wide ledger above when you walk in and again on the
same three-second beat every place runs on, and it draws three things:

- **the window and its total** — `14 days came to $34.10 · 41.2M tokens` on the left of the
  head row and the window itself at the right, as the control `shift+← aug 12 – aug 25 →`
  with `shift+↑ coarser` beside it. The left field **says which total it is**: the line above
  it is the day (`today $3.42 of $500`) and this one is the whole window, so each figure
  carries the period it is the total of. It is counted in the grain's own noun — `14 days`,
  `4 weeks`, `6 months` — and on a narrow frame it gives up the words before the figure:
  `14 days · $34.10`, then `$34.10`. The dates themselves are spelled once, between the
  arrows;
- **a chart of the window**, under that row, as wide as the frame allows — every bucket gets
  the same number of cells, up to eight, so a fortnight on a wide terminal is a shape you can
  read rather than fourteen cells in the corner. Its axis is **two dates**: the first bucket
  at the left, and at the right the last one, called `today` when it is today. There is no
  money on the axis — the money is the line above it;
- **which day was loudest**, as the last clause of that same head line:
  `14 days came to $34.10 · 41.2M tokens · loudest day: $21.40 aug 20 (the-filings-sweep)`.
  It had a row of its own between the chart and the first table, which is a sentence saying
  what the line above it already says three facts of. On a narrower frame it gives up what
  the day was mostly spent on — that name is a row of *by topic* a few lines below —
  and then the clause altogether, before ever crowding `shift+↑ coarser` off the line: a
  key that is not drawn is a key that does not work, so the sentence yields to the control.
  **Both figures on this line are exact** — `$0.0068`, not the `$0.01` the tables floor to —
  because a floor is a column's rule and a total in a sentence has nothing to line up with.
  `/cost` and Settings→Spending say the same figure;
- **one cut of the ledger at a time**, and its heading is the control that swaps them.
  `by model` and `by topic` are the same money added up two ways — every dollar under one
  heading is also a dollar under the other — so a page drawing both asked you to read one
  bill twice. Walk the cursor onto the heading and it wears arrows: `← by topic →`.
  **`←`, `→` and `enter` all step it**, and the ring wraps, so neither arrow is ever a key
  that does nothing. The arrows are drawn only while the cursor is on that row, because `→`
  on every other row of this place opens that row's verbs — a key is drawn where it is
  bound — and the heading keeps its own colour in both states: the **band** is what says the
  cursor is there, and the arrows say what the keys do. The foot names the cut the arrows
  lead to. **An empty window keeps the control**, for the reason it keeps the window
  header: paged back onto a quiet fortnight it is the only thing on the frame a key can act
  on, and without it `by model` had no way back;
- **by model**, dearest first and **walkable like any list here**, each row carrying
  **the role it is bound to**, its call
  count, its token volume and what it cost. The role stands **first after the name**,
  because what a model *is* on this machine reads with the name it follows, while the
  calls, the tokens and the money are three readings of one quantity and belong together.
  It is the **crew binding** — `execution`, `conversation`, `verification`, `naming`,
  `planning` — read from the settings as they stand right now, and never the auxiliary word
  one call gave itself. That is the point of the column: seeing that execution is most of
  the bill sends you to the one row that changes it. A model that is on the bill and is
  bound to nothing today draws **no role word at all**, and a model bound to two choices says
  both. The rows **open nothing** — a model is not a thing money was spent *on* — so the
  foot over one keeps `→ the limits` and never promises `enter`; they are stops so that a
  long table scrolls under the cursor. A model is drawn by the word you say out loud — `claude-opus-4-1`, not
  `anthropic/claude-opus-4-1` — which is the spelling `/model`, the crew chips and the
  status line all use;
- **a role field with nothing bound to it** gets a row of its own under the models —
  `planning · unbound · follows execution` — because "planning costs nothing" and "nothing
  is bound to planning" are opposite facts about the same blank. There is no figure on that
  row: no line in the ledger names a field, so there is nothing measured to put there.
  **Today only the conversation field is drawn at all.** A window holds a client for the
  model you are talking to and for no other; the other choices are answered where their
  own session is opened, so this window cannot tell "nothing is bound" from "I cannot ask" —
  and the emptiness law says an unknown is drawn as nothing rather than guessed at;
- **by topic** — the four things money is ever spent on: a piece of work, an automation,
  a conversation, or background knowledge compilation (`learning from your conversations`).
  **The dearest twenty are shown** and the rest fold into one line — the body scrolls and
  the cursor carries the window with it, so a long table costs a short terminal nothing. Work
  with **no id of its own** — the hands a reply forks, the check that reads what a piece of
  work left — is on the row of the conversation it belongs to, and id-less knowledge calls
  appear under `learning from your conversations`;
- **by automation** — the automations, under a heading and columns of their own,
  **drawn with `by topic`**. An automation is one of the things money was *for*, so it is
  a third heading rather than a third cut, and the control above it stays on `by topic`.
  Its facts are not a task's: what you want of one is how often it called the model and
  what one call cost, so its row is its title, `88 calls`, `$0.04 a call` and its total,
  rather than a project and a kind word it has no use for. Spending recorded by the
  standing orders that automations replaced is counted here too, under the id it was
  written with, because nothing names it any more.

**A row gives up its words before its figure.** A long name or project pushes the fields
behind it, but only as far as the cells the money needs: what gives way is the words, never
the figure the row is read for. The project column is bounded where it is drawn as well as
where it is measured, so a folder named `agentfield-control-plane-web-ui` reads
`agentfield-control-plane-…` rather than shoving the money off the edge.

**The money on every row of both tables is a column of cents.** A row that cost less than
a cent reads `$0.01` — the smallest figure the column can say and still be read — rather
than `$0.0068` or the words `under a cent`, both of which this page used to draw and
neither of which a person can line up against the row above. It rounds up, so a window
full of slivers can show rows that add to more than the heading above them; the heading,
the `today` pointer line and the Spending tab all keep the exact arithmetic. A call that
cost nothing has no row at all, which is the emptiness law and not a rounding.

**The three headings are one set, and the tab already said `spend`.** They read `by model`,
`by topic` and `by automation` — eight to thirteen cells each — and each says only which way
that table cuts the money. The first two were sentences (`what ran it · by the model, and
the role it was bound to`, `what it was for`), each naming the page's subject again before
getting to the point. A heading in
this set says how its table cuts the money and leaves the columns to say what they hold —
the role, the calls and the tokens are all unnamed up there.

**Every table on this page has four columns**, and they are the same four questions asked
of the same money:

| | | | | |
| --- | --- | --- | --- | --- |
| *by model* | the model | the role it is bound to | its calls · its tokens | what it cost |
| *by topic* | the task or the conversation | `task` or `chat` | its project | what it cost |
| *by automation* | the automation | its calls | what one call cost | what it cost |

**What a row *is* stands first, right after its name**; the figures stand together behind
it. The kind word is `task` and `chat` — column words, not sentences. It read `a task` and
`a conversation`, which is how prose names those things and twice what a column needs.

**The name is left-aligned and everything else is pushed right and right-aligned.** What a
row is *about* is read from the left, where your eye already is; what it *cost*, how many
calls it took and what it was bound to are read by comparing them with the row above, and a
comparison is made on a figure's right-hand edge. So the facts travel together in one block
and the names run out to meet them. The call count keeps its unit word — `9,400 calls` —
because the page has no header row; the token column does not, since `3.2B` beside
`128,400 calls` is already plainly a different kind of number.

**That block ends where the chart above it ends** — the `today` point, with the last
bucket's date already standing under it. The money used to be flushed to the frame, which
on a wide terminal put the one figure every row is read for forty cells away from the counts
it belongs with. A window zoomed so far in that its chart is only a few cells wide falls
back to the frame, because a table has to be drawn somewhere.

**There used to be a bar beside every model**, its share of the dearest one. It is gone: the
list is sorted dearest first and every row says what it cost, which is the same comparison
in figures you can also subtract — and the bar cost a reserved column, plus a second
reservation in front of it so a role word on one row could not push it out of line.

A name column is the width of what it holds and is **never squeezed** to keep a field behind
it; a name wider than its column keeps every cell of itself and starts the next field one
space late. On a frame too narrow for the whole table, **whole fields go** in order of what
they are worth — the token volume first, then the role, then the calls; the kind word before
the project — never a figure with its tail cut off, and never the money. Where a field
*stands* and what it is *worth* are two different questions: the kind word leads the block
and is still the first thing given up.

**Figures are written the same way wherever they appear.** Money over a thousand carries the
mark — `$4,210.55`, and a limit `$50,000` — and so do call counts: `128,400 calls`. Token
volumes climb `842`, `12.4k`, `1.2M`, `3.2B`, one decimal and no more, so a number never
keeps a unit it has outgrown.

The ledger holds **ids and no titles**, so the place joins each id against the records it is
already reading — the project's own index of what it ran, and the list of automations — to
put a name on the row. A thing neither of them knows keeps its id.

**`enter` on any row under "by topic" or "by automation" opens the thing itself**, and
the foot says so on every row that is a door — `enter opens what spent it`. The headings
said it too for a while; the heading over the cut is the control that swaps cuts now, and
a control with an unrelated instruction after it is two objects on one line. A task opens **its own record card** in the activity page, with the list
behind it parked on that row; an automation opens `/automations` with the cursor **on
that automation**; and a conversation **opens** — brought forward if this terminal already has it,
otherwise opened beside the one you are in, with all of that door's refusals (a folder that
has since gone says so). A task is found by the pair that identifies one, **its id and the
conversation that ran it**, because ids restart with every conversation — two conversations
each holding a task `7` are two different pieces of work. A row whose thing the record no
longer holds refuses where it stands: `that piece of work is not on this machine any more`,
or `that conversation is not on this machine any more`. It used to open the *place* and leave you to find your own row, and
a conversation went to home rather than into the conversation.

**There is no budget editor here and there will not be one.** The page answers *what did it
cost*; *what may it spend* is the Spending tab, and this page **points** at it rather than
holding a second copy of it. The first line of the page is that pointer, dim:

```
today $3.42 of $500 · /budget sets the limits
```

`enter` on that line opens the Spending tab, and so does `→` on any row of the page followed
by `b` — the verb strip that opens there is one letter, `b the limits`. A cap on **one task**
is a different figure and is set where that task is started — on the composer layer's third
line, before you send it (the tasks page, *a task started from the composer carries a cap*).

The pointer keeps the emptiness law on both halves: a day with nothing on it says nothing
about today, and a machine with no daily limit reads `today $3.42 · no limit` rather than
drawing a fraction with nothing under the line.

**An empty window is not an empty machine.** Until the ledger has a priced line at all, the
place says what it is for and nothing else, which is what every place with nothing to draw
does. Paged onto a fortnight nothing was spent in, it keeps its head row — `nothing spent`
on the left and the control on the right — because that control is the only thing on the
frame naming the window the arrows move.

## Moving the spend window — the time keys

Time is two questions, so it gets two arrow axes and no letters:

| | |
| --- | --- |
| `shift+←` `shift+→` | move the window **by its own length** — one press is the previous or next fortnight, not the previous day |
| `shift+↑` | coarser — a fortnight of days becomes a fortnight of weeks, then of months |
| `shift+↓` | finer, the exact inverse |

The cut of the ledger is its own control and has nothing to do with time: walk onto the
heading and `←`/`→` swap `by topic` for `by model`. The window opens on **the last 14 days,
by the day**. The label between the arrows is the
reading and the control at once, and the same head row is drawn on the activity page. A
terminal too narrow to draw the control has no window there at all — the
keys do nothing rather than moving something nothing on screen reports — and the zoom keys
are bound only where `shift+↑ coarser` fits beside the arrows. A week buckets from Monday; there is no year rung, because a
window of years is a question about a machine older than this program.

Moving the window costs nothing on disk: the lines are already in memory, so a fortnight back
is the same reading answering a different question.

## Everything at once — /status

`/status` (also `/info`, `/context`) prints **every fact the status line can carry**, one per
line, into the conversation. Usage totals are refreshed first, so a command typed between
turns answers from what the session holds now.

The labels come in this order, each dropped when its value is empty: `session`, `task` (only
inside a task room), `model` (the full routing address, with `:level` when a reasoning level
is set), `crew`, `task model` (only in a room), `served`, then the telemetry segments under
their own words — `background`, `changes`, `spend`, `context`, `cache`, `rate`,
`compaction`, `approvals`, `connection`, `state` — then `tasks`, `automations` (while
one is on the clock or running), `place`, `keys`, and finally `file`.
Labels are padded into two aligned columns.

The `crew` line sits directly under `model` and says the crew is auto, with any seat you
pinned after it:

```
crew     auto · pinned checker moonshotai/kimi-k3
```

On the live status line the crew is one short segment — `crew auto`, or `crew auto · 1 pinned` — at
the head of the telemetry beside the model, and among the first a narrow row gives up; the
`crew` line here and on the phone's status sheet is the full reading. A **remote** session
opened with `--host` gets no `crew` line or segment at all: its crew is the other machine's.

Two things differ deliberately from the status line on screen:

- the session **file** is added, because a path is a thing you copy into another program;
- the `spend` line is **dropped** when nothing has been spent. The live status line keeps
  `$0.00`; a note printed into the conversation must not.

Over `--host`, the `place` and `file` values are written in full as `machine:/path`.
After the first connection measurement answers, `connection` is a sentence such as
`the round trip to devbox is about 3ms`; while redialling it is the reconnecting sentence
instead. With no measurement there is no connection line, never `0ms`.

## How much room the conversation has, and giving it a longer context window

The context window is, most specific first: the window the session's own model catalog
publishes for the model actually in use, then the window the session was configured with, then a conservative default of
**128,000 tokens** (the smallest window among the models this surface routes to).

Compaction is triggered at **`window − max(15% of window, 16384)`**, with that reserve
clamped to at most half the window. When a pass runs, the **verbatim tail** it keeps is
**20,000 tokens**, capped at a quarter of the window. A pass folds down to a target **half
a reserve below the trigger** — about 99,200 tokens on the default window against a trigger
of 108,800 — so the next few steps of growth do not start another pass; the page on
compacting over and over explains why that headroom exists.

The current size is the larger of two figures: the context size the provider last reported,
and an estimate of the transcript at 4 bytes per token. That way a 300KB tool result appended
since the last response is already visible to the threshold.

An unknown window has no threshold at all.

## The most tokens one request can carry — the model's own window, and the ceiling an endpoint puts on it

The model catalog is the starting window. Before sending a conversation request, codeaf
checks the encoded messages, tool schemas and replayed reasoning, the output allowance
including thinking, and a safety margin. It uses the smallest known context window among
endpoints the request can reach. A strict provider pin excludes other endpoints; an
advisory order does not. A request that carries tools is measured against endpoints
known to take tools; after a pinned endpoint refuses it, that endpoint's learned
limit also sizes later tool requests. A limit learned from a refusal counts for
30 minutes even when the endpoint is absent from the sheet. With default routing
the router can still send a tool request to an endpoint that takes no tools. If
that endpoint refuses it as too long, codeaf sends
the same request once more before shortening anything; its window does not size later
tool requests unless that endpoint is pinned.

An endpoint's explicit total limit is remembered by base URL, model and provider in
`model-quirks.json` for 30 minutes, then learned again if it still holds. A rejected
prompt's length is **not** a total context limit. Old model-wide `served_window` guesses
are no longer used to size requests.

## Learned model request facts after restarting

codeaf remembers request shapes an endpoint refused, such as a disabled reasoning
pass or a cache breakpoint, in `model-quirks.json`. Saves made by one running
process preserve its latest learned facts when the writes finish, even when
several requests learn at once. Saving stays in the background; the next request
uses the fact already held in memory.

A missing, unreadable or unwritable memo is a cache miss: codeaf may learn the
endpoint's refusal again. Concurrent separate processes sharing the same profile
still replace the same cache file; their learned sets are not merged. Endpoint
context limits retain their existing 30-minute lifetime.

## How much room is left for the answer — the output cap, max_tokens and the safety margin

When no output cap was requested, the total output allowance is the smaller of the answer
room setting and a quarter of the effective window. It is sent as the request's
`max_tokens` only when it does work — a thinking budget, a window too small for an ordinary
answer, or an endpoint that stated its window when it refused — and an ordinary request
leaves the output cap to the endpoint, since an unasked cap can rule out an endpoint whose
own cap is lower. It may shrink to fit, while normally
keeping at least 512 output tokens (an eighth of a very small window). A thinking budget
shrinks to fit beside room for an answer, and is dropped below 1,024 tokens, so thinking
alone never makes a request too long. The safety margin is 5% of the window, bounded between
512 and 8,192 tokens. These are estimates, not a provider tokenizer.

If the request still cannot fit, it is shortened before sending. If protected content
cannot fit either, codeaf stops locally with `context needs shortening before sending`,
naming the input, the short answer it kept room for and the safety margin, and suggests
compaction or a larger-context model. This guard stays on with `--no-compact`.
The status line still shows the catalog window; an endpoint may have a smaller limit.

## A task or a worker on another model gets that model's window

Work that leaves the conversation — a task's worker, an adaptive run's worker, the
reader that checks a task — often runs on a different model from the one you are talking
to. Each of those asks the same model catalog the conversation asks, for **its own** model,
so a worker on a million-token model folds at a million-token model's line.

Before this it was handed nothing at all whenever its model differed from yours, and so
fell back to the conservative 128,000-token default however much room its model really had.
That was the whole of why a long run could fold its work again and again while every model
in it advertised ten times the space.

When nothing can say — a model the catalog has never carried, a machine that has not
reached the catalog yet — the answer is still the 128,000-token default, which is the
smallest window this surface routes to and the safe direction for a guess to be wrong in.

## What happens before the conversation is compacted

codeaf uses mechanical reductions first; a summary is written only when they are not
enough (see *What a compaction pass keeps*).

**During one long turn, tool output has its own working-set bound.** Once tool observations from the turn
cross **64,000 tokens** — or half the trusted context window when that is smaller
— codeaf replaces already-seen tool results from that turn with the same readable pointer
lines described below. It works in whole tool batches, oldest first, while leaving the
latest **20,000 tokens** verbatim (capped at a quarter of a smaller window). The result from
the batch that just ran is never folded before the model has seen it, and neither your
message nor any assistant text is folded.

The pass aims below the trigger, at the midpoint between the kept tail and the working-set
line. That headroom matters because rewriting a result makes the provider's cached prefix
cold from that point; one deeper pass is cheaper than another rewrite every round. When it
runs, the transcript gets one line such as `[folded 8 results · ~24k tokens]`. The full
result bytes remain in `logs/stubs/`, the model can `read` the path in each stub, and the
session journal keeps the original result bytes.

One shape of result needs no copy filed. When the turn has read the **same file several
times**, the older slices point at the file itself — the stub names the path with the
`offset` and `limit` that bring that slice back — and the newest slice is kept whole,
because those bytes were never anywhere else to begin with. The journal keeps them too,
as it keeps everything.

**Rung 0 — what an old result looks like in the request.** Before any of the rungs below
fire, the copy of the conversation that goes to the model already carries the tool results
of *earlier* turns shortened. Your transcript and the session journal keep every byte; only
the request is shortened, and only for results the model has already worked from — the newest
batch and everything the running turn has produced go verbatim. A shortened result reads:

```
[reduced view: bash · 41208 bytes · full: /home/x/.codeaf/v3/projects/-you-work/<session>/logs/stubs/9c2f.txt]
go build ./...
…[40608 bytes elided]…
FAIL	./internal/session	0.412s
```

Both ends are kept — the first 200 bytes, which is what ran and where an error message
lands, and the last 400, which is what it concluded — with the exact count of what was cut
between them. The pointer is the same one a stub gives (next section): the result's own
bytes, filed under `logs/stubs/`, which `read` opens and pages through at any size. Where
there is nowhere to file them it is the session journal with the call id to grep for — a
real file, though a journal line is JSON and `grep` clips a long one. **A conversation that
can name neither says `full: not retrievable`** rather than a path that is not there.

**A `store:` id is never given as a pointer.** It used to be, whenever memory was on, and
at that time no tool could fetch a store message by id. `search_conversations` now opens
a bounded exchange by a source reference, but it does not replay a whole tool
result. A stub still names the file containing the full bytes. When a turn has made so many calls that even these views
are too much, the oldest fall back to the same one-line stub described next.

**Rung 1 — stubbing.** At the end of every completed turn, tool results older than the last
**4 turns** and larger than **1500 bytes** are replaced *in the live context* by a pointer
line naming the tool, its first line, its size and where the whole of it lives:

```
[tool: bash · go build ./... — 0 exit · 41208 bytes · full: ~/.codeaf/v3/projects/-you-work/<session>/logs/stubs/<hash>.txt]
```

The bytes are written to disk first, named by their own digest, and the model can `read`
them back at any time.
**They are written in this conversation's own folder, under `logs/stubs/`, and never in your
project**: a stubbed result is the harness's own droppings, not your work. That holds for a
task's worker too, however long the files it reads — its stubs are filed with the
conversation that sent it out, not in the checkout it is working in. Only a conversation
with no folder at all falls back to `<workspace>/.codeaf/stubs/`.
**The journal is never stubbed** — the record on disk keeps the whole result. An interrupted
or failed turn is left alone, and a session with no workspace does nothing here.

**A pass that would not pay for itself does not run.** Replacing a result part-way down the
conversation makes every byte behind it new again as far as the model's provider is
concerned, and new bytes cost about five times cached ones. So a pass only goes ahead when
what it reclaims is at least an **eighth** of what it would put back on the meter — otherwise
it leaves everything alone and looks again at the end of the next turn, by which time the
same results are usually part of a batch worth doing. This is why one middling tool result
sitting in a long conversation can stay whole for several turns and then vanish all at once
alongside others.

**What changes while you work is kept at the back, for the same arithmetic.** The two short
notes codeaf keeps in front of the model that move as the work moves — `<state>`, what this
conversation is doing, and `<elsewhere>`, what other windows on this project have landed —
are appended at the *end* of the conversation and never written into the system message,
because a system message that changed would make every message behind it new again, while a
note at the end costs only the note.

**The fold.** If the transcript is still too big after stubbing, the oldest
**assistant** work is replaced by one marker line. It is not a summary: nothing is described
and nothing is decided.

```
[folded 43 messages · grep or read ~/.codeaf/v3/projects/-you-work/<session>/journal.jsonl, lines 12..40]
```

**Your own words are never folded.** A person's messages are the one thing in a transcript
nothing else can reconstruct, so the fold walks past them and takes only the assistant's.

## What a compaction pass keeps

Compaction first asks no model: tool results can become pointers to their full bytes, and
older assistant work can become a marker naming the saved journal. Only when that cannot
reach the line the pass needs does compaction summarize the oldest part, your older
messages included, with a note marked `[context compacted]`. The summary uses the
conversation's model, with `glm-5.3-flash` as the Z.ai Coding Plan default. The system prompt
and your three most recent messages, with everything after them, stay word for word
when no cut can reach the line. If a cut can reach it, codeaf chooses the one that
keeps the most. Recovery from a refused request can keep fewer to reclaim the
missing room; your latest message always stays word for word.

Routine cleanup keeps the latest 20,000 tokens, capped at a quarter of the window, and
protects the running turn. `/compact` and necessary request-size recovery can also fold
older completed batches within the running turn. They keep a 4,096-token tail, capped at
an eighth of the window, and always keep the newest assistant/tool batch whole. A batch
that alone exceeds the allowance stays whole; pending tool calls are not discarded.

Manual compaction does not wait for the automatic threshold. It folds eligible history
outside that smaller tail. Necessary recovery takes enough older work to buy headroom,
then checks the newly assembled request again. Those two free steps paraphrase nothing;
a summary paraphrases the older part, while the originals stay in the session journal.
Removed reasoning leaves together with the assistant message it belongs to.

`nothing to compact — your messages and recent work are kept` means no eligible material
could be reduced. It does not mean the whole request fits. A genuinely concurrent pass
may return `session: a compaction pass is already running`.

## What happens when the conversation gets too long — when compaction happens by itself

Routine compaction starts after a step crosses the automatic threshold. Necessary
compaction also runs when the assembled provider request cannot fit, regardless of
`--no-compact`. It considers the input, tool definitions, replayed reasoning, output
allowance and safety margin together.

A provider can still reveal an unknown or changed limit. codeaf recognizes that overflow,
reads a reported total limit when available, and retries only after reducing the request,
learning a changed limit or correcting its input estimate. There are at most **two recovery
attempts per failed generation**. A successful response resets the allowance, so a later
overflow in the same long turn can recover too. Completed tool actions are not rerun.

A pass that reduces history shows `compacting ~84k tokens`, then a `compacted` line
reporting the work folded and the size reduction. Automatic attempts that find nothing
to reduce leave no seam; `/compact` still reports its no-op. Your scrollback and the journal keep the original record. The
model's fold marker names the journal so `read` or `grep` can recover the omitted work.

Recovery from a refused request can also end with a summary of the oldest part of the
conversation, written by the conversation's own model. If your most recent message and the
newest working batch still cannot fit, shortening stops and the request is refused locally. A new conversation or a larger-context model is needed.
An unfamiliar endpoint can still reject a first request: estimates and published limits
cannot guarantee that every provider's initial response succeeds.

## /compact — compacting now

`/compact` runs a reduction immediately, even below the automatic threshold. It notes
`compacting…` and works off the input loop. Older completed work becomes pointers to the
full journal first, which makes no model call. If enough older conversation remains,
the conversation's own model summarizes it, your older messages included — in the same
pass, so one `/compact` goes as far as it can.

Your three most recent messages and everything after them stay word for word when
no cut can reach the line. If a cut can reach it, codeaf chooses the one that keeps
the most. Recovery from a refused request can keep fewer to reclaim the missing
room; your latest message and system prompt always stay.
Success reports `⚭ compacted · about N to M tokens` when the measured count fell, or
`⚭ compacted` without a size when it did not; those figures are estimates. A no-op says
`nothing to compact — ` and why. A pass still running after five minutes says
`still compacting — it is taking longer than usual and finishes on its own; the token count in the status line drops when it lands`. Other
failures say `compact failed: ` followed by the reason.

There is no separate compaction model or summarization setting. The smaller retained tail and the
explicit reduction distinguish this command from routine automatic cleanup.

`/compact` ends with a model-written summary whenever at least about 1,000 tokens
of older conversation are left to summarize. Z.ai Coding Plan summaries normally
use `glm-5.3-flash` on the same connection. Its cost counts toward the
session's spending like any other call. Each summary request gets two minutes multiplied by
the conversation endpoint's `response.patience`, so a local model gets 20 minutes under `auto`.

## Turning automatic compaction off

Launch with `codeaf chat --no-compact` or `codeaf resume --no-compact`. The flag's own help
text reads `never compact automatically`.

What it turns off is exactly the automatic threshold check. Still working:

- `/compact`, when you ask for it, and
- the request-size guard and recovery when the provider refuses a request as too long.

With a `--host` remote launch the flag is **refused rather than ignored**, because it cannot
travel to the other machine.

## What am I allowed to spend — the limits codeaf ships with, and turning them off

Every limit codeaf ships with is a **backstop against something going wrong**, not a
budget. Nothing here is a number anybody chose for you, so all of them start large enough
that ordinary work never reaches them.

They live on **one tab**: `/settings` → **Spending**, which `/budget` opens directly.

| Row | Ships reading | What happens at the line |
| --- | --- | --- |
| **per day** | `$500` | new work waits for midnight or for you to raise it here |
| **per conversation** | `no limit` | this conversation stops starting new turns; the turn in flight always finishes |
| **per plan** | `asks first above $100` | a planned job estimated above it quotes its step count and its price and waits for your go-ahead — it asks, it does not stop |
| **per task** | `$5 a task` | an ordinary task's next priced call is not made; set in `/crew`. senior-dev has its own run ceiling |
| **per automation** | `$5 a run` | that run's work stops there, as `incomplete · reached its $5.00 cap`; each automation may name its own |

Above those limits the category leads with **`today`**, which is a reading and not a setting:
`$3.42 of $500 · resets at midnight`, or `$3.42 · no limit` on a machine with no daily
limit. Before the first model call of the day it is **not on the tab at all** — a machine
that has not spent anything has not spent zero.

Under `today` a second reading appears **only when something went wrong writing spending
down** — `unwritten · 3 spending records could not be written`. Writing the ledger never
makes a reply wait, so a disk that stops answering costs a record rather than a turn; the
row is there so a figure that is short says so. It is absent on any ordinary day.

The `per conversation` row carries a receipt of its own, `this one $53.58`, and it is the
**same figure the money segment on the status line draws** — this conversation and every
piece of work it started, whether or not that work has finished. It used to say only what
the conversation itself had spent, so the tab and the row a person pressed to get here
disagreed while a task was running. It also counts a call whose receipt arrived after its
turn ended, the same moment `today` does.

**Three are rows you can edit** — daily spending, per-chat spending and the plan approval threshold. `per task` and `per automation` are **readings**: they are real rails, and
neither is a number a settings row could hold. The sections below say why.

Open **Spending** for monetary limits. There is no practice limit: codeaf no longer practises on its own, so nothing is set aside for it.

## Where are the spending limits — the Spending tab, and every door onto it

The settings panel's tab bar reads, in order:

```
General · Models · Memory · Tasks · AI teams · Permissions · Spending · Connections · Devices · Privacy
```

Money is on **Spending** and nowhere else. The rows that used to share it are on the two
tabs beside it: **Permissions** is what codeaf may do without asking you first (tool
approvals, tool exceptions, shell command rules, guardian, approval countdown, task
countdown, who settles work that needs a look), and **Tasks** is how work you can walk
away from is run (starting a task, check task work, task repair rounds, tasks at once,
busy machine, memory floor, task model).

**Six doors open that one tab, and none of them is a second editor** — every one lands on
the same registry row, so what you set through one is what the others show:

| Door | What you do |
| --- | --- |
| `/budget`, also `/limits` | opens the tab with the cursor on `per day` |
| the money segment on the status line | press `$0.14` — it opens the tab. It brightens under the pointer to say it is a door |
| the spend place (`alt+5`) | `enter` on its first line, the dim `today $3.42 of $500 · /budget sets the limits`, the same figure the top line of every place draws |
| the spend place, from a row | `→` opens the verb strip, where `b` is `the limits` |
| a refused turn | the message names the limit that stopped it — `/budget conversation` or `/budget day` |
| the first-run setup | its `Basic settings` screen, whose **Daily limit** row writes this same row. It asks about the day's limit only — `per plan` and `per conversation` keep their defaults there and are changed here |

`ctrl+,` opens the panel itself, and `←`/`→` walk to **Spending** from wherever it opened.

## How do I remove the daily limit — no limit, none, and why $0 is never shown

Type **`none`** on the row, or `/budget none`. Every one of these spellings lands the same
thing on any money row: `none`, `no`, `off`, `unlimited`, `∞`, `no limit`, `nolimit`,
`never`, and plain `0`. The row then **reads `no limit`** back to you, and it stays that
way across restarts — a written-down `0` is your own instruction, not a value to be
reverted at the next launch.

**`$0` is never rendered.** A money row with nothing set reads its own word for that, and
each row has a different word because each rail means something different at zero:

| Row | What it reads with no limit |
| --- | --- |
| `per day` | `no limit` |
| `per conversation` | `no limit` |
| `per plan` | `never asks` |

That is the emptiness law applied to money: `$0` would read as *zero dollars allowed*,
which is the exact opposite of what it means on these rows.

What a money row will accept, in its own words: `an amount in dollars, like 5 or 2.50 — or
none for no limit`. Anything else comes back as `that's not a dollar amount — a number, or
none for no limit`, and nothing is written.

## Why did it stop and ask me about money

Four different limits can put a question or a stop in front of you, and each says which
one it was:

- **`per plan` — it asks, it does not stop.** A planned job estimated above `$100` quotes
  itself before it starts: *"… comes to 12 steps, about $4.10 at what work like this has
  cost here. Start it, or trim it first?"*, with `yes, start it` and `hold it — I'll trim
  it first` as the two answers. Answered once, the decision stands for that job. Set the
  row to `none` and it never asks.
- **`per conversation` — it stops.** `conversation limit reached · $2.05 spent of $2 ·
  /budget conversation changes it`. The section on that below has the whole of it.
- **`per day` — the day's work waits.** When the day's calls reach the daily limit, new
  work waits for midnight or for you to raise it. `/budget 800` raises it where you stand.
- **A task's own cap.** A task started from the composer layer (`alt+enter`) carries the
  figure on that layer's third line — `it may spend up to $100.00 before it asks` — and
  stops before its next turn when it reaches it. That figure is set where the task is
  started, not on the Spending tab.

An **adaptive run** is the fifth: its tank empties, it finishes what is in flight, starts
nothing new, and asks you to top it up, finish on what is done, or stop.

If you want to see where you stand before anything asks, `today` at the top of the
Spending tab and `/cost` are the two readings — `/cost` is this conversation, `today` is
the whole machine since midnight.

The machine's day is drawn in **three** places and they are **one reading of one file**:
`today` on the Spending tab, `today $3.42 of $500` on the spend place (`alt+5`), and the
green figure on the **top line of every place** — `$3.42 / $500.00`, beside the clock. All
three sum the same rows of the machine ledger, so they cannot come apart, and the top line
says the same thing whichever place you are standing on.

## What does per plan mean — the limit that asks instead of stopping

`per plan` is the only money row that **asks rather than stops**, and its value says so:
it reads `asks first above $100`, not a bare figure.

When a planned job is estimated to cost more than that figure, codeaf quotes the step
count and the price and waits for your go-ahead before any of it runs. Nothing has been
spent at the moment it asks — the question comes before the first worker says a word — so
holding it costs nothing. Answering it settles that job for good; you are not asked again
for the same one.

The estimate is grounded in what work like it has actually cost on this machine, so a job
with no priced history behind it is not held.

Set the row to `none` and it reads **`never asks`**: no plan is ever quoted and every one
starts straight away, bounded then only by the day's limit and this conversation's.

The row was called `ask before spending` when it lived on the Workspace tab, and the
setting key behind it is still `plan_consent_usd` — the panel's search matches the key as
well as the label, so typing either finds it.

## What may a task spend — $5 a task unless you set another

**An ordinary `/task` carries a dollar limit of its own: $5 unless you set another.** The Spending tab
shows it on the `per task` row — `$5 a task`, with the dim receipt `set in /crew · it also
spends against the day and this conversation`. It is set on the `/crew` panel's **cap** row
or with `/crew cap task 10`; see [The per-task limit](#the-per-task-limit).

Every priced call of an ordinary task counts against it, and a call that would pass it is not
made. A task's other bounds are **steps and time**: a deadline it may renew, a step count,
and a limit on how long it may go without progress. Its money is also counted against the day's limit and
against the limit on the conversation that started it, the two rows above it on the same
tab.

The `$` on the status line counts what the tasks are spending while they spend it, and
`/cost` splits that figure into `conversation` and `tasks`.

senior-dev's, sec's and review's run ceilings are separate from this per-task figure.
Each program's own page names the defaults and flags; its run still spends against the
conversation and day.

`/budget task 20` is not a shape this command takes; the per-task figure lives in `/crew`.
The **composer layer** can put a further figure on one errand; see the tasks page.

`per automation` beside it is the same kind of reading for a different reason: it reads
`$5 a run · each automation may name its own`, because that limit is written **on each
automation** and shown on its card — `up to 30m and $5.00 a run` unless it names others —
not in one settings row. *Automations* has the rest.

## This conversation stopped starting turns — conversation limit reached

When `per conversation` is set and this conversation has spent it, the next turn is
refused before it starts, with exactly this line:

```
conversation limit reached · $2.05 spent of $2 · /budget conversation changes it
```

The figures are yours; whole dollars are written without cents.

Four things are true of that refusal, and each is deliberate:

- **The turn in flight always finishes.** The limit stops the *next* turn. A turn with
  tool calls out is never cut in half.
- **The refused message is still yours.** Nothing was journaled, no request was sent, no
  tool ran. The box is cleared when you press enter, but `↑` brings the text back, and
  sending it again once you raise the limit runs it for the first time.
- **It reads the recorded bill, not an estimate.** The figure is the provider's own cost
  numbers, folded in per answer.
- **It counts what this conversation spent before you resumed it.** The total is rebuilt
  from every earlier sitting, so a limit reached yesterday is still reached when you open
  the conversation today.

`/budget conversation 20` raises it where you stand, `/budget conversation none` removes
it, and `/new` starts a conversation with a fresh figure. There is no way to zero a
conversation's recorded spend while keeping the conversation.

The row is `per conversation` on the **Spending** tab; it sat on **Session** as `session
ceiling` until this wave, and the panel's search still matches the key `spendRail`.

**The status line warns before it stops.** The money segment takes the warm ink once this
conversation has spent four fifths of its own limit — the figure leaves the dim and
nothing else changes. With no `per conversation` limit set there is no fraction and no
colour.

## I started a task after my dollar limit was spent — why did it still pay for a call

**A task started after this conversation's dollar limit is already spent still gets
one paid call before it ends.** `/task` is not a turn, so the refusal that stops the
next turn — `conversation limit reached · … · /budget conversation changes it` — is not asked in
front of it. The run is handed the smallest figure above nothing rather than zero,
because zero would mean no limit at all. Its first worker makes one model call, that
call puts the run over the figure, and the run ends there: its row says
`a dollar limit you set stopped it`. The call is small, but it is real money, and it
shows in `/cost`.

The dollar limit here is the smaller of `per conversation` and `--max-cost`, measured
against what this conversation has already spent. To let the task do its work, raise
`per conversation` first — `/budget conversation 20`, or `/budget conversation none`
to remove it — or relaunch with a larger `--max-cost`, then start the task again.

`codeaf do` has no such call: when today's spending limit is already spent it starts
nothing and says, for a $5 limit,
`today's spending limit of $5.00 is spent, so nothing was started; rerun with --yes-spend to spend past it`.

## Which provider answers, and what it charges

One model id is served by many providers, and they differ in two ways at once: how fast they answer, and what they charge. The published list price beside a model is the model's own figure — no provider is obliged to match it, and the fastest one often does not.

**Left alone, codeaf asks for nothing.** The **routing** row on the Models category ships as `simple`, and `simple` means the request carries no preference of codeaf's own: with no provider pinned there is no `provider` object on it at all, and OpenRouter's own default routing picks the provider. Pin a provider and that pin is the whole request — that provider, `only`, no fallbacks, and nothing else added to it. Nothing is ranked, nothing is capped, nothing is retired behind your back, and what the picker shows, what is chosen and what the record says are the same thing.

It has not always been this way: until this build the shipped row was `latency`, and codeaf asked for the fastest provider on your own turns and the cheapest on work you were not waiting on. That choosing was invisible — the one decision in a turn you could not see being made — so it is now something you turn on rather than something you turn off.

Setting **routing** yourself is how you turn it on, and it applies everywhere:

- **`latency`** asks for the fastest provider on every call, capped at **a quarter over the model's published list price**: an provider 25% dearer buys a head start you can feel, and one four times dearer buys nothing you would notice on a five-minute task. It also times every answer and demotes an provider that keeps being slow.
- **`price`** asks for the cheapest provider on every call, including your own turns.
- **`simple`** is the shipped row described above.
- **`off`** sends no preference and stops timing providers altogether.

A change here takes effect on your **next message** — the row goes straight to the layer
that sends requests, so nothing waits for a relaunch. The `provider` row under it re-reads what
`auto` means in the new word on the same frame.

Under `latency` or `price`, where a model publishes no price, no cap is sent at all rather than one guessed from something else. If the router refuses a request, codeaf first widens the provider set while keeping the cap. Only if that wider request is refused too does codeaf lift the cap rather than fail the turn. Each change has its own attempt line.

**Under `price`, one thing is not quite "speed is worth nothing".** Work you are not watching asks the router for the cheapest provider — but among the providers behind that model, codeaf will pay a little for a quicker one **while your window is open**, because you are there to read what the work lands. With no window open on this machine it will not: the cheapest provider wins outright, however slowly it writes. Nothing about this is a setting; it follows whether you are here.

**You can also name the provider yourself, under any row.** routing says what a request prefers; the **provider** row above it, and `→` on a row in the model picker, say which provider requests from your home actually go to — see "choose a provider" above. A pin is the one instruction `simple` sends.

With `routing: off` there is nothing measured, so there is no provider to choose, no sheet of them to open under a model row, and no speed guard.

## "0 endpoints … guardrail restrictions and data policy" — paid model training violation, what it means and what codeaf does

OpenRouter uses this sentence when its restrictions leave no eligible provider
for the request. A price cap, a provider pin or the list of slow providers may
have narrowed the choice first. OpenRouter may also name a separate restriction
from your account, such as `Paid model training violation (account settings)`.

codeaf can move to another provider. It remembers a named provider that your
account excludes for every model, for a day, across restarts. It can also remember
the one provider left by the price cap when the router's count and codeaf's list
agree on which one it was. A cap that only out-of-reach providers fit under is
left off. When there is nowhere left to move, the attempt lines can say
`relaxed the endpoint filter` and then `dropped the price ceiling`. Once it
drops the cap, the cap stays off that model for the rest of the session. A rescue
request or a request pinned to one provider already went through price selection
and carries no cap.

If the request still has no eligible provider, use `/model` to pick another
model. Account settings and provider pins leave codeaf's OpenRouter rule of
`data_collection: deny` in effect, so changing them does not bring such a provider back.

A direct service does not use OpenRouter's endpoint list, price cap, or data-policy
negotiation. Its single provider sends directly to the service you connected.

## Choose a provider — pinning the machine that serves your model, the lanes under a model row, and how to change the provider for a model

One model id is served by a dozen different providers, and they are not alike: on one
model measured on one afternoon they differed by **seven times** on the wait before the
first word and by **twelve times** on how fast they wrote, at roughly the same price.
Some of them will not take a tool call at all; some stop writing at 65,000 tokens; some
serve four-bit weights. Which provider answers you is often a bigger difference than which
model you picked.

codeaf calls one of those a **provider** — older builds called it a *lane*, and the
setting on disk still does — and you can see them and choose one.

**Three rows on the Models category of `/settings` sit directly under **your model**, in
that order** — **provider**, **speed guard**, **routing** — because the provider that serves
your model is part of the same decision as the model:

```
 your model    deepseek/deepseek-v4-flash
 provider      auto
 speed guard   on
 routing       simple
```

The tail on the model row is the provider **requests are actually going to**:
`pinned: cloudflare` once you have pinned one and the wire is still carrying it,
`auto (cloudflare cannot serve this model)` once that provider has refused the pairing —
your `provider` row is untouched, but nothing is asking for it any more —
`openrouter` when you have asked for no provider at all, and `auto (cloudflare now)` — a
prediction of where the next turn would land — only under `latency` or `price`, where
codeaf is the one choosing. Under the shipped `simple` row nobody here is predicting, so
there is no tail, and a session that has measured nothing shows the model id alone too.

In the model picker — `/model`, or `enter` on that **your model** row — press `→` or
`tab` on a row and the model's providers open underneath it, with the cursor already on the
provider in force (`auto` when nothing is pinned). The providers are a block under the row
and not part of the table, so they keep the `·` tail the model rows gave up:

```
 model               via         first  in/M   out/M  window  t/s
 deepseek-v4-flash   cloudflare   0.8s  $0.09  $0.18      1M   58
   auto          auto-route based on /settings
   openrouter    default routing
```

**`→` opens two answers, and `→` again opens the providers.** The key means the same thing
at both depths — show me what is inside this — and it walks the cursor in each time. The
providers live under **openrouter** because every one of them is a machine OpenRouter routes
to; naming one is a narrower answer inside that row rather than a third thing beside it.
`←` closes one level at a time, so the way out is as many presses as the way in.

```
   auto          auto-route based on /settings
   openrouter    default routing
     provider ↓  first  t/s    $/M    up  note       last 8
     cloudflare   0.8s   58   $1.3  100%  no tools   ▁▂▁▃▁▂
     coreweave    0.4s   24  $0.28   99%  tail 12s   ▁▁▇▁▂▁
     deepinfra    0.8s   27  $0.18   99%  out ≤ 65k
```

**The providers are a table**, drawn by the same engine as the model list above and read the
same way: down the page, comparing. The heading carries the unit so the cell does not —
`58` under `t/s`, `$1.3` under `$/M` — and a column no provider on the list published is not
drawn at all.

**Both headings are drawn apart from their cells** — a different colour, and italic where
the terminal can draw one — so a line of labels is never mistaken for a row whose figures
have gone missing.

**They open in alphabetical order, and `alt+s` reorders them** — the same key that orders the
model list, applied to whichever table the cursor is in. codeaf's own ranking —
fastest-feeling first — is still what `auto` and the model row's `via` read; it is the wrong
order for a list a person reads, because it moves a provider every time the ledger learns
something and the eye has to start over on each visit.

Inside the providers the cycle is `provider → first → t/s → $/M → up` and back, each column
forwards then reversed. `note` and `last 8` do not sort: a note is whichever one thing is
worth saying about a provider, so ordering by its text would rank "bad replies" against
"tail 3s" alphabetically, and the sparkline is a picture rather than a value. The two tables
keep their own orders, so sorting the providers leaves the model list where it was.

**Neither answer wears a mark.** They carried a filled and a hollow bullet for a while, meant
to say which of them chooses for you — but under the shipped routing row neither of them
does, so the mark was making a distinction the wire does not. The indent says they are not
machines and the sentence beside each says what it is.

Each provider row reads, in order: its name, the wait before the first word, how fast it
writes, what a million output tokens cost there, how much of the last five minutes it was
answering, one short note about what is wrong with it, and a sparkline of **your own** last
eight first-token waits on it (taller is slower).

**`up` stands with the figures and the note after them.** Uptime is a number and is read down
its last digit with the three numbers before it; a note is prose, and prose in the middle of
a run of figures breaks the run the eye is following. That is also the order a narrow window
gives them up in — the sparkline first, then the note — so a narrow fold keeps `100%`, which
can be compared between rows, over one row's own caveat. `←` or `tab` closes the providers
again.

`enter` on a provider **pins** it in your home: chat, `codeaf do`, `codeaf exec`, `codeaf
plan`, `codeaf run` and background work all ask for that provider and nowhere else — unless
the router says that provider cannot serve that model at all, which is the one thing that ends
a pin without you. It says so once, in the conversation
(`coreweave cannot serve this model; routing on auto for this model until you pin again`),
routes that one model on auto for the rest of the run, and leaves your row and every other
model alone. *Providers → Pinning one provider yourself* has the whole of it. `enter` on `auto` un-pins. `enter` on `openrouter` asks for no provider
at all, lets the router balance on price, and opens the fold under it (*Providers → Pinning one
provider yourself* says why). If the providers were open under a model you are
not talking to, `enter` switches to that model as well — choosing a provider under a name
means you want that name served from there.

`enter` on the **provider** row opens that same fold directly, on the model you are talking
to, with the cursor already on the provider in force — so choosing an provider is reading
the measured numbers and pressing enter, never guessing at a word. When nothing has been
measured it opens all the same, onto the only two honest answers: `auto` and `openrouter`.

From the keyboard alone: `/model @cloudflare` pins, `/model auto` un-pins.

**Under `routing: simple` — the row codeaf ships with — the `auto` row does something
else.** It reads the same sentence, and it names no provider beside it: under that row nothing on codeaf's side chooses,
so there is no provider it could honestly say the next turn will land on, and no `no
rescue` note either, because there is no rescue running under any setting of the speed
guard. The fold still opens and `enter` still pins: a pin is the one instruction that row
sends. The **provider** row in `/settings` is explained the same way, and the `auto (cloudflare
now)` tail on the **your model** row is gone with it — it was a prediction, and under
`simple` nobody here is predicting. Choose `latency` or `price` and the takeover sentence,
the named provider and the `no rescue` note all come back.

**A model nobody has measured opens onto its two answers and no providers.** `→` shows
`auto` and `openrouter`, and in the providers' place one line —
`no provider has been measured for this model yet — providers show up after its first answer`
— with no number anywhere, the same rule that leaves the speed off its row. Opening it
asks for that model's list of providers in the background.

A pinned provider is written on the model's name as `model@provider` — see *Providers → Pinning one
provider yourself*.

## What the note on a provider row means — no tools, out ≤ 65k, tail 12s, fp4

One note at most, and it is the thing that would spoil the answer soonest:

| Note | What it means |
|---|---|
| `bad replies` | enough of its answers came back unusable that codeaf would rather ask elsewhere |
| `no tools` | the provider does not honour a tool call — a fast wrong answer |
| `out ≤ 65k` | it stops writing well before other providers do, so a long answer is cut |
| `fp4` | it serves weights at a lower precision than the others |
| `tail 12s` | its worst answers start about that late — five times its own median |

A provider with none of those shows no note, and a provider whose answers nobody has judged never
shows `bad replies` — an untried provider is not a suspect.

`bad replies` counts a reply that lost its thread, one that came back as tool markup, one
that went quiet and had to be cut, and one that arrived with nothing in it. It fades over
about an hour on its own, and every usable answer the provider serves takes it further off.

## Where the numbers on a provider row come from — the sheet, and your own answers

Every figure is codeaf's own **belief** about that provider, never a raw published number.
It starts from the router's public sheet — first-token and throughput percentiles over
the last half hour, over everybody's prompts — and every answer you get moves it toward
what that provider did for **you**, from where you are, with the prompts you send.

The belief also **forgets**: with nothing new arriving, codeaf's confidence in it halves
about every ten minutes, so a provider that misbehaved once at breakfast is not held to it
all day and there is no penalty box to let anything out of. What codeaf believes about a
provider's **answers** rather than its speed forgets more slowly — about an hour — because real
requests are minutes apart and a belief that forgot faster than the evidence arrived would
never be worth anything.

Forgetting has an end, and a provider nobody has heard from in hours reaches it. Such a row
says **nothing at all about its worst answers** — no `tail 12s`, and no `no tail` either,
because that is a claim about the worst case too. The speed and throughput figures stay:
they are still the best guess there is. Ask that provider one question and the row has a tail
again, or has honestly none.

**Where the numbers come from is the same everywhere:** a public sheet of what each
provider is like, corrected by the answers your own conversations have actually had. The
row itself carries the figures; a sentence under the cursor used to repeat them in prose
and say where they came from, and it is gone — it said the row's own three numbers a second
time, under a name the row had just written, and cost the open fold a line on every move
of the cursor.

## Sorting the model list by a column — alt+s, cheapest first, biggest window, highest score

**`alt+s` walks the sort. `alt+shift+s` walks it backwards.**

**The list is always sorted, and it opens on its first column — the name, A to Z.** There is
no unsorted state, and the heading always carries an arrow saying which order you are in.

**Every column is two presses: its own direction, then reversed.** So the cycle is

```
model ↓  model ↑  via ↓  via ↑  first ↓  first ↑  in/M ↓  in/M ↑
out/M ↓  out/M ↑  window ↓  window ↑  t/s ↓  t/s ↑  elo ↓  elo ↑   → back to model ↓
```

and one key reaches every order the table has. **The first of each pair is the way that
column is asked about** — cheapest for `in/M` and `out/M`, quickest for `first`, biggest for
`window`, fastest for `t/s`, highest for `elo`, A to Z for `model` and `via`. Nobody opens a
price column to find the most expensive model, so the useful order is never two presses away.

**The sorted column wears the arrow** — `out/M ↓`, and `↑` reversed. The foot names the key
(`alt+s sort`) and not the column, because the heading is already saying which column it is.

Four things worth knowing:

- **A column this list published nothing in is skipped.** With no providers measured yet
  there is no `via`, `first` or `t/s` column, so the cycle steps over them rather than
  stopping on a press that changes nothing you can see.
- **Rows that published nothing sort to the bottom, both ways round.** A model with no
  price is not the cheapest one, and reversing the column does not make it the dearest: it
  is not in the comparison at all. That holds for the sparse columns too — `via`, `first`
  and `t/s` are blank on every model nobody has measured yet, and those rows sit together
  under the ones that carry a figure. A price needs both halves to count: a model that
  published a prompt price and no completion price draws no price, and sorts with the
  blanks.
- **Rows a column cannot tell apart come back alphabetically.** A sparse column leaves a
  whole block of them, and the name is the one order every row has — so the same press
  draws the same screen twice instead of leaving the block in whatever order the press
  before it produced.
- **With something typed, the name column is best match first.** `gpt` puts `gpt-5-classic`
  above `anthropic/claude-gpt-echo`, because that is what you asked for; the arrow then
  decides the order inside a band of equal matches. With an empty box every row matches equally and the
  column is plainly alphabetical.
- **A service heading keeps its place, and the sort happens under it.** If you have
  connected your own service the list is drawn under one dim heading per service, in the
  order those services are held, and no column reorders them — `out/M ↓` puts the cheapest
  `openrouter` model at the top of the `openrouter` rows, not your local box above them.
  With one service, which is most doors, there are no headings and the arrow means the
  whole list.
- **Pressing the key puts the cursor on the top row**, because the top row is the answer to
  the question you just asked. Opening `/model` and every other model door lands visibly on the model it holds,
  so enter with nothing typed confirms. A refresh returns there too. The sort key sorts
  whatever the filter kept, so `deep` then `alt+s` is the deepseek rows in that column's
  order.

**Inside the providers it sorts the providers** — whichever table the cursor is in. The two
keep their own orders.

This is where the filter box's `fast` and `cheap` went. They sorted the list too, and the
problem with them was never sorting — it was that a word typed into a name box is an
undiscoverable way to ask for it, and that two words were two opinions about seven columns.

## You cannot filter the picker by speed, price or capability — @cloudflare, <1s, >50t/s, $<0.3, fast, cheap

**The filter box searches model names and nothing else.** There is no way to type a
question about speed, price, tool support, precision or modality into it.

Until 2026-09-17 there was: `@cloudflare` kept the models one provider serves, `<1s` and
`<800ms` bounded how soon an answer starts, `>50t/s` put a floor under how fast it writes,
`$<0.3` capped the price per million output tokens, `fp8` and `bf16` asked for a precision,
`tools` asked for tool support, `sees` and `draws` asked about images in and out, and `fast`
and `cheap` reordered what was left. **Every one of those is now an ordinary thing to search
for.** Typing `$<0.3` looks for a model whose name carries those characters, finds none, and
the list is empty — it does not quietly answer the old question.

**What replaced it is the table.** Every fact those words asked about is a column you can
read: `first` is how soon an answer starts, `t/s` how fast it writes, `in/M` and `out/M` the
price, `window` the context, `inputs` and `outputs` the modalities — and inside a provider
fold, `$/M`, `note` and `up` per provider. A question you can see the answer to does not
need a syntax, and a syntax nobody can discover is a feature only the person who wrote it
can use.

**To sort or filter by these, use the places that do it:**

- **`codeaf models`** from a terminal prints the same catalog as text, where `grep`, `sort`
  and `awk` do anything this box ever did and more.
- **`→` on a model** lists its providers with their own figures, alphabetically, so the
  cheapest or quickest of them is one column-read away.
- **`/settings` → routing** is how you say *which* of them to prefer for every model at
  once — `price`, `latency` or `simple` — rather than hunting one model at a time.

The name search itself is unchanged: whitespace splits, every word must match, and each is
scored by the same fuzzy alignment the rest of this surface searches with — a word that
starts an id, or lands right after a `/`, outranks the same letters scattered through it.
So `ds v4` finds `deepseek/deepseek-v4-flash` and `claude 4.5` finds
`anthropic/claude-sonnet-4.5`.

## Why did it say via cloudflare — the provider named beside your model

Beside your model on the line above the message box, `via <name>` is the provider that
actually answered, and it is a fact rather than a decision: it is the name that came back
on the answer. While an answer is being written it names the provider writing it, as soon
as that provider has named itself — so the first answer of a conversation carries it too.
It goes quiet only when nothing is being written and no answer has come back in the last
ten minutes.

**It is drawn whoever served, the vendor's own providers included.** `glm-5.3-flash · via
z-ai` identifies the machine that served the answer. The model now keeps its full
address, including the organization prefix, on both home and conversation seams;
the serving machine is a separate fact. Until
2026-09-09 the rider was hidden in exactly that case, and what it produced was a name
that came and went as the router moved between a vendor's own providers and everybody
else's — which reads as codeaf having lost track of who is answering. The `served` row on
`/status` and the phone sheet still leaves it out, because the line above it there is the
model's whole routing address.

**The rate is not on that rider.** How fast the stream is producing is a claim about now
and stands at the right edge of the status row instead, as `38 tok/s`, while the answer
is being thought or written.

**While a turn is running the right edge says what the connection is doing.** The phase
outranks the older readings, so that spot reads `first word · 3.1s → parasail at 4.4s` or
`paced · retry in 6s` until something starts arriving, and then the rate alone. The
ranking is by tense: the phase is what this request is doing, `via <name>` is who
answered, and a sighting's own rate is what some answer did in the last ten minutes —
which is why no such rate is ever drawn as though it were now.

## What "rescued" means on the status line, and "slow · trying …" and "refused"

Those two only appear together, and only when the **speed guard** is on.

When an answer takes much longer to start than that provider normally takes, codeaf asks
the next-best provider the same question, and you read whichever one replies first.

The moment the second request goes out, the status line says so and says **why**:

```
  stalled 9s · switching to coreweave
```

The stall comes first because it is the reason — the switch on its own is the same
sentence with the cause taken out of it. After that the line goes back to the ordinary
phases for the new request (`first word`, then `thinking` or `writing`). Where nothing on
the wire is reporting, the wording `slow · trying coreweave…` is drawn instead —
either way this is the only place the program calls anything slow, and it says it while
something is already being done about it.

**A provider that REFUSED is not a provider that was slow, and the line says so.** When the
router answers that the provider codeaf asked for is not one that serves this model —
`No allowed providers are available for the selected model. … but your request's
provider.only preference permits only: coreweave` — the same spot reads
`refused · trying nextbit…`. That provider is then finished for this model: it is not asked
again, and it leaves the set codeaf chooses from for thirty minutes. If the
provider the answer moved to refuses as well, the promise is withdrawn rather than left on
the screen, and the row reads `nextbit refused`. If the second provider fails for any other
reason, or the turn is stopped while it is out, the promise comes off too and the row goes
back to naming the provider that answered last.

If the second provider wins, the line reads `via coreweave · rescued` for that answer once the
request has finished, and goes back to normal on the next one.

Whichever way it lands, the loser is cancelled and what it told codeaf about that provider
is kept, so a rescue is also a free measurement.

## Speed guard — what it costs and when to turn it off

**speed guard** is a row on the Models category of the settings panel, directly under
**provider** and two rows under your model, and it is **on**.

It hedges **at most one extra call** per answer and stays under **a tenth** of what the
session spends. It does nothing under `routing: price` — nobody is buying seconds there —
and nothing while an answer is already flowing normally.

**Under the shipped `routing` row it buys no measurement.** `simple` sends what you asked
for and nothing else, so the one-token measurement in the next section is not bought at
all — nothing on codeaf's side is choosing a provider for it to inform. Set **routing** to
`latency` or `price` and it is bought again.

Turn it off if you are paying for every token and never mind waiting. With it off, the
`auto` row in the model picker says `no rescue`, so you can see the promise it is making
— and the measurement described in the next section stops being bought as well. The two
are one row because they are one promise: codeaf may spend a little extra to keep an
answer moving.

## Does codeaf send anything while I am typing — the one-token measurement it sends before you press enter

While you are typing, and before you press enter, codeaf sends **one token** to each of
the two providers your next message would most likely go to, and times how long the first
word took to come back. It does that for two reasons: the router's own published figures
are a half-hour average over everybody's prompts, and this is a measurement of **your**
path to that provider taken seconds ago — and the connection is left warm, so the real
answer's first word is not also paying for a handshake.

**What it costs.** About **two hundredths of a cent** per turn: ten tokens in and one
token out, twice.

**How often.** At most one pair every **twenty seconds** per model, however fast you
type — so a long message buys one, not one per keystroke. **None at all under the shipped
`routing` row**: `simple` buys no measurements, because nothing on codeaf's side is
choosing a provider for them to inform. Also none when the **speed
guard** is off, when `routing` is `off`, when the provider row says `openrouter`, when the
pool is already backing off a rate limit, when codeaf is still recovering a dropped
connection, or when **nobody is waiting on that model** — a task working on its own and
an errand buy none, because the measurement exists to shorten a wait somebody is sitting
through.

**Nothing ever waits for it.** It is sent and forgotten; a message you send a moment
later does not wait on it, and a probe that fails teaches nothing and changes nothing.

**It is not in `/cost`.** It is a real request to a real provider and your provider bills
you for it, and codeaf's own figures do not include it. The next section says why, what
it adds up to, and where to see it.

## Spend that /cost does not show — why the typing measurement is missing from the figures, and how to stop codeaf sending requests you did not ask for

There is exactly one request codeaf makes that its own money figures do not count: the
**one-token measurement** it sends while you are typing, to warm the connection and time
the provider your next message is heading for. Your provider bills you for it. `/cost`,
the status line, the spend place (`alt+5`) and the total at the end of `codeaf do` all
leave it out, and so do the call-log rows and `codeaf-census`.

**Why it is missing.** Those figures are all counts of the **call log**, and the
measurement deliberately writes no row there — it skips the shaping, the retries and the
record on purpose, so that what it times is one clean request to one named provider and
not a retry of one. And it hangs up **at the first word**, so the token count a provider
sends at the end of a reply never arrives: there is no measured figure to add up, only
the fixed shape of the request.

**What it comes to.** Ten tokens in and one token out, twice — about **two hundredths of
a cent** a pair, at most one pair every twenty seconds per model, and only while somebody
is actually sitting there waiting. An unbroken hour of typing is a few cents. It cannot
run in the background, and a task working on its own buys none.

**How to see it anyway.** Every measurement it buys is appended to
`~/.codeaf/v3/lanes.log`, one line of JSON each, with the ones bought this way marked as
probes. That file is the record of what was sent.

**How to make it zero.** It is already zero on a home where nobody has touched
**routing**: the shipped row is `simple` and it buys none of these. If you have set
`latency` or `price` and want it back to zero: Settings → Models → **speed guard**,
off. The same row governs asking a second provider when an answer is slow to start, so
turning it off stops both. `routing simple`, `routing off`, and a provider row set to
`openrouter`, also stop it.

## The provider row in settings — auto, pinned, pinned but borrowable, openrouter

Settings → Models has two rows under **routing**:

```
 your model     deepseek-v4-flash
 provider       auto
 speed guard    on
```

`enter` on **provider** walks it through four answers:

| Value | What it does |
|---|---|
| `auto` | the router routes, and codeaf takes over choosing the provider if its answers start coming back refused or unusable — handing it back once it has been well for a while |
| `pinned: cloudflare` | every request goes to that provider and nowhere else, until the router says that provider cannot serve this model — then this model routes on auto for the rest of the run and codeaf says so once |
| `pinned: cloudflare, borrow when slow` | it goes there, but a slow answer may still be rescued elsewhere |
| `openrouter` | no provider is asked for; the router balances on price, and codeaf never takes over |

The pinned rungs are missing until codeaf has measured something — there is no honest
provider to name yet, so the walk is `auto` ↔ `openrouter`.

The **your model** row says which provider is answering it beside the model id — `pinned:
cloudflare` once the choice is yours, and `auto (cloudflare now)` while it is codeaf's,
which under the shipped `simple` row it never is.
`provider` and `routing` are different questions: routing is what every request **prefers**
(fastest, cheapest, or nothing at all), and provider is which provider requests from your home
actually land on. Under `simple` routing — the shipped row — the borrow rung is moot: the pin goes out
strictly — that one provider, `only`, fallbacks off, nothing else on the request — because
simple runs no choosing of its own for a slow answer to borrow. The `switch to auto?`
question a slow pinned provider raises still has somewhere to send you — it asks whether to
let go of the pin for that one answer, and asking is all it ever does. The `auto` row of
the table above is the other rung that reads differently there: under `simple` nothing
takes over, so the `auto` row names no provider beside its sentence and the **your model**
row drops its `auto (cloudflare now)` tail rather than name a provider nobody chose.

## Why does the same conversation suddenly cost more? Keeping the prompt cache warm

Every request in a conversation re-sends the whole conversation. What keeps that from costing a fortune is the **prompt cache**: the provider that answered you a moment ago still has those tokens, and re-reading them costs a fraction of sending them fresh. The catch is that the cache sits on **one provider**. An provider that has never seen your conversation charges full price for all of it — measured on a real run, the same 94,000-token context cost **4.7 times more** on a cold provider than on the warm one, and that alone is where a quarter of the requests in that run ate half its money.

**This is something codeaf does under `routing: latency` and `routing: price`, and not under the shipped `simple` row.** Under `simple` the request carries no preference of codeaf's own at all, and asking for last time's provider is a preference — so keeping the cache warm is the router's business there, as the rest of the choosing is. The row is one word away if you want it: `/settings` → Models → **routing**.

Under those two rows, codeaf remembers which provider answered your last request and **asks for that same provider first on the next one**. It is a preference, not a demand: if that provider is busy or gone, the request still goes through somewhere else rather than failing. Nothing extra is sent and nothing is probed to work this out — it is the name that came back on the last answer.

It moves off that provider when the provider stops earning it:

- **The request failed there** — an error, a refusal, or a reply that went quiet or turned to garbage halfway through. The next request is routed afresh.
- **It charged too much.** The same quarter-over-list price cap described above rides on every one of these requests, and an provider that billed above it loses its place. A warm cache is never worth any price.

A successful answer with no reported cache hit keeps its place. The prefix may have changed, the old cache may have expired, or the provider may have omitted its cache accounting. That answer can warm the next request; switching immediately would make it cold again. The slow-response monitor still applies.

The same stable identity also travels in OpenRouter's session header so a successful cold request can establish continuity before the first reported cache hit. A changed opening after compaction keeps that identity.

**Answering a question does not cost the cache.** What sits in front of every message — the instructions, the folders you attached, the rules you keep with `/always`, the newest few decisions — is re-sent unchanged on every request, and one changed byte in it re-prices the whole conversation at full price. Answering a question used to change it, so every `allow once` on a tool bought that re-send on the very next message. It does not any more: the decision is written to the record on disk, the model reads the answer in the result that comes back to it, and the copy in front of the conversation is brought up to date only when something else there moves anyway — a folder attached, a rule kept.

Each of your conversations keeps its own provider, and so does each worker on a task, because each of them is sending a different transcript. Background work is kept warm the same way: its first request asks by whatever the row asks for, and after that it comes back to whichever one answered. `routing` at `simple` — the shipped row — or at `off` sends none of it.

## A model that cannot stop thinking — what turning thinking off does on it, and why some models think at "max" by default

Some models cannot have their thinking pass switched off at all; the model list says so
for each one (GLM 5.3, Gemini 3.7 Flash and Grok 4.6 were among them on 2026-08-28).
Asking such a model to think less does not fail and is not ignored: codeaf sends the
lowest thinking level the model offers instead of a switch-off it would refuse. That
matters more than it sounds. Sent nothing at all, one of these models runs at its own
published default — for GLM 5.3 that default is "max" — and can spend ten thousand tokens
thinking before it writes a word, which is how a headless run once came back with an empty
plan. At its lowest level the same model answered the same question in twenty seconds with
a hundred tokens of thinking.

The reply room is sized to match: thinking tokens count against the same ceiling as the
answer, so the ceiling is grown by the share the chosen level takes (roughly a fifth at
low, half at medium, four fifths at high), and the wait for the reply is sized from that
same ceiling. If a model's list does not say how much it thinks, the first time an answer
comes back empty with the whole ceiling spent, codeaf remembers that model thinks
regardless and leaves room from then on; it never remembers it on a guess.

## Do generated images and videos keep their costs in the call log?

Yes. Each media request writes a start and an end record. Image costs supplied
only in the response headers still appear on the end record, alongside any
reported token counts. A price explicitly supplied in JSON keeps its value.
A completed video
poll records the job's reported cost; downloading its finished file writes its
own pair without counting that same job cost twice. Unreported costs remain
absent.

## Where are the logs of what codeaf sent the model — the model-call log, and reading it with `codeaf logs`

Every call codeaf makes to a model writes a line to one file, always, with nothing to
switch on first. It lives at `~/.codeaf/logs/calls.jsonl` — beside the rest of what codeaf
keeps, and under `CODEAF_PROFILE_DIR` when you have moved that. Read it with:

```
codeaf logs                 the last 40 calls, newest last
codeaf logs --tail 200      more of them
codeaf logs --follow        keep printing calls as they happen
codeaf logs --path          print the file and nothing else
```

One line per call, and it reads like this:

```
21:12:53  compile  z-ai/glm-5.3-flash  auto→coreweave  low  max 10240  → 200  12.7s  first token 0.4s  deadline 8.0s  stop  1204 in  466 out  1024 cached  $0.0003  acted hedge  drift  2 arms  hedged  waste $0.0012
21:12:41  compile  z-ai/glm-5.3-flash  deepinfra  low  max 10240  → 400  0.2s  Reasoning is mandatory for this endpoint  learned reasoning_mandatory
21:13:04  leaf  #build  z-ai/glm-5.3  novita  high  max 65536  deadline 30.0s  ⋯ in flight 3m12s
21:14:06  leaf  #build  z-ai/glm-5.3  novita  high  max 65536  → 200  1m2s  acted hedge  rate collapsed  no rescue: budget
```

What one line holds: when the call went out, what it was for (`turn`, `leaf`, `task`,
`compile`, `ground`, `brief`, `contract`, `gate`, `reflex`, `satisfied`, and the errands codeaf runs
for itself — `distill`, `narrate`, `title`, `consolidate`, `reflect`, `sentinel`, `quorum`,
`morning-brief`, `craft-repair`, `craft-params`), which model was asked, **which endpoint
was asked for and which one actually answered**, the thinking level and the **ceiling that
really travelled** — which is larger than the one asked for, because the thinking pass is
given room in front of the answer — how many messages and tools the request carried, the
status it came back with, how long it took and **how long the first token took**, the
deadline the wait was being held against, how it finished, **what it spent in tokens and
what it cost**, anything that was **done about a silence**, and anything the refusal taught
codeaf about that model.

**`auto→coreweave` is the router overriding a choice** — the endpoint asked for on the
left, the one that answered on the right. When they are the same you see one name, and a
call to something that is not a router shows none. **`acted hedge · drift · 2 arms ·
hedged · waste $0.0012`** is a call that went quiet, had a second request fired at another
endpoint to rescue it, names the controller's reason, and says what the arm that lost cost.
That reason can be `first token late`, `drift`, `long think`, `ceiling`, `no heartbeat`, or
`rate collapsed`. **`acted hedge · rate collapsed · no rescue: budget`** means the visible
answer had slowed to a crawl and the controller called for a hedge, but the spending limit
kept the second request off the wire. The other refusal words are `no alt` when no untried
machine remained and `no room` when the arm limit had already been reached. Almost every
line has none of that, because almost nothing has to be done or refused.

**`pinned high` after the thinking level is a level that did not travel** — the seat's class
value asked for it and something else decided this one call. The word on the left is what the
request really carried; the pinned word is what was overridden. A line with no pinned word is
a line where the level asked for is the level sent, which is almost all of them. See *Why is
my crew thinking at low*.

## How many tokens did one call use — the N in and N out figures on a log line

Two figures, and the line says which is which:

```
1204 in  466 out (312 thinking)  1024 cached  $0.0003
```

**`in` is the prompt** — everything the request carried to the model, which is also the only
place a run's context size is written down. **`out` is the completion** — what the model
wrote back. `(312 thinking)` sits beside `out` when the endpoint said how much of what it
wrote went to the thinking pass rather than to the answer; most endpoints do not say, and
then there is no bracket. `1024 cached` is the share of `in` the provider billed at the
cached rate.

Each figure is left off when the provider did not report it, so a reply that came back with
no usage block at all shows neither a token figure nor a cost — a zero there would be a
measurement nobody made. There is no single unlabelled `tok` figure any more: it carried the
completion count only, and a number that does not say which half it is cannot be checked
against a bill or against a context window.

## Find one call in the log — filtering `codeaf logs` by run, call, tag, model or node

The filters are exact matches and they combine, so each one you add narrows further:

```
codeaf logs --tag turn            only the chat's own turns
codeaf logs --model z-ai/glm-5.3  only calls that asked for that model
codeaf logs --node build          only calls belonging to that piece of work
codeaf logs --call 4f2a91c7       one call — both its rows, out and back
codeaf logs --run r-7f3a          one run's calls
codeaf logs --tail 200 --follow --tag leaf    they work with everything else
```

`--call` takes the eight-character call id and is the one filter that shows you **both** rows
of an attempt: the row written when the request went out — marked `sent` — and the row
written when it came back. Everywhere else the reader shows the answer only, because a
start whose end has arrived says nothing the end does not say better, and it is only a
call with no answer yet that reads `⋯ in flight`.

**When a filter finds nothing, the reader says which kind of nothing it is.** A search that
came back empty and a question the log cannot answer yet are different answers, and being
given the first when the truth is the second costs an afternoon:

```
no row in this log carries a run id yet     nothing on this machine is stamped with a run
no calls for run r-7f3a                     rows do carry runs, and none of them is that one
no call 4f2a91c7 in this log                that call id is not in the file
```

**`--run` is honest about today.** The run id is not written onto the rows yet — that is
the debug-record foundation, still being built — so on every machine right now `--run`
prints `no row in this log carries a run id yet` rather than pretending every call belongs
to the run you named. It starts working the day the writer starts writing it, with no
change to the command. **`--node` is equally empty on a headless run's rows** — the node a
call belongs to is not stamped on them yet either, and that lands with the headless
attribution change, so `--node build` today matches only the chat's own work. A tag, a
model or a node that matched nothing gets no sentence: an empty listing already says a
search came back empty, and only an id you pasted is something you believed was there.

## Show me the raw rows, and open one call's body

```
codeaf logs --json                 the matching rows exactly as they are on disk
codeaf logs --json --tag leaf      and only the leaf calls
codeaf logs --body 4f2a91c7        what that call sent and what came back
```

`--json` is a passthrough, not a rendering. It prints the file's own lines, one per line,
unchanged, and **without the path header in front of them**, because the reason to ask for
it is that another program — `jq`, a script, a spreadsheet — is reading what comes out. The
filters apply first, so `--json --tag leaf` is exactly the leaf rows and nothing else.

## Open one logged call’s body — the raw request and reply

`--body` takes a call id and prints the request and reply that were recorded for it,
looking first in the run trace (`~/.codeaf/logs/trace/<run>/calls/<id>.json`) and then in
the kept-failure folder (`~/.codeaf/logs/failures/<id>.json`). **Neither is written yet.**
The switch that fills the trace and the always-on keeping of a failed call are both still
being built, so today `--body` almost always prints:

```
no body recorded for 4f2a91c7
```

That is the truthful answer and not a fault. Until those land, the way to get the exact
bytes is `CODEAF_CALL_LOG_BODIES=1`, described below, which puts them on the log line
itself.

## Read call log lines — in flight, missing numbers, and file rotation

**A call still running shows as `⋯ in flight`.** That is the reason a line is written when
a call goes *out* as well as when it comes back: a planning call four minutes into a
65,536-token ceiling used to look exactly like a machine doing nothing.

**A line leaves a number out when nothing measured it.** A row short of `cost_s`,
`wait_s`, `waste_usd` or `cost` is an honest line and not a broken one: `cost_s` is
what a rescue would have cost and there is none to price on a call with nowhere else
to go, and `wait_s` is how much longer the wait was expected to run, which a belief
nobody has measured cannot say. A figure that was never measured is missing rather
than invented, and the row says nothing about it.

Rows written before 2026-09-09 may carry a sentence in their `note` instead —
`cost_s was +Inf and is not on this row.` The wait controller used to price "nowhere
to act to" as infinity, which JSON cannot write, so the figure came off the row and
the sentence explained it. It no longer produces one, and a row that is short of a
figure now simply says nothing.

**The headless waiting line reads the same record.** When `codeaf do` has nothing new to
say it prints `still waiting: … · last call <model> <n> ago`, and that `last call` is the
newest answer this process has heard — the call log's own memory, kept even with the file
switched off — not the moment the work was booked. A worker ten minutes into its work says
`last call … 1s ago`, because that is what is true.

The file rotates at 32 MB and keeps one predecessor, `calls.1.jsonl`. With
`CODEAF_CALL_LOG_BODIES=1` the live file is allowed 256 MB instead — a body-bearing
line is tens of kilobytes and the ordinary cap would turn over after a few dozen
calls. `codeaf doctor` names the file and its size. Set `CODEAF_CALL_LOG=off` to
write nothing at all, or `CODEAF_CALL_LOG=/some/path.jsonl` to put it somewhere
you can watch.

## A log row says "let go of because you chose another model" — what that row is, did my call fail, was I charged for it

**Nothing failed, and the row is there on purpose.** It is written when you name
another model while a request is out that had given you nothing back — see *Can I
switch models while it is replying* above. codeaf let that request go and asked the
model you chose instead, and the row is the record of the one it let go of:

```
let go of because you chose another model
```

- **It is not a failure and nothing is broken.** Your own word is what ended that
  request. The reply you eventually read is on the model you picked.
- **It is written down because it cost something.** codeaf had already reached a
  machine and may have been charged for getting there, and a long step that is later
  read back should show where every second and every cent went — a request that
  simply vanished from the log would make the arithmetic on that step wrong.
- **It does not say your turn stopped.** Rows that mean *codeaf itself ended the
  turn* carry a door (`person stopped`, `taken over`); this one carries none,
  because the turn carried on. Anything reading the log to ask "did this turn end"
  will not count it.
- **You will see one per pick**, so picking twice inside one wait writes two rows and
  each names the request it ended.

## What does the total at the end of codeaf do include — the last line, and why the printed cost should match the call log

A headless run prints one last line, under the answer and any files or lines it learned:

```
16s · 1 node · $0.0074
```

That is `<elapsed> · <n> node(s) · $<amount>` — how long it took, how many nodes ran, and
what it cost. `--json` carries the same money in `spend`, with the two halves beside it:
`spend_work` is what this run's own nodes cost, `spend_overhead` what it cost to decide
what those nodes should be. They always add up to `spend`.

On the default run road, the door makes no separate planning calls: structuring and
checks belong to the run's nodes. Its whole bill is `spend_work`, with zero
`spend_overhead`. `tokens.in` and `tokens.out` are the input and output totals from all
those calls, including calls in a run that stopped short; `tokens.cached` is the share
of `in` the provider served from its prompt cache.

**The amount is every model call the run made.** The default run road settles the
workers' reports after they stop, including structuring and checks. With
`CODEAF_TASK_BELT=off`, the other road also includes request compilation, planning
and the delivery gate, read from the run's own usage ledger. Neither guesses at the
bill from a day's total.

**So it equals the call log's end rows to the cent.** Add up the `$` on the rows in `codeaf
logs` that came back — the end rows, never the `⋯ in flight` starts, which have no cost
yet — and you get the printed figure. When the two disagree, the receipt is the one that is
wrong: a total under its own ledger is worse than no total at all.

That agreement is newer than the line. The plan model's reading of the request — the pass
the log tags `ground` — used to run outside the ledger and its row was dropped, so a run
printed `$0.0041` against `$0.0076` in its own call log. It is billed with the rest of the
planning now.

## What did you send the model — the prompts are not in the log unless you ask for them

The model-call log records the **shape** of every request and never its contents. It says
how many messages went, how many tools were offered, which knobs were set and what came
back — and nothing of what you wrote, what your files say, or what the model answered.
That is deliberate: a debugging record that quietly accumulated your prompts would be a
liability rather than a tool.

When you genuinely need the exact bytes — a request the endpoint refused for a reason
nothing else explains, a reply that came back malformed — run one session with:

```
CODEAF_CALL_LOG_BODIES=1 codeaf
```

Every line then also carries `request_body` and `response_body`, whole and unedited: your
prompts, your attached file contents, the model's whole reply. Turn it on for the run you
are debugging and off again afterwards, and treat the file as you would the conversation
itself. The live file is allowed 256 MB with this pin on (32 MB without it), so a long
session keeps the bodies you asked for rather than rotating them away after a few dozen
calls.

That pin is also the old spelling of one switch — `CODEAF_DEBUG=1`, `--debug`, or `/debug`
in a conversation — which keeps the **debug record** of a run in a folder of its own.
The bodies live there now (each model call under `calls/`, each tool call and each
choice on `events.jsonl`), so this file can stay small enough to grep and a long run
cannot rotate away the failure you came for. The pin still also writes the bodies onto
the log for one release, so a shell history that uses the old word still gets them. The
debug-record page says where the folder is and what is in it.

**Why did that call fail?** The line says. A `→ 400` carries the endpoint's own first
sentence; a line with no status at all is a request that never reached an endpoint; a line
marked `empty at the ceiling` is the thinking pass having spent the whole reply room
before the answer began, which is the one failure a larger ceiling actually fixes. Failed
attempts get their own lines, so a call that was rate limited four times before it landed
is five lines rather than one slow one.

If an empty-at-the-ceiling response triggers the adapter's one retry, both paid
attempts count toward session spend and the applicable task, day and seat budgets.
The first charge remains counted even if the retry fails or is cancelled. The final
answer keeps its own context size; the earlier attempt does not make that context
look larger. A billing owner that already records every provider response still
records each one only once.

## Why did a provider error keep the same endpoint?

A provider can accept a request and later end its reply with
`finish_reason=error`. codeaf treats that as a failed request, including when
the provider sends no separate error message. It releases the automatic cache
preference, records the failure, and leaves recovery to the existing bounded
retry policy. That failed generation does not teach a successful provider
speed. Any usage the provider reports is still counted.

This does not guarantee a different endpoint: your routing settings, available
providers and recovery budget still apply. A valid tool call or a normal
reasoning response keeps its existing handling.

## Does losing my connection change provider ratings?

No. The connection wait pauses provider-switch timers. Once the endpoint is
reachable, those timers restart, and that call is excluded from learned provider
speed because the local outage was not time spent generating an answer.

## Why a small model gets a shorter page and fewer tools — the lean profile

On a model with a small context window, codeaf sends a smaller set of
instructions and a smaller tool list. Nobody is asked to choose: the
`prompt profile` row is `auto` out of the box and works it out. Lean applies in
exactly three cases, and nothing else:

- the model's context window is under 32,000 tokens — the figure the catalog or
  the endpoint reports, which is what a local runner like llama.cpp, ollama or
  LM Studio tells codeaf about the model it has loaded; or
- the `prompt profile` row under `models` in `/settings` says `lean`; or
- you put `CODEAF_PROMPT_PROFILE=lean` in front of the command, which pins it
  for that one launch and holds the row read-only while it is set.

Lean changes four things:

- `# Interrupts and steering` comes off the page. What it explains, each
  interrupting message now says in its own first words.
- Seven verbs wait one call away instead of riding in front of every request:
  `propose_task`, `tasks`, `watch`, `track`, `commit`, `recall` and
  `read_document`. They are all still here — `load_capability` fetches a group
  and the schemas arrive on the next request, in the same turn.
- `ask` is put straight in the tool list rather than waiting to be fetched, so
  a model that makes one call per message can still put a question to you.
- Your memories still ride: the `<memory>` block is in front of every
  request, bounded the same as on any window. What is missing is the
  `remember` and `forget` verbs, so the model cannot keep or forget a line
  itself — it tells you to use `/remember` or the Memory tab, which work as
  always, and noticing still runs after a turn you typed. The record of what
  was said is untouched, and still searchable.

The project's own instructions still ride, cut at 2KiB instead of 8KiB, and
only the first file found of `AGENTS.md` and `CLAUDE.md`. The reply says the
file was cut and where the rest is.

Why: everything in front of a request is re-sent on every round of every turn.
On a 128,000-token window that is a few percent; on a 16,000-token one it is
most of the room the model has to think in.

## Is an open-weight or local model given the lean profile? Does deepseek or glm get a shorter page?

Only if its context window is under 32,000 tokens, or you chose `lean` yourself
on the `prompt profile` row or pinned it for the launch. Nothing about a model's
licence, its vendor, its name or which crew seat it sits in makes a session
lean.

So an open-weight model with a large window is NOT lean. `glm-5.3-flash` and
`glm-5.3` are served with 128,000 tokens of room, so they get the full
page, the full tool list and the memory verbs, exactly like any other
128,000-token model — including when they are the model the crew picked
for the `worker` seat, and including when you then choose that same model in
chat. Open weights are a licence, not a size.

A model you run yourself usually is small, and it is recognised by the window it
reports, not by its name: llama.cpp, ollama and LM Studio all tell codeaf the
window the loaded model was given.

The `prompt profile` row and `CODEAF_PROMPT_PROFILE` both overrule the window,
in the same three words. The next section says which wins.

## The prompt profile setting — choosing lean or full yourself

`/settings`, under `models`, has a row called `prompt profile`. It takes three
words:

- **`auto`** is the default and the shipped behaviour: the window decides, lean
  under 32,000 tokens and full at or above it.
- **`lean`** sends the shorter page and the shorter tool list whatever the model
  reports.
- **`full`** sends everything whatever the model reports.

**Changes to this setting land the next time codeaf starts.** The launch preference
stays fixed. With `auto`, selecting a model below 32,000 tokens changes the prompt
and default tool list together before the next request; selecting a larger model
restores the full profile. An answer already in flight keeps its original shape.
Explicit `lean` and `full` choices override that automatic switching.

Capabilities you explicitly loaded and connected service tools remain available
across a switch. Consequently, a conversation with many loaded tools can still be
too large for the smaller model. A profile change does not summarize history.

The lean profile is still too large for some 4k–8k models. Automatic selection is
not a promise that every model can fit the prefix or use tools; the final request
guard still checks the assembled request.

**`CODEAF_PROMPT_PROFILE` still pins it for one launch, over the row.** Put
`CODEAF_PROMPT_PROFILE=lean` or `CODEAF_PROMPT_PROFILE=full` in front of the
command and that launch uses it; the settings row goes read-only for as long as
the variable is set and says which variable owns it, exactly as every other
pinned row does. `CODEAF_PROMPT_PROFILE=auto` puts the window back in charge for
that launch. Any other value is not a pin at all: your row stands and, if it is
`auto`, the window decides as usual.

**When to touch it.** Almost never — the window is right almost every time. The
case it is there for is an endpoint that reports a window its loaded model does
not really have, which is where `lean` is you telling codeaf the truth. `full`
is the other direction: a small window you would rather spend on the whole tool
list than on the conversation.

## Does the daily budget apply to chat and team tasks?

The daily budget blocks a new chat call when today's recorded spending reaches
the limit. Task crews and their helpers use the same recorded-spend check
before their next call. Knowledge compilation, task summaries, names, captions,
memory updates and automation checks use this gate too. Task crews also check
the next call's estimated cost. Other conversations' completed usage receipts are read on each
check, and completed spending resets at the local date boundary. When a recorded
charge reaches the daily limit, new calls are refused. Calls waiting for their
first reply token are cancelled; calls already replying finish and record their
full usage. Reasoning and tool-call fragments count as reply tokens. Remaining
owned work stops after those replies settle. While capped work is moving,
recorded charges and changes to the saved daily limit are checked at 100 ms
intervals. Lowering the daily limit below today's recorded spending closes
admission and applies the same first-token rule within one interval, without
waiting for another charge. Idle conversations do no
background budget checking. Starting a model call, tool, background command,
task, crew or program run checks again, so a charge recorded while idle still
stops new work without waiting for another charge.
The chat and work report the limit; raise it with `/budget day 30`, then submit
again. Only recorded spending closes the cap; usage on an open stream and
pending receipts do not count until recorded. A stream can continue spending
past the limit unnoticed while no ledger write crosses it. Spending is assigned
to the date recorded, including receipts arriving after midnight.
Detached summaries follow the same first-token rule. Running adaptive workers follow their owner's raised
daily limit. A sampled job refusal is checked again against the current cap.
Known-free auxiliary calls can continue despite another conversation's daily spend.
Partial usage is kept; a cancelled call without usage has unknown cost.
Use `/budget` to change the limit. Per-conversation and per-task limits still
apply separately. The default profile and home errands follow the saved
or environment daily limit too; `/budget day` changes apply on the next check.
The refusal says `daily limit reached · $1 spent of $1 · /budget day changes it`
with your actual figures. A task stopped by this limit keeps that same refusal in its
report and ending card, ahead of any `nothing to land` explanation.
Knowledge builds retain progress and resume
automatically after a limit increase or the local day changes; a skipped task
summary keeps its last reading. `--yes-spend` (or
`CODEAF_PREAUTHORIZE_SPEND=1`) lifts the daily gate for work started with that
spending permission.
Task checks use the same selected daily limit and spending permission as the work
they check.


## Why does a crew with no worker show the daily limit?

An adaptive crew checks recorded daily spending when its run finishes. Its chat
records the daily-limit notice once even if its planner finishes without starting
a worker. Raise the limit with `/budget day 30`, then send a new message after the
old work finishes stopping.

## How far can spending exceed the daily cap while replies finish?

At a recorded daily-cap crossing, calls waiting for their first reply token are
cancelled. Calls already replying finish, including reasoning and tool-call
fragments, and record their real usage. No further paid call is admitted.

Spending can exceed the cap by the remaining cost of calls already replying
at the crossing. There is no fixed dollar bound without per-call provider limits;
cutting a reply cannot undo its bill. The chat keeps completed replies and tool
results, then shows the daily-limit notice. Raise the cap and send another message
after the old work finishes stopping.
This is not an atomic reservation across processes.


## Can I resume while a spending receipt is pending?

Yes, if recorded spending is still below the cap. A stopped call whose price is
available only through a pending receipt has not added that price to `/cost`
or today's spending. With no earlier charges the live status row keeps `$0.00`.
The partial answer stays visible; Stop work says
`everything running here was stopped, the reply with it`. There is no special
pending-receipt warning or daily-limit notice during that window. A new explicit
submission can start without raising the cap.

When the receipt is recorded, a crossing cancels waiting calls, lets replies finish,
and names the limit.
For $0.25 recorded against $0.24 it says
`daily limit reached · $0.25 spent of $0.24 · /budget day changes it`.
Raise the limit, then submit again. Receipt recovery has a 70-second ceiling
from queueing, including retries and request time. A receipt that cannot be
recovered leaves an unknown price; this ceiling does not guarantee a known bill.

## Is the desktop day cap the same limit as /budget?

Yes. Settings → Spending, Welcome, `/budget day` and task helpers share the
profile's saved daily limit. An older desktop cap is adopted once, retaining
the tighter positive saved limit. After that, an old desktop value cannot undo
an explicit change. A temporary raise changes the effective limit until the
next local midnight; Settings keeps showing the base limit. A configured
`CODEAF_DAILY_BUDGET` override still wins and the desktop refuses an ineffective
write rather than claiming it changed the limit.

A changed daily limit reaches the next guarded task or helper call, including
restored task crews. A limit or spending ledger that cannot be opened or read stops
potentially paid admission instead of being read as zero. Legacy malformed rows
are still skipped and reported as coverage gaps; their dates are not guessed.
These totals do not prove a complete bill. Repair the named
record or explicitly set a valid limit, then retry. Per-task and per-role limits
remain separate. Native media has no shared dispatch reservation. A monthly cap is not available yet. Provider charges already in
flight can exceed a limit. If startup could not establish the limit, repair it
and reopen the app before automations can start.

## Why is my conversation blocked

A conversation cannot start another turn after it reaches its conversation budget or this computer's daily spending limit. Both limits apply. Raise the limit named in the refusal with `/budget day 30` or `/budget conversation 30`, then send your message again. Changing one does not reset recorded spending or lift the other. The conversation limit lets a running turn finish; a recorded daily-limit crossing cancels calls waiting for their first token and lets replies finish before stopping owned work. A turn with no call, tool or owned work in flight checks its own limit before work starts. An earlier spending record does not stop that conversation. A refused message shows the daily-limit explanation without starting a provider call.

## Which budget takes precedence — daily or per conversation, and why my budget command doesn't work while the conversation is still blocked

**Both limits apply; neither overrides the other.** New chat turns stop when
either limit is reached. The daily limit counts all of today's spending on this
machine — every conversation, task, helper and knowledge compilation. The
conversation limit counts that conversation's recorded spending, including
earlier days.

- With `/budget 10` and `/budget conversation 2`, a conversation that reaches
  $2 cannot start another turn, even if today's total is still below $10.
- With `/budget 10` and `/budget conversation 20`, the conversation cannot start
  another turn once today's total reaches $10, even if this conversation is
  below $20.

Raise the limit named in the error above the recorded spend, then send your
message again: `/budget day 30` for the daily limit, or `/budget conversation 30`
for the conversation limit. Bare `/budget 30` is the daily form and never changes
the conversation limit. The refused text is not left in the box — `↑` walks back
through what you sent, `/budget` lines included, to bring it back. When both
limits are reached the error names the daily one first; raising it shows the
conversation one, so raise both. Changing or removing one does not bypass the
other. These amounts set total limits, not additional credit, and do not reset
recorded spending.

A chat turn already in flight may finish above either limit; the limit blocks
the next turn rather than interrupting the current one.

## A model that can't use tools — what retry "removed tools" meant, "can't use tools, so it answers without them", "sent without tools"

Some models take no tool calls at all. When the model catalog says so (the model's
published parameters do not include tools), codeaf leaves every tool off the request from
the start and says so once per model, the first time:

```
microsoft/phi-4 can't use tools, so it answers without them — it cannot read, search or change files
```

The conversation still works as a chat: the model answers from what it knows and from what
you paste in. It cannot open files, run commands or look anything up, and it will say so
if you ask it to. It is also given a **short chat page** as its instructions instead of
codeaf's working page — about 2,000 characters rather than 20,000 or more, because the
working page is almost all about tools — with your memories in front of it as on any
other page, and no verbs to keep or forget one (`/remember` and the Memory tab still work). Your
project's instruction files (AGENTS.md, CLAUDE.md) are not sent to it. The request-size
check counts only what is really sent. Pick a model that takes tools (`/model`) when you
need it to work in your files: the next message goes out with the working page and every
tool back, including any group you had loaded. A lean or full setting you chose still
applies to every model that can use tools.

A model the catalog does not know is still sent its tools and its working page. If no
provider serving it accepts them, the retry line says so — it used to read
`Retry 1/1: removed tools`, which did not say why. If that retry is answered, codeaf sends
the model no tools for the next 30 minutes, so the refusal is not paid on every message,
and the one-time line above follows; a retry that also failed teaches nothing:

```
Retry 1/1: sent without tools, which no provider serving this model accepts — it cannot read, search or change files on this answer
```

## Switching back to a model without tools after a file read — earlier calls and results

When you switch to a model that cannot use tools after another model used one,
the earlier call and its result are carried as readable conversation text. The
model can discuss that result, but it cannot make a new tool call itself.
Switching back to a tool-capable model restores the original tool-call history
on its request.

## Task models in the app — Auto or one model for every task, pinned roles, allowed models by provider

The app's **Settings → Models → Task models** page is the same crew `/crew` shows, in other
words: the **worker**, **planner** and **checker** are the three seats, a role set to a model
is a pin, and the allowed models are the same rule.

- **The default** runs the worker, planner and checker all on your workspace default model,
  the one new chats start on (Settings → Models → New chats and crews), and follows it when
  you change it. The page shows it as **One model for every task** with that model. A profile
  that already pinned a role, ticked allowed models or chose a one model before stays on Auto.
- **Auto per role** is your choice, never the default: it picks each role per task from the
  models you allow, inside the per-task and daily caps, and the option shows the price range
  of the models it may pick. A pinned role always runs its pin.
- **One model for every task** runs the worker, planner and checker all on the one model
  you choose, on the provider you choose, and picks nothing. Your pins and allowed models
  are kept, unchanged, for when you switch back. A one model that cannot be reached when a
  task starts stops the task with the fix; it is never replaced by another model. This is a
  saved setting read when each task starts — not the `--one-model` launch flag, which makes
  every call ride the model you are talking to for that one session.
- **Changes reach tasks that start afterwards.** A running task keeps the models it started
  with.
- **Allowed models are listed by provider**, each with that provider's own price per million
  tokens in and out, or no price when it published none — such a model can still be ticked
  and pinned, and Auto does not pick it. A provider without a key is listed with no models;
  one whose key was refused or whose credit ran out keeps its models and their ticks.
- **The caps** on that page are the same per-task and per-day caps as Settings → Spending.
- Unticking a pinned model keeps the pin; the role says it is pinned to a model that is not
  allowed, and is picked by Auto until you allow it again or unpin it.


## One conversation's budget

An individual conversation limit measures its lifetime spend, including earlier turns restored
from its journal; it is separate from the daily budget and a task's cap. In the desktop app,
Agent → Set Budget changes that agent's limit, or explicitly sets no limit. The saved choice
survives closing and reopening the agent. Work already running is not cut short; the next turn
checks the updated limit. A raise for today lasts until the next local midnight.

The Agent panel shows a recorded or observed individual cap, never the current global default
as a guess. If an older conversation has no saved individual limit and is not open, its cap
can remain unknown until its engine answers. Changing the default is a separate Settings action.

In desktop chat options, resetting a chat's budget clears its amount, any
explicit Unlimited choice, and temporary raises. The open chat returns to the
limit it inherited when it opened. When opened again it inherits the default
then in effect.

## Desktop engine methods for crew model rules and the crew daily cap

Crew pins and unpins use `settings.models.set`; task caps use `settings.set`.
`settings.crew.get/set` reads or changes the persistent allowed-model rule and
crew daily cap, including open models, price rules and incremental +model/-model
forms. The crew daily cap is separate from the machine spending limit and member
conversation budgets. Crew settings are machine-local; a client using `--host`
must change those on that machine.
## Where are the logs

The model-call log is `~/.codeaf/logs/calls.jsonl`, under `CODEAF_PROFILE_DIR` if
you moved the profile. Run `codeaf logs` to read recent calls, `codeaf logs --follow`
to follow them, or `codeaf logs --path` to print the exact path. Each call records
its model, timing, token use and cost. Background process output is separate: open
`/processes` in the conversation and choose a process to read its log.


## Automatic model selection is unavailable under one-model — explicit choice versus launch policy

A conversation launched with `--one-model`, including a factory worker using that
launch constraint, always uses Fixed policy. Its model menu disables Automatic
model selection and explains the lock. A request to enable Automatic during a
factory stage records a notice and leaves the stage running; it does not turn a
settings refusal into a failed step. Selecting another permitted model still works.

The execution snapshot reports effective `mode` separately from the explicit
`chosen` preference and `locked_reason`. An inherited choice has no `chosen` value.
The temporary launch constraint is not saved as a new personal Fixed preference.
An explicit Fixed preference remains saved; an explicit Automatic preference can
apply again when the conversation is reopened without the launch constraint.
## A provider redirects a request to another address

codeaf follows a provider redirect only within the original scheme, hostname and
effective port. A subdomain, a different port or a change between HTTP and HTTPS
is another origin. That request is stopped, rather than sent with or without your
key, and says `provider redirect to <host> refused; check the configured service address`.
Check `/settings` → Providers for the intended API address. The notice names only
the host and port; it does not print URL credentials or query values.

This applies to chat, streamed replies, custom OpenAI-compatible tool loops,
media, model lists, connection probes, credits and provider lane reads. A custom
HTTP transport retains its own timeouts and can impose stricter redirects, but
cannot allow a request outside the original origin. Same-origin redirects work;
a chain ends after ten requests rather than waiting forever.

## Do my crew settings follow me to my other computer?

Shared settings wait for hosted relay storage approval (Settings → Devices → relay storage). A self-hosted relay with `--store` needs no request.

After pairing, crew seat model pins, allowed-model choices, the crew daily cap,
per-task cap and free-route choice follow synced preferences within a few seconds,
even with no chat open. Both computers need to be running codeaf and able to reach
the relay. An unpaired computer keeps these choices to itself.

Each pin's provider route and providers you turned off stay on each computer.
Choose those separately there. A seat model pin still needs an available provider
and its credentials on the receiving computer; pairing does not install a provider.
The **share teams** switch does not change which crew choices follow preferences.
Desktop app crews are separate.

## Windows spending history updates while the file is open

On Windows 10 version 1709 or newer with NTFS, saved spending history can be
replaced while a reader or the spending writer holds it open. Readers finish
with their earlier view; later charges go to the current history without losing
earlier charges. Older Windows versions and filesystems that do not support
this keep Windows' native replacement limits. A persistent file error is still
reported.

## Are queued spending records saved when I close a conversation?

Closing a conversation waits for spending records already queued to its ledger,
including the last call. Other conversations can keep writing to that ledger.
The first write may need to scan older records, so a large spending history can
make closing slower.

Closing waits at most two seconds for the spending ledger, so a stalled ledger can
add up to two seconds to each close. Pending rows can still be written if the process stays open and
the mount recovers. Rows already saved to the pending journal recover on the next start. If both journal and ledger writes fail before exit, those rows can be lost. Reaching
the limit writes one line to the log with the ledger path and the number of rows
pending, and those rows count as records not written down until they are written.
No warning appears on screen.

## Why a tiny crew cost has four decimal places

A known positive crew cost below one cent keeps four decimal places, such as
`$0.0003`. An amount below the shared display floor reads `<$0.0001`. Unknown
or zero costs add no figure to the crew line.

## Spending reports, daily rollups and changes to the usage ledger

`spend.report` reports spending by stored local day, model and subject. Both
range ends are required, covering at most 366 days. Reports refuse more than
8,192 groups or an estimated 4 MiB of cells rather than dropping groups.
Unpriced calls and missing receipts remain visible as gaps.

Each cell sums its lines in ledger order. Money totals, including subtotals for
lines with and without a run, sum cells in report order: day, model, kind,
subject, root, session, agent and Library activity. The scan and rollup use this same order,
including for ordinary decimal costs.

A date-only report can reuse daily totals in memory. The first read builds them;
later reads add complete appended lines, including receipts for earlier days.
A last line without a newline waits until it is complete. No rollup file is
written. Restarting codeaf rebuilds the totals on the next report.

Replacing, rotating or shortening the ledger rebuilds the totals. Changes to
the already-read prefix's first or last 4,096 bytes also trigger a rebuild;
rewrites confined to the middle of that prefix are not detected.

Reports with additional filters, partial days, a changed time zone, disagreement
between a stored day and its instant use a full scan.
Exceeding the rollup's total storage budget or encountering invalid
figures also uses the scan, preserving each range's existing limits and refusals.
The retained rollup is limited to one ledger, 8,192 groups and an estimated
4 MiB of cells; it grows with distinct daily groups, not call count.

## Usage totals after a crash or forced exit

codeaf saves each complete priced usage row in a pending journal before handing
it to the background ledger writer. On the next start, missing charges are
replayed once with their original amount, day and ownership. Already booked
charges are not added again. A successful journal write survives a process
crash, including forced termination immediately after recording usage. Journal
sync runs in background batches every 100 ms or 64 rows, whichever comes first.
On power loss, up to the last 100 ms batch can be lost, as before. Clean close
drains and syncs before compacting. These guarantees require successful disk
operations; they cannot recover facts that an older build never saved.

The sidecar is `usage.jsonl.pending-v1.jsonl`, beside `usage.jsonl` in your
profile's `v3` directory. Startup and clean close compact booked rows out of it.
Keep this file with the ledger when recovering a profile. If disk writes fail,
chat continues with its in-memory counters while accounting retries; an unsaved
row cannot survive process exit.

Model-only calls also keep a local receipt record until sealing succeeds. An
older build can lose that receipt detail when it rewrites the call log. The
pending usage journal remains the source for exact money recovery; downgrading
can lose model-call receipt detail, never money already saved by this journal.

## When the selected model is unavailable

When a provider reports that the selected model is unavailable on its route,
the desktop can show that result for the model and provider it observed.
A send during that brief hold keeps your draft. Wait for the suggested retry
time or deliberately pick a model you can use. A general connection error
does not identify which model is unavailable.
