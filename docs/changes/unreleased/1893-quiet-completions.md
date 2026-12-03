---
kind: changed
title: task and process endings group inside worked disclosures
pr: 1893
surface: [chat, engine, docs]
invalidates:
  - "Task endings and crew receipts used to accumulate in chat and return on tab switches. Routine completions now settle under their original request’s worked disclosure with links to results and logs, while decisions and actionable stops stay visible."
  - "The sidebar used to list completed tasks and processes. It now shows active work and decisions; click Tasks for retained results or use /processes for process history and logs."
  - "Crew models, estimated and actual spend, and the stronger retry action used to live in a separate transcript receipt. They now live with the selected task result, including restored routed runs."
  - "Runtime completion notes used to replay as extra conversation rows. New receipts carry their presentation audience through compaction and reopen; exact standalone older receipts are grouped without rewriting their journal; uncertain ownership stays in a background-work disclosure and ambiguous mixed messages remain visible."
  - "A focused terminal previously had no temporary completion signal for work out of sight. A six-second coalesced notification now offers View work and dismiss using existing screen space, without replaying notifications for restored history."
---

Display entries keep task identities and compaction passes together in an
optional receipt. Remote transcripts still carry the same `Pass` and
`CompletionTasks` fields, with null values on ordinary entries.
