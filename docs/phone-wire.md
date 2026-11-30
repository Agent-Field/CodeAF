# Phone wire v1

## Personal transport

Pair using the existing scoped phone link and verify the executor card against
the pairing identity. This protocol uses the same machine carrier on the Go
relay and the hosted Worker. Derive the rendezvous name with
[relay.NameFor](../internal/relay/name.go) using the card's 32-byte box public
key. Dial the machine with the live class. Treat an absent registration as
unavailable and retain the existing sealed slot fallback.

Each dial carries one read. The executor writes a fresh 24-byte challenge.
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
`result` or a string `error`. Close the stream after one reply. Verify the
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
Watch and Type with the signed read and write grants. A queue write refused
by the local Type switch settles as `refused/type_denied`. Watch off stops
new snapshot publication. Previously published encrypted snapshots can remain
readable until their relay expiry.
