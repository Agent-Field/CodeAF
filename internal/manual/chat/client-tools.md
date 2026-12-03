# Client tools: tools an app adds to a conversation

## Client tools: connection, remote holders, limits and waiting

An app connected through `codeaf app` can attach tools and instructions to a
conversation. The model sees the tool names, descriptions and schemas. The app
checks arguments and answers calls. The page opens without codeaf's own name,
since the app introduces the assistant, and keeps its working rules.
Child tasks, workers and clarification conversations get no app tools and open as codeaf.

Changes apply at the next model step without opening a chat or starting a turn.
Each chat allows 4 sets, 32 tools per set and 64 tools total. Replacing a set
replaces its tools and instructions. An empty set removes it. Names must be
unique and distinct from engine tool names. A collection keeps a chat before
its first message; reopen it by id after a restart.

Set ids are up to 64 characters. Start with a lowercase letter, then use
lowercase letters, digits, underscores, dots or hyphens. Tool names exclude
dots and hyphens. Descriptions take 1–2048 bytes. Schemas are JSON objects
with `type: "object"`, up to 16 KiB. Each set allows 8192 instruction bytes.
Tools declare `read`, `edit` or `create`. Reading-only contexts refuse changes.
Approval rules still apply.

The wait defaults to 30 seconds. Apps can choose at least one second per set.
120 seconds is the maximum. Stopping the turn ends the wait. A timeout or
disconnect leaves the outcome unknown. Check before retrying: calls
never retry automatically. Results are compact JSON, cut at 64 KiB with the
dropped-byte count. Error answers take 1–4096 bytes.

Newer holders forward tools; older ones refuse.
Reconnect restores sets only to the same chat. Switching chats drops the sets
and ends their calls. A chat held elsewhere stores sets until "Move here" or
take. Each connection owns its tools and calls. Link loss ends calls when
observed or at their wait limit, and later answers are refused.
