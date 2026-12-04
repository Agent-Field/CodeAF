# Phone wire v1

## Personal transport

Pair using the existing scoped phone link and verify the executor card against
the pairing identity. This protocol uses the same machine carrier on the Go
relay and the hosted Worker. Derive the rendezvous name with
[relay.NameFor](../internal/relay/name.go) using the card's 32-byte box public
key. Dial the machine with the live class. Treat an absent registration as
unavailable and retain the existing sealed slot fallback.

A dial carries up to 128 sequential reads. For each read the executor writes
a fresh 24-byte challenge.
The phone then writes a four-byte big-endian length and a body of at most
4,096 bytes. The body is the 36 ASCII bytes of the phone device ID followed by
a v1 slot box sealed with the phone's box private key and executor card
public key. The slot's name is `phone.live.request.<hex challenge>`. Use
lowercase hex, set `client` and `executor` to their device IDs, and set `at`
and `ver` to zero. The slot payload is the JSON object
`{"method":"phone.capabilities","params":{}}`.

The executor returns the same length framing (max 65,536 bytes) around a
slot box named `phone.live.reply.<hex challenge>`, with the same IDs and
a JSON payload containing boolean `watch`, boolean `type`, and either
`result` or a string `error`. Reuse the stream for further reads. It closes if the first exchange takes
more than 10 seconds or subsequent exchanges take over 25 seconds. Verify the
challenge, the reply label, and both IDs before accepting the result.
Unauthenticated requests get a closed stream. All writes use the signed
queue and its existing `outcomes.<writer>` slots.

## Personal methods

| Method | Params | Result |
| --- | --- | --- |
| `phone.capabilities` | Empty object | `v`, `reads`, `queue_writes` |
| `agents.list` | Optional `limit` | `agents`, `more` |
| `agents.entries` | Chat `id`, optional `before` entry ID and `limit` | Appwire entry page |
| `asks.list`, `tasks.list`, `inbox.list` | Chat `id` | Appwire rows for that chat |
| `spend.today` | Empty object | Appwire daily executor spend |
| `phone.events` | Chat `id`, optional `cursor` and `limit` | `events`, `cursor`, `more` |

Limits default to 40 and have a maximum of 40. Event rows carry a `kind`
and are invalidations. An empty cursor starts at the current tail. Read the
returned cursor on reconnect and refresh the chat on `cursor_reset`. The
executor retains at most 256 recent events in memory. Each executor maintains
its own cursor and checks the holder at read time.

Live errors include `bad_call`, `method_denied`, `watch_denied`,
`not_holder`, `grant_unavailable`, `directory_unavailable`, `unavailable`,
`response_too_large`, `cursor_reset`, and `failed`. The executor intersects
Watch and Type with the signed read and write grants. Set these local switches
with `codeaf devices permit <phone>` on the executor. A queue write refused
by the local Type switch settles as `refused/type_denied`. Watch off stops
new snapshot publication. Previously published encrypted snapshots can remain
readable until their relay expiry.

## Needs you and changes

Personal methods are `phone.needs` and `phone.changes`. Org users with a
current Org session use `GET /v1/phone/needs` and `GET /v1/phone/changes`.
Methods use `cursor` and `limit` (20 by default, 20 max) as JSON fields
for Personal and query fields for Org. A reply contains `v`, `server_time`,
`counts` (waiting, later, done), `rows`, `events`, `cursor`, and optional
`next`. Use `next` with the same method to exhaust pages before saving
`cursor` for the changes method. With an empty cursor, changes establishes a
baseline. Open Needs you first for the visible decision rows.

Each row has an `id` scoped to the space, a `revision`, `kind`, `state`,
`object` and `source`. A reference has `kind` and `id`. Decision rows
can include priority, blocking count, actions, choices, permission scopes,
guards, evidence references, and a clock. Scope cursors to the account and,
for Personal, to the executor. Personal Factory decisions may include
`action_blocks: {"approve":"requires_github"}` when approval waits for a
GitHub sign-in. Show Approve as disabled with the reason. The `actions`
array lists executable actions only. Personal changes observe granted Inbox, held
chat and executor spend data. Org changes observe visible Factory jobs and
workstream tasks, plus Factory-wide spend where the caller can see it.
Org Needs also includes the current blocking model question in an owned
hosted chat the caller may run. Its object and source are the chat, with
an ID of `<chat>/team-ask-<id>`. Open the chat to review and answer it
through the live question wire. The row is removed when the question clears.
Org Changes also carries `hosted_title` rows for readable hosted chats
so a client can refresh its chat list when a title arrives or changes.

