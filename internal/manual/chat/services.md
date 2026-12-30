# Providers and services — the places models come from

Older builds called these **services** (or connections, or model services); this page and
the surfaces it describes now say **provider**. The word `codeaf services` in a shell is
something else again: long-running background processes, covered by their own page.

## Add a key — connect a provider, add an api key, use a different provider

An api key for another provider, or another model provider, is added here. Open `/connect` or
`/connections`. The `providers` group includes every built-in provider from setup,
including **Custom OpenAI-compatible API**.
Connected providers appear first, followed by the remaining options and any saved custom instances. Once
a custom provider is connected, a `+ add a provider` row. Codex says `browser`; it signs
in a ChatGPT plan instead of asking for an API key. OpenRouter offers the same browser/key
screen as setup: `enter connects in browser`, or paste an existing key. Ollama needs no key.
The other named vendors ask for theirs.
Pick a row and answer its fields. A successful listed provider says
`deepseek-direct is connected · 6 models`; one without a list says only
`deepseek-direct is connected`. A provider with more than one billing door names the one it
bound: `z-ai-direct is connected · coding plan · 3 models` or
`z-ai-direct is connected · pay-as-you-go · 10 models`. The Connections category in `/settings`
then shows the provider, door, safe spelling of its key, region and order.

The default provider remains first. With two or more providers, `/model` groups models by
provider in that order; with only the default provider, the picker remains ungrouped.

## Add OpenRouter after Ollama — add another provider from the model menu

Open `/model` and choose `+ add a provider`. Its flat list shows every built-in
provider from initial setup, with `connected` or `not connected` beside each. Local servers
found on this machine appear separately. An unconnected row starts its connection;
a connected row says `enter manages` and opens `/connect` focused on that provider.
The custom API option says `connected · add another` when a custom connection exists;
it always adds another address, while `/connect` manages saved custom instances.

To add OpenRouter while using Ollama, select **OpenRouter**, then press Enter to sign in
in your browser or paste an existing key and press Enter to save it. `esc close`
returns to the provider menu; during browser sign-in, Esc cancels the attempt first.
This does not repeat onboarding or replace your draft. Ollama stays connected, and
`/model` combines both providers' available models. Adding a provider does not change a
current model that is still available.

## Using codeaf with only a direct provider — no OpenRouter key at all

Yes. When the conversation is on a model from a connected provider, that provider can carry
the turn without an OpenRouter key. Pressing `enter` sends the message; the setup screen
does not open, and codeaf does not show
`no model provider is connected · enter on your message chooses a provider, or use /connect`.
Ollama counts as connected without a key because its local provider explicitly needs none.

The small background calls follow the same road — naming a session, titling a task, the
reflex and the judges — which normally use the models on the reflex and small-work rows. If one of those
models belongs to the default provider and that provider has no key, the call instead uses
the conversation's model on the connected provider. Tools, tasks and child agents launched
from that turn inherit the same rule, so none of them makes an OpenRouter request. If the
default provider does have a key, those calls keep using their configured models as usual.

## What model do I get after connecting a provider — why did my model change

A successful connection from `/connect`, or a reconnect from the Connections category in
`/settings`, moves this conversation onto that provider in the same moment. A plan door's
first documented model wins. Otherwise codeaf uses the vendor's preferred model when the
provider listed it or published no list, then the first model the provider listed. With no
preferred or listed model there is no move and no extra sentence.

For example, the connection line
`z-ai-direct is connected · coding plan · 3 models` is followed by
`this conversation was on ~deepseek/deepseek-v4-flash-latest · it is now on z-ai-direct/glm-5.4`.
The status line and `/model` show the new model at once. The previous model is named so
opening `/model` and choosing it once takes you back; `/model` is also how to go somewhere
else. If a turn is answering, the connection lands immediately but the model move waits
until that answer ends, so the model does not change under a sentence already streaming.

When the key is a variable, the receipt adds, for example,
`the engine process reads $DEEPSEEK_API_KEY from its own environment`. The daemon keeps
the environment it started with. If it started before that variable existed, run
`codeaf engine --stop --workspace <dir>` and launch codeaf again so the new engine reads
the variable.

`--no-host` has the same immediate result inside its one process. Under `--host` or
`--at`, connecting a provider is absent because the profile behind the conversation is
not the local profile the panel could write.

## Use my own DeepSeek key — connecting DeepSeek, GLM, Kimi, Qwen, MiniMax or OpenCode Go directly

