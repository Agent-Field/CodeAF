---
kind: added
title: codeaf scout answers a code question in seconds with read-only tools and checked path:line citations
pr: 3099
surface: [engine, docs]
invalidates:
  - "A quick code look-up needed codeaf exec, which first ran the project's test runners for a verification baseline and snapshotted the workspace (46-120 s in a mid-sized repo before the first model call) and gave the model a shell that could build or change files. codeaf scout goes straight to the model with only search, line-range reads and fixed git reading commands, and checks each cited path:line before it answers."
---

Exit codes match exec. The JSON adds `citations`: each cited location with `ok`,
`corrected_from` when the line was moved to the nearest occurrence of the named
identifier, and `resolved_from` when a bare file name was given its full path.
