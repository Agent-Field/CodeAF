---
kind: fixed
title: Keep exec tool calls on one worker model when a panel is configured
surface: [engine, docs]
invalidates:
  - "An exec run with a model panel could discard a tool-only reply as empty or choose a different model for each turn. The tool loop now stays on one worker and honors its model pin."
---