Change kinds are `new_ask`, `changed`, `finished`, `merged`, `spend`,
and `removed`. Except for removals, each event carries the latest `row`.
Deltas compare the current authorized view to the baseline and are
ordered by row ID. Spend events include `delta_usd` when the baseline had a
spend reading. A view mutation during paging, expiry, or restart
can return `cursor_reset` (Org HTTP 409). Start a fresh read on reset.

## Revisioned decisions

Personal queues `phone.decide` with `{"key":"<client-key>","items":[...]}`.
Org posts the same object to `/v1/phone/decide` with required `not_after`
(Unix milliseconds, at most one hour ahead). Personal uses the queue
envelope deadline. A batch contains one to eight items. Use a new key for
a new intent and send the same body when retrying. Keys are case-sensitive
and consist of 1–120 ASCII letters, digits, dots, underscores, colons or
hyphens.

Each item takes the `id` and `revision` read from Needs you, an `action` and
optional `option`, `text`, `scope`, and `until`. Personal supports immediate
`answer` and `snooze` (a future RFC 3339 `until`, up to 30 days). Snooze
changes the Personal phone feed on that executor and leaves the desktop
Inbox's Later setting alone. Scope applies to a standing permission answer
where the ask offers it. A Personal crew decision uses the full
`<agent>/crew:<packet>` ID and revision from Needs you. Send the queue's
existing `face_id` assertion when the decision requires it. A Personal
Factory plan gate advertises `approve`, `answer` and any available
decline or send-back action using the desktop job's permissions.
Org dispatches workstream task answers and Factory
`answer`, `approve`, `reject`, `reject_plan`, `request_changes`, `merge` and
`spend_answer` through their ordinary authorization and decision gates.

The durable receipt is returned by Org's POST and can be read with
`GET /v1/phone/receipt?key=...` or Personal `phone.receipt` with `{"key":"..."}`.
Personal's numbered outcome slot separately settles the signed queue entry.
A receipt has `state`, optional `reason`, and ordered `items` when a batch
settled. The batch's `state: "accepted"` means it was processed. Read each
item's `state` to check whether its action took effect. An item returns
its `id`, `state` and optional `reason`,
`revision`, and `winner`. A winner carries option, words, actor, time and
source when the authoritative answer is available. Display `winner.actor`
as a human-readable label (for example, `Santosh · iPhone`). Compare the
optional `winner.actor_id` when identifying the same winning actor. It
holds the stable device ID for a Personal phone answer, or the recorded
actor ID for an Org answer. Personal uses the local account display name
and the paired device label, with readable fallbacks. Older Personal
receipts with a device ID in `actor` are translated on read. States include
`waiting`, `accepted`, `refused`, `stale`, `expired`, and `ambiguous`.
`key_conflict` means the same key was used with different content.
`delivery_unknown` is ambiguous delivery. It is never an instruction to
repeat a mutation. Refresh Needs you before offering a new action.

## Personal starts, models and quotes

A start is queued as `phone.start` to one executor. Call
`phone.start.rules` with an empty object first. Its versioned manifest
advertises the kinds and contexts the executor can actually start,
`default_kind`, `max_prompt_bytes` and `max_queue_seconds`. Version 1
offers `agent`. Context `default` uses the executor's chosen working
folder. Context `chat:<id>` uses the workspace of a Personal chat held
by this executor and requires the `agents.list` grant.

`phone.models` accepts optional `id` (exact), `after` (exclusive model
ID) and `limit` (default and max 40). It returns `models` in ID order,
the desktop `efforts` ladder, and a `next` ID when more models remain.
Model rows are appwire model capabilities, including price and context
limits when known.

