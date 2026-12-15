---
kind: fixed
title: Keep agent tasks paused while a conflicting project decision awaits an answer
pr: 3125
surface: [chat, engine, docs]
invalidates:
  - "A late organization agent update could resume or finish a task paused for a conflicting project decision. The agent now waits for the decision to be answered."
---

A project member can still record notes while the task waits. The person who made the decision can answer the question as before.
