---
kind: fixed
title: Keep exec tool turns on one worker and run web commands without a model key
pr: 3078
surface: [engine, chat]
invalidates:
  - "A tool-only model turn could be treated as empty, so exec moved to other panel models and ended incomplete. Tool-only turns now stay on the pinned or explicit model."
  - "The web fetch and web search commands required a model credential. They now run without one."
---

MCP results marked as tool errors are now handled as refusals.