First call `phone.start.quote` with
`{"key":"new-key","kind":"agent","context_id":"default","prompt":"...","model":"...","effort":"auto"}`.
The reply has `v`, `usd`, `currency`, `token` and `expires_at`. This is
the desktop's estimate for the first exchange. It is deterministic during
a one-minute quote window, expires in one to two minutes, and is tied to
the exact request, enrollment version, executor and current estimate.
Unknown catalog prices and disabled Type are refusals. Submit the same
object with `quote` set to `token`. Prompts are at most 2,048 bytes,
subject to the signed queue box limit.

`phone.receipt` takes the same `key`, with a shared idempotency namespace
for decisions and starts. The accepted receipt carries `kind` and `id`.
An absent receipt is `waiting`. The signed queue's numbered outcome is
authoritative for an expiry before dispatch. A quote that expires before
creation settles as `expired/quote_expired` in the receipt. A retry with
the same key and request can replay an accepted object after the quote
expires. Never reroute a pending or ambiguous start to another executor.

## Push extension v1

When `phone.capabilities` advertises `push: 1`, Personal uses the sealed
live methods `phone.push.register` and `phone.push.revoke`. These change
notification preferences only. Registration requires Watch and a changes
grant. Revocation takes an empty object and remains available with Watch
off. Org uses `PUT /v1/phone/push` and `DELETE /v1/phone/push` with a
signed-in session bearer. Registration replaces the preferences for that
executor/phone or Org session. A successful call returns `{"v":1}`.

Registration takes `v: 1`, `token` (hex APNs device token), `key` (base64
of 32 random bytes generated for this registration), and optional
`quiet_until` (RFC 3339, at most 30 days ahead), `daily_limit` (0–50,
default 12, reset at UTC midnight), `follow` (up to 32 changes row IDs),
and `activities` (up to eight followed row IDs mapped to ActivityKit
update tokens). Personal work rows can include `task:<id>`, `crew:<id>`
and `job:<id>`, subject to the work grant. Refresh the registration when iOS rotates a token. Scope the
key and dedupe state to this registration. An Org registration ends with
its session and the server checks visibility again before sending.

A notification contains `phone_v: 1` and a base64 `sealed` value made
from a 24-byte random nonce followed by NaCl secretbox ciphertext.
Authenticated JSON fields are `v`, `id`, `kind`, `row_id`, `revision`,
`at`, and optional `row`. Kinds are `blocking`, `withdrawn`, `progress`
and `completed`. Use `id` to ignore retries and `row_id` to dismiss a
withdrawn decision. An alert displays generic text until authenticated.
A large decision may omit choices and evidence. Refresh Needs you and
send actions through the existing revision-checked decision write.

Quiet and the daily limit suppress alerts. A withdrawal for a previously
notified decision is silent and still delivered. ActivityKit updates and
ends continue under either alert limit and use no daily alert budget. The
engine tracks ActivityKit updates even when alerts are suppressed, so an
activity ends when followed work returns to idle after being active,
reaches a terminal state, or becomes inaccessible. ActivityKit content
state exposes a plain work-state line only.

Set `CODEAF_PHONE_PUSH_DEV=1` on the executor or Org server to log APNs
payloads without sending them. For APNs configure `CODEAF_APNS_KEY_FILE`
(the .p8 file), `CODEAF_APNS_KEY_ID`, `CODEAF_APNS_TEAM`, and
`CODEAF_APNS_TOPIC` (bundle ID). Set `CODEAF_APNS_SANDBOX=1` for a
development token. Hosts without sender configuration leave push disabled.

## History and steering extension v1

Personal `phone.history` takes chat `id`, `limit` (20 by default, 40 max)
and at most one of `before` (exclusive entry ID), `anchor` (entry ID)
or `turn` (turn ID). Rows are chronological and `next` is the older
page's `before`. An anchored page includes the requested entry or the
first entry of the turn. `phone.history.index` uses `id`, `limit` and
`before` (a turn ID) and returns chronological `turns`, each with
`id`, `anchor` and known UTC `day`. The projected phone entry text is
bounded and reports `truncated`. Personal `agents.entries` still returns
the existing appwire page.

Personal `phone.search` takes a case-insensitive lexical `query`,
optional held chat `id`, `limit` and opaque `cursor`. It reads people
and agent messages and steering text across the permitted history. A
hit includes its kind, matching entry ID and anchor, chat container,
author when known, time and excerpt.