Open `/connect` and choose the vendor in the `providers` group. DeepSeek, MiniMax and
OpenCode Go open `your key` directly. Z.ai, Moonshot and Alibaba Qwen first open
`your region` as a choice with `International` under the cursor and `China` below it;
a region is never typed. Up and down, or `ctrl+p` and `ctrl+n`, move the cursor. A
letter jumps to a region whose name starts with it, enter takes the row under the
cursor and opens `your key`, and esc returns to the provider row with nothing saved.
The same choice opens when reconnecting one of these providers from its Providers row
in `/settings`. Z.ai is the direct provider for GLM, Moonshot is the direct provider
for Kimi and OpenCode Go is the subscription for the models OpenCode tests. MiniMax,
Ollama and **Custom OpenAI-compatible API** are single-door providers. MiniMax makes
no plan claim because its plan and metered traffic currently have no wire-level
difference codeaf can use to prove which balance answered.

## OpenCode Go — connecting the subscription, its key and its models

OpenCode Go is a monthly subscription from OpenCode for open coding models. Open
`/connect`, choose **OpenCode Go** in the `providers` group, paste the API key from
`opencode.ai/auth` and press Enter. The key variable is `OPENCODE_API_KEY`, and a key
that starts with `oc_sk_` is accepted without another question. No region is asked.

Before it saves anything codeaf asks OpenCode's usage meter whether a Go subscription
covers the key. A key from a workspace without one is refused in OpenCode's own words
(`OpenCode Go subscription required`) rather than saved, because its calls would bill
the workspace balance. codeaf saves the connection as a plan, lists the models the
subscription serves and moves the conversation onto `glm-5.3` when the plan lists it. A successful line
says `opencode-go is connected` with the number of models the plan listed, and
models read `opencode-go/glm-5.3`. Chat completions carry a stable session identity
because the service requires one before it reads the key.

From a shell, `codeaf connect opencode-go` asks for the same key. If Extra Usage is
enabled on the Go page in the OpenCode Console, requests past the plan limits can
draw from your Console credits.

A provider name cannot be confused with the author part of a model already on the default
provider. When `deepseek` is already an author there, codeaf connects the direct provider
under `deepseek-direct` in that same attempt. The region and key are not asked for twice,
and its models read `deepseek-direct/<model id>`.

## Why is my provider called z-ai-direct — I connected Z.ai, the name changed

A provider may not be written with a name the default provider already uses for a model
author. codeaf appends `-direct` and finishes the connection in the same attempt, so the
region and key are not asked for twice. The connect line tells you the name it used, for
example `z-ai-direct is connected · coding plan · 3 models`, and those models read
`z-ai-direct/<model id>`. DeepSeek follows the same rule: it becomes `deepseek-direct`,
and its models read `deepseek-direct/<model id>`.

## Connect a provider — what is asked for, and what codeaf checks before it saves anything

Open `/connect` and choose a row in `providers`. DeepSeek and OpenCode Go ask for
`your key`. Z.ai, Moonshot and Alibaba Qwen ask `your region` with one row per region:
`International` is first and starts under the cursor, then `China`. Up and down, or `ctrl+p` and
`ctrl+n`, move the cursor; a letter jumps to a region whose name starts with it;
enter takes the row under the cursor and then opens `your key`; esc backs out with
nothing saved. The region is a choice and cannot be typed. Ollama asks for nothing.
**Custom OpenAI-compatible API** asks for `your base url` and `name`, then asks for `your key`
only if the model-list address answers 401 or 403. A key may also be the name of an
environment variable, such as `$DEEPSEEK_API_KEY`.

A key with the wrong shape is stopped before any call:
`that is not the shape of a deepseek key — they start with sk-`. A refusal carries the
provider's own answer, cut at 120 characters on a word boundary:
`deepseek refused that key — Authentication Fails, Your api key is invalid`. No answer is
different: `deepseek did not answer · nothing was saved`.

When a connection is proved by its model list, the list is read in full up to 16 MiB,
including providers whose rows carry extra metadata. A larger list, unreadable JSON,
or an interrupted response does not save that connection; previously saved keys and
providers stay as they were.

codeaf checks each billing door in order with a one-token completion and binds the first
one that answers. A no-plan or payment answer on one door moves the connection check to
the next; a bad-key answer stops immediately in the vendor's words. A missing answer also
moves to the next door. If no door answers, codeaf saves nothing. Key-prefix hints may
change which door is tried first, but never skip a door.

