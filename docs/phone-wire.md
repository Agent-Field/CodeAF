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
for Personal, to the executor. Personal changes observe granted Inbox, held
chat and executor spend data. Org changes observe visible Factory jobs and
workstream tasks, plus Factory-wide spend where the caller can see it.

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
where the ask offers it. Send the queue's existing `face_id` assertion when
the decision requires it. Org dispatches workstream task answers and Factory
`answer`, `approve`, `reject`, `reject_plan`, `request_changes`, `merge` and
`spend_answer` through their ordinary authorization and decision gates.

The durable receipt is returned by Org's POST and can be read with
`GET /v1/phone/receipt?key=...` or Personal `phone.receipt` with `{"key":"..."}`.
Personal's numbered outcome slot separately settles the signed queue entry.
A receipt has `state`, optional `reason`, and ordered `items` when a batch
settled. An item returns its `id`, `state` and optional `reason`,
`revision`, and `winner`. A winner carries option, words, actor, time and
source when the authoritative answer is available. States include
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
