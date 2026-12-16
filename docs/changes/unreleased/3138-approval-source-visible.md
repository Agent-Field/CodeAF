---
kind: changed
title: chat --once, /status and the app wire say which setting decided the active approval mode
pr: 3138
surface: [chat, app, remote, docs]
invalidates:
  - "codeaf chat --once printed nothing about tool approvals and its --json had no approval field; it now prints `approvals: <mode> (<source>)` to stderr at start and adds approval_mode and approval_source to --json."
  - "codeaf chat --once --json through a running engine (the hosted path) printed plain text; it now writes the same JSON envelope as the local path."
  - "The app wire's agent approval could not say that a repository's .codeaf/config.json decided the posture; it now carries the file in an optional project_file field, and source keeps its settings and chat values."
---

A repository's `.codeaf/config.json` can set the tool approval mode, and that still wins exactly as before. What changed is that the active mode and the layer that set it (the `--yolo` flag, the conversation, the project file, the profile or the default) are now visible in headless output and in `/status`.
