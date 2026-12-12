---
kind: added
title: codeaf chat --blinders and codeaf exec --blinders run a small task with minimal context and scoped tools
pr: 3100
surface: [chat, engine, docs]
invalidates:
  - "Every codeaf chat and exec run read the project's AGENTS.md and CLAUDE.md (chat), memory and knowledge into its context and carried the full tool belt. With --blinders a run reads no instruction file, no memory or knowledge and no other conversation, and carries only read, write, edit, bash, jobs and web_fetch (chat) or sh, job, write, edit and a fetch-only web (exec)."
  - "codeaf chat without --session always reopened the folder's most recent conversation. With --blinders and no --session it starts a new one; an explicit --session still continues the conversation it names."
  - "Every conversation's transcript could be read into the Library. A conversation opened with --blinders is marked in its session meta (minimal_context) and is never read into the Library, even if reopened later without the flag."
---

For a task that needs no knowledge of the project. No model-run second pass (planner, splitter,
answer check, route judge) runs with the flag; approval, the secret-file protections and
spending limits are unchanged, and the flag never implies --yolo. exec defaults --max-turns to
40 with it. chat --blinders cannot be combined with --host, --at, --org, --max-hours or
--max-cost. Documented in docs/HEADLESS.md and the chat manual's terminal page.