A spent plan window proves that plan door works: codeaf binds it, stops before the
pay-as-you-go door, and says `plan paused`. It does not make a paid probe or change the
saved billing door. When the vendor supplies a reset time, the connected line carries
the same sentence used during a turn, for example
`plan paused · resets at 18:30 UTC · /connect can switch to pay-as-you-go`.

The bound door is saved and every later request uses it. codeaf does not silently probe
or change billing doors while a turn runs. Only an explicit reconnect rechecks them:
re-enter the provider from its Providers row in `/settings`, or press `ctrl+r` there to
reuse the saved details. Disconnecting and reconnecting the provider through `/connect`
does the same check. Where a door has no fixed catalog, its model listing is believed
after the one-token check succeeds.

A payment refusal proves a key authenticated. For an unchanged one-door provider, the
provider is connected and stored as before. For a multi-door provider, codeaf tries the
remaining doors; if every one refuses for plan or payment reasons, it stores nothing and
says, for example,
`z-ai accepted the key but the account cannot pay — Insufficient balance or no resource package. Please recharge.`
A payment refusal on OpenRouter also asks for its balance again, subject to the
30-second quiet period after the last completed read. If OpenRouter
says it can afford a smaller positive output cap, codeaf retries that request
once with that cap. The final refusal keeps the vendor's whole sentence.
A plain `429` with no recognised payment or plan code still means the provider is busy and
is waited out. Every saved key lives in the profile `config.json`, owner-readable only.

## Z.ai Coding Plan models and the GLM-5.4 default

The Z.ai Coding Plan model list contains `glm-5.4`, `glm-5.3-flash`, and
`glm-5.3`. New connections start conversations on `glm-5.4`. The International
connection uses api.z.ai and the China connection uses open.bigmodel.cn.
Pay-as-you-go uses the model list returned by its own endpoint.

On the Coding Plan, automatic planner, worker and checker seats use `glm-5.4`
when they route through Z.ai and that model is available and allowed. The
small-work and reflex tiers default to `glm-5.3-flash` when the active model
uses the Coding Plan. This covers calls such as titles, triage and the reflex.
Role pins, explicitly configured tiers and one-model choices still apply.
Compaction summaries also use Flash by default on the same plan connection.

## Plan paused — what happens when my plan runs out, reset times, and pay-as-you-go overflow

When a plan reaches a documented usage window, the turn is paced and the account is not
described as unable to pay. The live line says `plan paused`; when the vendor supplies a
reset time it also says, for example,
`resets at 18:30 UTC · /connect can switch to pay-as-you-go`. An account that cannot pay
remains terminal; a spent plan window is not the same thing.

Each connected plan provider has a Providers setting named `when the plan is paused`.
It defaults to `wait`, which never sends the turn to a metered door. Choose
`use pay-as-you-go` only when you want that provider to spend through its metered door.
During overflow the status line names it, for example
`writing · 4s · pay-as-you-go 61 t/s`. The setting is per provider.

## Is codeaf supported by Zhipu for the coding plan

Zhipu lists the tools its plan covers. codeaf is not currently listed; a request has been
drafted but has not been sent. codeaf identifies itself as codeaf and does not pretend to
be another supported client.

## What a provider without a model list can and cannot do

A common reason for “why can't it make pictures any more?” is that the conversation now
uses a provider without a model list. The answer depends on that provider's empty catalog,
not on the picture tool itself.

A provider whose model-list check proves absent says `deepseek is connected`
with no count. Its picker group contains one dim row:
`lists no models · type a model id`. Type a model id to use one; codeaf does not invent a catalog.

The vendored list fact is only the expectation from the documentation survey. A provider that was expected to have no list
but answers the check gets the listed behaviour immediately: its model count, picker group and provider-scoped cache all use
the ids it returned, with no reconnect.

An empty catalog also means codeaf cannot know which picture-making, speech or video
models that provider offers. Those tools are off the belt for that provider—absent rather
than present and broken. Text models can still be named and used. A direct provider has
one host, so there is nothing to choose between; that is not a fault.

## Remove a key — disconnect a provider, delete a key, stop using a provider

Open `/connect` and press `enter` on a connected row. The row first says
`enter again to disconnect`; press `enter` a second time to confirm. When no turn is using it, codeaf removes its saved key and says
`deepseek is disconnected · its models are gone from the picker`.