Org `GET /v1/workstreams/{id}/phone/history` and
`GET /v1/workstreams/{id}/phone/history/index` use the same history
parameters as query fields plus optional `chat`. Omitting it selects
the caller's Afi thread. Each caller reads their own threads. Org
`GET /v1/phone/search` takes `query` (or `q` when `query` is absent), optional `space`, `kind`
(`chat`, `message`, `job`, `page`, `person`, `workstream` or
`library_page`), `limit` and
`cursor`. Every page checks current visibility. The result uses
`v:1`, `hits` and optional `next`.

Where advertised, queue `agents.steer` to steer the current turn or
`agents.queue` for after-turn delivery. Both take `id`, `text`, and a
unique `client_id` made with the same ASCII key syntax as decision keys.
A numbered outcome reports dispatch. Entry events with `message_id`
echoing that key carry `settlement` and `anchor`. A steer may be
pending, consumed or fall through into the next turn. A user entry
settles as `entered`. A queued send that fails to enter can settle as
`failed`. Use history to reconcile the retained transcript after an
event cursor resets. Previously issued phone grants retain their signed
method lists.

## Personal work extension v1

The `phone.work` enrollment grant enables these scoped reads with Watch
on. Task reads also require `tasks.list`. Project and crew reads also
require `agents.list`. List replies carry `v:1`, `rows`, `total`,
state `counts` where available, and `next` when another page exists.
Use `limit` (12 by default, 20 max) and the last `next` as `after`.

- `phone.projects` lists the projects represented by this executor's
  held chats. Supply `id` for that project's paged chat IDs.
- `phone.tasks` requires a held `chat`. Supply `id` for a task's brief,
  result and entry page, using an older entry ID in `after`. With Drive,
  detail includes the task's current `actions`. Active tasks offer
  `note`, `pause` and `stop`. A task held by the person offers `resume`
  in place of `pause`. Settled, proposed and interrupted tasks have no
  actions on this detail route. A user-stopped task has `state: "stopped"`
  in the list, detail and Personal change rows. The list counts it under
  `stopped`, and the task payload keeps `ending: "stopped"`. Execution
  failures still use `state: "failed"`.
- `phone.crews` lists crews whose manager and members are held here.
  Supply a crew `id` for its member page and spend. Use
  `phone.crew.log` with that crew ID for its traffic cursor.
- `phone.factory` reads this executor's own Personal Factory. Supply a
  job number as string `id` for step progress, timestamps and allowed
  job controls. A Factory attached by address stays on its Org path.

Queue `phone.work` with `kind`, `action` and a new receipt `key`.
A `task` takes its `chat` and `id` for `note` (with `text`), `pause`,
`resume`, or `stop`. A `crew` targets a specific `member` by agent ID and takes
the crew `id` for `message` (with `text`), `pause` or `resume`.
A `factory_job` takes `repo`, `title` and optional `text` for `create`
in backlog. For an existing job use its `id` and read `version` for
`pause`, `resume`, or `stop`, or `id` and boolean `on` for `follow`.
Read the job’s `can.stop` before offering Stop. A job version that has
changed settles as `refused/action_refused`. Read the settled result
through `phone.receipt`. A retry with the same key and parameters
returns the earlier receipt, including after the job version changes.
Task controls use the held chat and task ID.
Personal Factory gate decisions appear in Needs you with a `job:` ID.
Queue them through `phone.decide` with their revision and the envelope's
`face_id` assertion. The Factory applies its existing action gates.

## Decision evidence and aside extension v1

Personal `phone.evidence` and Org `GET /v1/phone/evidence` take decision
`id` and `revision`. This returns `v:1`, `anchor`, `object`, `snapshot`,
`title`, and bounded `facts` with typed references and text. The executor
checks the current grant and decision revision. Evidence for a credential
input is unavailable.

Before starting a read-only aside, send `id`, `revision`, `question` and
optional `model` to Personal `phone.aside.quote` or Org
`POST /v1/phone/aside/quote`. The result binds a two-minute `token` and
price in USD to the caller and fixed evidence snapshot. With no model,
the aside gives a zero-cost reading of the recorded evidence. A paid
Personal aside uses one tool-free model request under the executor's
spending limit. Org hosts without a configured paid aside runner offer
the evidence-only reading.

