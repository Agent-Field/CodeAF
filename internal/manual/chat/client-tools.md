# Client tools: tools an app adds to a conversation

## Client tools: connection, remote holders, limits and waiting

An app connected through `codeaf app` can attach tools and instructions to one
conversation. The model sees their names, descriptions and schemas; the app
checks arguments and answers calls. Child tasks, workers and clarification
conversations do not receive them.

While a conversation carries an app's tools, the app introduces the assistant
(name, voice, job) and the page opens without codeaf's own name; child tasks
and workers open as codeaf.

Attaching tools neither opens the conversation nor starts a turn; changes apply
at the next model step. Each conversation allows 4 sets, 32 tools per set and
64 tools total. Replacing a set replaces its tools and instructions; an empty
set removes it. Tool names are unique and never reuse engine tool names. A
collection keeps a conversation before its first message; reopen it by id.

Set ids: a lowercase letter, then lowercase letters, digits, `_`, `.` or `-`,
up to 64 characters; tool names exclude `.` and `-`. Descriptions take 1–2048
bytes; schemas are `type: "object"` JSON up to 16 KiB; instructions up to 8192
bytes per set. Tools declare `read`, `edit` or `create`; read-only contexts
refuse changes; the usual approval rules apply.

The wait defaults to 30 seconds; a set may choose 1–120, and
120 seconds is the maximum. Stopping the turn ends the wait. Timeout or disconnect leaves the
outcome unknown: check before trying again; codeaf never retries. Results are
compact JSON cut at 64 KiB with the dropped-byte count; errors take 1–4096
bytes.

Joined holders forward tools; older ones refuse. Reconnect restores sets only
to the same conversation; switching chats drops them. A chat held on another
computer keeps sets until "Move here" or take. Each connection owns its tools
and calls. Link loss ends calls; later answers are refused.
