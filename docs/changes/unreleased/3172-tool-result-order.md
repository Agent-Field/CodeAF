---
kind: fixed
title: Task notifications no longer split complete tool batches in provider requests
pr: 3172
surface: [chat, engine]
invalidates: []
---

Some providers rejected a conversation when a task notification arrived between
a tool call and its results. When every result matches a call, codeaf sends the
results together before the notifications and leaves saved history unchanged.
