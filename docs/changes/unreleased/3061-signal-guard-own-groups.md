---
kind: fixed
title: On macOS an agent can stop a background job it started in an earlier tool call
pr: 3061
surface: [engine, chat]
invalidates:
  - "Was true: the signal guard counted a process as the agent's own only when the agent's marker was readable in its environment, an ancestor's or its group leader's, so on macOS a backgrounded `/bin` or `/usr/bin` job whose shell had exited could not be stopped by the agent in a later call. Is true now: groups that processgroup.Start creates for a marked command are recorded in memory, and a target in one of the agent's recorded groups counts as its own when the environment walk finds no marker."
---
The record is in memory only, so after an engine restart only the environment check applies. A recorded group whose live leader has a different start time from the record counts as foreign.
