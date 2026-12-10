---
kind: fixed
title: Run web commands without model credentials and report refused requests
surface: [chat, docs]
invalidates:
  - "The web command required a model key before it contacted the configured web backend. It now reads the web settings directly."
  - "An MCP fetch refusal marked as a tool error could print as a successfully fetched page. A marked refusal now reaches stderr and returns status 1."
---