A provider answering the current turn cannot be cut:
`deepseek is answering right now · try again in a moment`. If this conversation used the removed provider, codeaf either says
the disconnected sentence first and then says
`this conversation was on deepseek-direct/deepseek-v4-pro · it is now on ~deepseek/deepseek-v4-flash-latest`, or, when nothing can replace it,
`this conversation was on deepseek-direct/deepseek-v4-pro and nothing else here can take it · connect a provider or pick a model`.
The replacement is for this run only; it leaves the saved model and profile model
settings unchanged. Later turns use the replacement the sentence names while it is
listed, and the configured model returns when it is available again.
Choosing the replacement yourself saves it, even if it is already running.

OpenRouter uses the same two-Enter confirmation. A saved profile key is cleared from the
profile and the running session; its models disappear, while Ollama and other connected
providers remain usable. A shell credential cannot be removed by the menu: it names the
shell variable and asks you to unset it and restart. A provider answering the current
turn must finish before it can be disconnected.

## Model names carry the provider they came from

The default provider's model ids remain unchanged and unqualified. A model from another
provider is written `<provider>/<model id>`, such as
`deepseek-direct/deepseek-v4-pro`. That first segment is how the conversation remembers
where the model can be reached. With two or more connected providers, `/model` shows a dim
heading for each provider, default first, in the order shown in the Connections category. A
custom provider's heading is the name you gave it.

The status line uses the same spelling: an unqualified default-provider id, and
`<provider>/<model id>` for every other provider. For example, it shows
`ollama/llama3.2` with its provider prefix because two providers may publish the
same model name. `via <host>` belongs only to a default-provider model with router
hosts. A direct-provider row and status line draw no `via` at all and open no host
sheet; that provider has one road, not a choice of hosts.

## Why does my plan show no cost instead of unbilled or could not be priced?

Phase 1 records no cost for a direct provider. Its calls therefore add nothing to the
spend page and show no invented `$0.00`. This does not mean the vendor charged nothing;
consult that account for its bill and limits.

When a direct stream ends before its usage block arrives, codeaf asks for no OpenRouter
receipt and writes no ledger row for that unmeasured call. `/cost` stays silent about it
rather than saying a subscription call was charged but could not be priced. Direct calls
whose usage block does arrive still record their model call and token counts without an
invented price.

A direct provider has one host, so there is no host picker and nothing to
choose between. That is not a fault. Price caps, privacy negotiation and provider routing
belong to the default routed provider and are not applied to a direct call.

## A local runner — Ollama latest models, LM Studio, vLLM, llama.cpp

Choose **Ollama** in `/connect` to use its usual local OpenAI-compatible address;
Ollama asks for no key. For LM Studio, vLLM, llama.cpp, or an Ollama address that is not
the usual one, choose **Custom OpenAI-compatible API**, then enter its base URL and any key that server
requires.

The connection check asks the local runner for its model list first. When it answers,
its models appear under the provider's heading in `/model`. When the **Ollama**
connection reports `name:latest`, codeaf lists, offers and saves it by its bare
name as `ollama/name`. Pick it in **Models** in `/settings`, or pin it with
`/crew pin worker ollama/name`; the `/crew` panel's own list offers no Ollama model.
If you can't select an Ollama model on a tier row, check its tag. Tags such
as `:7b` and `:q4_K_M` keep their suffix. Tier rows reserve that suffix for a
thinking level, so those tagged models still cannot be pinned there. A **Custom
OpenAI-compatible API** connection keeps the ids its server reports.

A custom address that fails the model-list check remains editable with the
error shown. A local provider uses a single host.

## My local model keeps timing out — Ollama gives up after 2 minutes. How do I make codeaf wait longer? (slow local model timeout and patience)

Ollama and llama.cpp can spend minutes reading a long prompt before the first token.

Set **patience** (`response.patience`) in **Models** in `/settings`. The default
`auto` uses 1x for hosted endpoints and 10x for local endpoints. A number from
1 to 100 (`10`, `10x`, or `2.5`) uses the same multiplier and rescue policy
everywhere. Set `1` to get the old behaviour exactly. Try
`CODEAF_RESPONSE_PATIENCE=30 codeaf` for 30x everywhere.

These are the hosted defaults.

- 2 minutes for reply headers, or 20 minutes on a local endpoint.
- After headers, 10 seconds with no answer byte on a conversation turn, or
  90 seconds for the first token with keepalives.
- 45 seconds between pieces of a reply. Keepalives can extend either silence
  wait to 2 minutes 30 seconds.
