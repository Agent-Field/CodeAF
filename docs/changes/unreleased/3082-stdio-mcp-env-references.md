---
kind: added
title: Stdio MCP servers can take environment values from the launch
pr: 3082
surface: [engine, app]
---

A stdio MCP server's environment value written exactly as `${NAME}` now takes
`NAME` from the environment codeaf was started in. A server that needs a
per-launch setting, such as an address or token handed to codeaf by the
program that started it, no longer needs that value saved. Values with any
other text are used as written, and expanded values are redacted from tool
output like saved ones.
