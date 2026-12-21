---
kind: added
title: Custom MCP servers can inherit conversation approvals
pr: 3171
surface: [chat, engine, app, docs]
invalidates:
  - "Custom MCP servers previously accepted only yes, ask and off. Clients can now choose inherit to keep the conversation's approval decision for each enabled tool."
---

Set `access` to `inherit` when adding or updating a custom MCP server. Existing
servers keep their settings and disabled tools stay disabled.
