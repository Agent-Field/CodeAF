# Client tools: tools an app adds to a conversation

## Client tools: connection, remote holders, limits and waiting

An app connected through `codeaf app` can attach tools and instructions to one
conversation. The model sees the tool schemas; the app checks arguments and
answers calls. The app introduces the assistant's name, voice and job while
codeaf's working rules still apply. Child tasks, workers and clarification
conversations use codeaf's own tools and instructions.

Attaching tools does not open the conversation or start a turn. Changes apply
at the next model step. Each conversation allows 4 sets, 32 tools per set and
64 tools total. Replacing a set replaces its tools and instructions; an empty set
removes it. Tool names must be unique and cannot reuse engine tool names.

Collections keep conversations even before the first message. Reopen by id.

Set ids start with a lowercase letter, followed by lowercase letters, digits,
underscores, dots or hyphens, up to 64 characters. Tool names exclude dots and
hyphens. Descriptions take 1–2048 bytes; schemas are JSON objects with
`type: "object"`, up to 16 KiB. Instructions allow 8192 bytes per set. Tools
declare `read`, `edit` or `create`; reading-only contexts refuse changes.
The usual approval rules apply.

The wait defaults to 30 seconds; apps can choose 1–120 seconds per set.
120 seconds is the maximum. Stopping the turn ends the wait. Timeout or
disconnect leaves the outcome unknown: check before trying again.
codeaf does not retry calls automatically.
Results are compact JSON, cut at 64 KiB with the dropped-byte count. Error
answers take 1–4096 bytes.

Supported holders forward tools; older holders refuse them. Reconnect restores
sets to the same chat. Switching chats drops the tools and ends their calls.
A chat on another computer stores sets until "Move here" or take. Link loss ends
each connection's calls when detected or at the wait limit; late answers are refused.
