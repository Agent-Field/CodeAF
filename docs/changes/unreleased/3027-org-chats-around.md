---
kind: added
title: org.chats.around reads the lines around an organization chat search hit
pr: 3027
surface: [engine]
invalidates:
  - "Was true: `org.chats.search` answered only the hit's excerpt, and the anchor read returned the one matching message, so an organization window could not preview a hit in context. Is true now: `org.chats.around {workstream, chat, seq, owner?}` (hello `org.chats_around`) returns up to two person and agent lines before the hit and one after, read under the search's own rules (the caller's own chat, or one shared with them by name, never in a private space); steps and tool records never appear and memory expiry holds."
---