Commit with `key` and `token` on the signed Personal `phone.aside` queue
method or Org `POST /v1/phone/aside`. The Personal caller needs the
`phone.aside` enrollment grant. A settled receipt has `aside` with its
thread ID, snapshot, question, answer and expiry 24 hours after execution.
Read it through the existing receipt door with that key. Retrying the
same commit returns its earlier result when still available. Consuming a
quote takes no action on the source.

An eventual `phone.decide` item may include `aside_id`. A successful
item receipt records the link. Only `share_aside:true` includes an
excerpt from the private aside in the words sent with that answer.

### Start manifest v2

Request `phone.start.rules` with `{"v":2}` to discover the additional
start kinds and separately versioned NT6 classification data. Empty
params still return the original v1 manifest used by existing phones.
Classification is local. Try the ordered rules after normalization.
Job inference requires an issue or pull request link and an available
Factory. Treat the class as a suggestion. Use the actual `kinds` list
for supported submission and let the person override a suggestion.
Version 2 returns an empty `kinds` array when Type is off and advertises
`chat` only with the required read grant. A stopped Personal Factory is omitted from version 2.
Afi, deck and task have no priced start in this manifest. For questions
about selected Library pages, use the separate quote and commit below.

With the `phone.work` grant, `crew` takes `chat:<id>` for an existing
held manager, `title` for the crew name, and `prompt` for its recorded
goal. `factory_job` takes `repo:<owner/repo>`, `title` and optional
`prompt` for details. These starts arrange a crew or file a backlog job
without starting a model turn. Use an empty model, auto or empty effort,
and the exact zero-cost quote returned for that request. The receipt
identifies the created crew or job by its own kind and ID.

If this executor has no Personal Factory serving, a backlog start
settles as `state:"refused"` with `reason:"factory_not_serving"` and a
displayable `message`: “Start Personal Factory on this computer to file a
backlog job.” No job was filed. Once Personal Factory is serving, quote
a new start with a new key. The `phone.work` backlog create also returns
`refused/factory_not_serving` in this case.

## Personal Library and runner reads

Use methods listed in `phone.capabilities.reads` with Watch on.
`phone.library` requires the separately signed `phone.library` read grant.
Newly approved pairings receive this grant. Older pairings keep their
signed grants and need a fresh approval to add it. Library reads are
served live.

- `phone.library` with optional `after` and `limit` lists collections.
  Each row has `id` and `title`. Add `collection:"<id>"` for pages in one
  collection or `collection:"*"` for all published pages. Page rows have
  `id`, `title`, and optional `collection` and `updated_at`.
- `phone.library` with `{"id":"<page-id>"}` returns `v:1`, `page`,
  `markdown`, `revision` and optional `next`. Append Markdown parts by
  sending the same `id`, the last `next` as `after`, and the returned
  `revision`. A changed page returns `cursor_reset`. A draft or missing
  page returns `not_found`.
- `phone.runners` uses the `phone.work` grant and reads the executor's
  Personal Factory. List with optional `after` and `limit`. Supply
  `{"id":"<runner-id>"}` for `{v:1, runner:{...}}` or `not_found`.
  Runner fields are `id`, `name`, `kind`, `state`, optional `reason`,
  `slots`, `jobs` (visible active job numbers), and `last_seen`.
  A Factory attached by address uses its own authenticated Org route.

Both lists return the Personal Work page shape `{v:1, rows, total, next?}`
and use the last `next` as `after`. Runner lists include state `counts`
when populated. Limit defaults to 12 and tops out at 20.

## Org catalog reads

Send the active Org session bearer on every request. These GET routes share
the existing Org checks for membership, visibility, job access, and runner
ownership. A list can be empty for an authorized caller. Use the response
status to distinguish a refusal or unsupported server.

