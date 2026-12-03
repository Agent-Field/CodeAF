---
kind: changed
title: codeaf reuses the managed furrow capability answer and trims free heap pages after startup
pr: 3029
surface: [app, engine]
invalidates:
  - "Was true: every process that checked whether furrow could move chats asked up to eleven help questions, and finding the installed engine copied the embedded archive into memory to hash it. Is true now: a successful answer for the managed engine can be reused from a marker beside it at CODEAF_HOME/bin/cells-<stamp>.ok. The app checks while building hello. The clock also checks when it opens the memory store and decides whether to attach the cell ledger. Chat startup and commands that need cell capabilities can also ask. Configured engines are probed once per process. A marker miss uses the original sequential questions and five-second deadline. A short wait delay bounds pipe draining when a help command leaves its output open in a descendant. The archive hash is streamed, preserving the installed filename."
  - "Was true: the runtime could hold free startup heap pages while the app and clock waited for work. Is true now: three seconds after the app writes hello or the clock finishes startup, each checks once and makes a best-effort release if the runtime still holds at least 8 MiB of free heap pages. Teardown cancels the one-shot timer."
---

`scripts/engine-startup-probe.py` measures time to hello, resident memory,
idle CPU and child processes using throwaway homes.