- 5 minutes for a reply below about 6 tokens per second. A reply that keeps
  pace can run up to 20 minutes.
- 2 minutes 30 seconds for a non-streamed reply once the server has answered once.
- 2 minutes for one compaction summary request.
- 90 seconds for a watched conversation turn to give up on an unreachable model (4 minutes 30 for an unattended or headless run).
- 10 seconds before a slow hosted call can send a second request.

Local addresses include `localhost`, `127.0.0.0/8`, `::1`,
`10.0.0.0/8`, `172.16.0.0/12`, `192.168.0.0/16`, `100.64.0.0/10` (Tailscale),
IPv6 unique-local or link-local addresses, names ending in `.local`, `.lan` or
`.internal` (including `host.docker.internal`), and names without a dot like
`gpu-box`. The Ollama row counts as local wherever it runs. codeaf reads the
address text without DNS.

Under `auto`, codeaf only sends a second request while the first is in flight
if the local gateway has advertised multiple providers for the model. Without
them it never cuts a silent request to ask the same machine again; a first token
minutes after the headers is waited on for up to 15 minutes on a conversation
turn. If a request fails, the turn can move to another model. A cut can say
`nothing came back from the model in 15m0s`,
`the model stopped mid-reply and went quiet for 7m30s`, or
`the model did not answer in time` if the connection never answered.

## Custom OpenAI-compatible API — a proxy, a gateway, or your own endpoint

The **Custom OpenAI-compatible API** row in `/connect` accepts an OpenAI-compatible base URL and key.
Use it for a proxy, gateway, self-hosted endpoint, or vendor not already named. codeaf
checks the address before saving anything, then asks `name`. A key is requested only
when the model-list endpoint answers 401 or 403; an unsuccessful address check stays
editable and reports the error. The name
box opens on the host's own spelling: `localhost` for a local runner, `127-0-0-1` for
the loopback address, the host for anything else. Clearing the box takes that default
again. A name cannot carry `/` or a space, and a refused name reopens the box with the
reason: the slash is what separates provider from model in a model id, and a space
would travel into every id the provider qualifies. A name another provider or a
default-provider model author already uses is not asked twice about: codeaf takes an
available spelling (`localhost-direct`, then numbered ones) and the connect line names
what it used.

That name is the provider everywhere. It is the row's name in `/connect` and on the
Connections category, the heading its models sit under in `/model`, and the first segment of
every model id it serves, so a model on a provider named `homelab` reads
`homelab/glm-5.3` and `/model homelab/glm-5.3` moves onto it. A refusal or a success
names the provider by the name it was given; neither switches back to `custom`.

Several custom providers coexist, each under the name you gave it, each with its own
key, its own rows and its own picker group. On /connect the **Custom OpenAI-compatible API** row
becomes that first provider's edit door once one is connected and a `+ add a
provider` row connects a new one; with none connected yet, **Custom OpenAI-compatible API** is the
door onto the first.

On the Connections category in `/settings` each custom provider is a row of its own. `enter`
opens its available actions. Custom providers offer refresh, rename, change key,
and disconnect; rename reopens the address and name with their saved values. An
empty key box keeps the saved key. A changed name is a rename: every model id already picked under the old
name is re-spelled with the new one, the conversation's own pick first (a turn still
answering is waited out), and with it the stored ones: reasoning levels, the
worker, checker and planner pins, role pins, the fallback chain and the capability slots. A rename changes a label and nothing
else; it carries saved and temporary selections separately, keeping a temporary
replacement unsaved. A deferred rename stays with its conversation; a later
explicit model or main/fallback choice supersedes it. `ctrl+r` on the row
reconnects with the saved details. The `+ add a provider` row checks the address and asks for a name,
requesting a key only when the server requires authentication, so the tab never sends you to `/connect` to add one.
The `active provider` row reads
`answering on localhost · enter moves it to homelab` and enter does that, wrapping past
the last provider back to the first; which one is active is read from the model the
conversation is on, so there is nothing else to store. The row is absent while no
custom provider is connected, and when the next one has no model list yet the move
says so instead: `no model list for homelab yet · reconnect it (ctrl+r on its row) or
type a model id in /model`.

In Phase 1 a **Custom OpenAI-compatible API** provider must provide the compatible chat path. codeaf
tries `GET <base>/models` first; the models from an answered list fill its picker group.
A new custom address must answer its model-list check before it can be saved. An
answered empty list leaves the picker asking you to type a model id. Direct calls record no cost in Phase 1 and have one host.