| Route | Result |
| --- | --- |
| `/v1/phone/library` | `{pages:[{id,title,by,by_name?,...}]}` |
| `/v1/phone/library/{page}` | A Library page, including `body`. Origin workstream fields are returned only when visible. |
| `/v1/phone/library/search?query=…&cursor=…&limit=…` | `{v:1,hits,next?}`. Hits have `kind:"library_page"`, `id`, `title`, `excerpt`, and author/time when known. Open the Library detail route with the hit ID. |
| `/v1/phone/library/roles`, `/v1/phone/members` | Existing Org Library role and member directories. |
| `/v1/phone/work` | `{workstreams,tasks,people,person_status}` for the caller's workstream memberships. |
| `/v1/workstreams/{id}/phone/overview` | Workstream overview including `tasks`, `people`, `files`, and `children`. |
| `/v1/workstreams/{id}/phone/tasks`, `/v1/workstreams/{id}/phone/tasks/{tid}` | `{tasks:[…]}` or one task, with the existing filters, state, revision and due-date fields. |
| `/v1/workstreams/{id}/phone/pages/{pid}` | `{id,title,body_md,kind,rev,...}`. Open here for a `kind:"page"` hit from `/v1/phone/search`, using the hit's `space` and `id`. |
| `/v1/phone/agents`, `/v1/workstreams/{id}/phone/agents` | Existing Org and workstream agent directories. |
| `/v1/phone/queue`, `/v1/phone/jobs/{id}` | Existing Factory queue (`jobs`, `capacity`, `needs_you` when applicable) and job detail (`steps`, `can` when applicable). |
| `/v1/phone/runners` | `{factory,runners,people?,slots_policy?}`. Use the returned runner IDs for detail on the phone. |
| `/v1/phone/spending` | Existing Org spending view under its normal policy. |
| `/v1/phone/spend/repos?from=YYYY-MM-DD&to=YYYY-MM-DD` | Existing report with `total_usd`, `time_zone`, and authorized repository rows in the Factory's calendar. In an Org it is the Org's report: its administrators read it, and any other member is answered 403 `only the organization's administrators read what the whole organization spends`. An administrator's `total_usd` counts every job in the Org; what the jobs they cannot see spent is carried unnamed as `other_usd` over `other_jobs` jobs, inside `total_usd`, and both are absent when there is none. |
| `/v1/phone/spend/today` | `{v:1,day,time_zone,currency:"USD",today_usd,limit:"none",cap_usd:null,remaining_usd:null,over:null,scope?}`. Uses the same accounting day. In an Org it carries `scope`: `"all"` for an administrator, whose `today_usd` is the whole Org's day, and `"mine"` for any other member, whose `today_usd` counts only their own jobs among those they can see. A job is the person's its latest start was made for (`started_by.by`), else who started it, then who took it, then its assignee: the rule the Org's spending ledger (`/v1/org/spend/ledger`) places a job's row by, and the one the Factory meter's started-by follows, so a job assigned to someone who did not start it is not theirs here. A Personal Factory sends no `scope` and counts the repositories its reader can see. |

Org Factory defaults such as `default_budget_usd` and `auto_start_max_usd`
apply per job. The Org daily summary has no shared daily cap. Use
Personal `spend.today` for the selected executor's daily cap.

## Library search and scoped Org chat search

Personal `phone.library.search` takes `{"query":"words","limit":12}` and
returns `{v:1,hits:[{kind:"library_page",id,title,excerpt}]}`. Limit tops
out at 20. It uses the executor's Library search and filters unpublished
pages. Open hits with `phone.library` on the same executor.

Org `/v1/phone/search` adds `kind:"library_page"` hits for signed-in
members on an Org-wide query. Use `kind=library_page` or the dedicated
Library search route for Library-only results. Visible workstream names
use `kind:"workstream"`, with the workstream ID in both `id` and `space`.
Use the phone overview route to open the hit. Workstream page hits use
`kind:"page"`. Set `space=<workstream-id>&chat=<chat-id>` for a
single workstream chat, optionally with `kind=message` or `kind=chat`.
An explicitly empty `chat=` scopes the search to that caller's Afi thread.

## Personal artifacts

`phone.artifacts` requires Watch, `agents.entries` and the separately
signed `phone.artifacts` read grant. New approvals add the grant.
The executor checks the selected chat is still held on each request.

- List with `{chat,cursor?,limit?}`. The result is `{v:1,rows,next,incomplete}`.
  Rows contain `id`, `title`, `kind`, `origin`, `state`, `created_at`
  and optional `mime`, `size` and `version`. Pass `next` as the next
  cursor. Limits default to 12 and top out at 20.
- Download with `{chat,id,version,offset?}` for an available row.
  The result is `{v:1,bytes,version,total,next?}` with standard base64
  bytes in blocks up to 32 KiB. Send the same version and the last
  `next` as `offset`. The total file bound is 32 MiB.
