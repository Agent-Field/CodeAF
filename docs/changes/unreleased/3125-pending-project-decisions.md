---
kind: fixed
title: Keep agent tasks paused while a conflicting project decision awaits an answer
pr: 3125
surface: [chat, engine, app, docs]
invalidates:
  - "Opening a released chat just as another computer resumed it could report a missing chat. The desktop now identifies the computer holding it."
  - "A late organization agent update could resume or finish a task paused for a conflicting project decision. The agent can no longer change the paused task's state or replace the question."
---

A project member can still record notes while the task waits. The person who made the decision can answer the question. If the task owner stops the task and restarts it with a corrected request, the old question no longer blocks completion.
