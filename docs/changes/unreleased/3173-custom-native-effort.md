---
kind: fixed
title: Custom connections send the selected reasoning level when the model advertises it
pr: 3173
surface: [chat, engine, docs]
invalidates:
  - "Custom connections previously sent xhigh and max as token budgets. They now send the exact level when the model lists both reasoning_effort and that level."
---

Some gateways turn different token budgets into the same reasoning level.
Choosing `max` now sends `"reasoning_effort":"max"` on custom models that
advertise it. OpenRouter and direct DeepSeek connections keep their existing
request formats.