- A changed file returns `cursor_reset`. A gone or unreadable file
  returns `not_found`. The phone supplies a recorded artifact ID.
  The wire carries no host path.

## Personal standing grants

`phone.standing` takes optional `after` and `limit` (default 12,
maximum 20). Watch and a separately signed `phone.standing` read grant
are required. New approvals add that grant. Returns `{v:1,rows,total,next?}`.
Each row carries `id`, `kind` (`tool` or `bash`), `action:"allow"`,
the `tool` and optional `match`, `answered_at`, `revision` and `can_revoke`.
These are saved Always Allow answers with a recorded revision.

When `can_revoke` is true, queue `phone.work` with
`{key,kind:"standing_grant",action:"revoke",id,revision}`. Revocation
requires Watch, Type and the same read grant. The returned receipt is
`accepted` if that exact answer was revoked or `refused/stale` if the
saved rule changed. Read the settled result through `phone.receipt`.


## Personal role and skill directories

With the Library read grant and Watch on, `phone.roles` and `phone.skills`
take optional `after` and `limit` and return `{v:1,rows,total,next?}`.
Limits default to 12 and top out at 20. A role row has `id`, `name` and
optional `model`. A skill row has `id`, `name`, `description` and optional
`plugin`. Use `{id}` to return `{v:1,role}` or `{v:1,skill}`. Role detail
includes bounded `instructions` when present. Skill detail exposes its
catalog description.

## Ask about a Personal Library page

If `phone.capabilities` advertises `phone.library.ask.quote`, first read
the published page with `phone.library`. Quote with
`{page_id,revision,question,model}` using the returned page ID and
revision. The quote returns `{v:1,token,snapshot,model,usd,currency,expires_at}`.
The phone needs Watch, Type, the Library read grant and the `phone.aside`
write grant. The selected model uses the page and question in one tool-free
request. Pages longer than 6,800 Markdown bytes return `response_too_large`.
Questions are at most 1,000 bytes.

Confirm the quote by queueing `phone.aside` with `{key,token}`. Use
`phone.receipt` to read the result. An accepted receipt has
`kind:"library_answer"`, `state:"accepted"`, `id`, and `aside` with the
question, answer, cost and expiry. A page revision change settles as
`stale/revision_changed`. The answer stays private and does not edit the
page or start a chat. Existing decision asides keep their own permissions.

## Typed Factory evidence

An existing Personal or Org `phone.evidence` reply for an available
Factory decision can include `proof`. Fields appear when recorded.

- `claims` rows contain `text`, `proven`, and optional evidence `kind`
  and `ref`.
- `tests` rows contain `step`, optional `command`, and the recorded
  `passed`, `failed` and `skipped` totals of that check.
- `files` lists repository-relative paths.
- `pr` contains `number`, optional `url` and `ci`, and `checks` rows
  with `name`, `state`, and optional `url`.

Each array is bounded to 16 rows. Counts describe the recorded check for
that step. The decision revision and job visibility still gate the read.

## Receipt history

Personal `phone.receipts` and Org `GET /v1/phone/receipts` take optional
`cursor` and `limit` (default and max 20). Results are newest first as
`{v:1,rows,next?}`. Rows carry `key`, `method`, `at`, `state` and
optional `kind`, `reason` and readable `subject`. Use `next` as the next cursor and reload
on `cursor_reset` (HTTP 409 for Org).
For a one-item decision, the summary's `state` and `reason` come from that
item. For a batch with multiple decisions, open the receipt for each
item's outcome.

The summary belongs to the caller that made the operation. Personal
additionally checks the current method grant. Use the existing
`phone.receipt` route for eligible receipt details. History covers
operations recorded after this engine upgrade. Older receipts stay
available by their existing keys.

The iOS Org chat wire opts in with `GET /v1/hosted/sessions/{id}/wire?phone_receipts=1`.
When `ResolveQuestion` settles a model ask, the server records a one-item
`phone.decide` receipt with kind `ask`, state `accepted`, and the question
as its subject. Open it via `GET /v1/phone/receipt?key=…` with the same
credential. Empty acknowledgements, refused answers, and clarifications
leave history alone.
