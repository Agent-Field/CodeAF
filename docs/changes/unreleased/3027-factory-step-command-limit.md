---
kind: fixed
title: A Factory step's command that hangs is stopped at its limit and the step says it timed out
pr: 3027
surface: [factory, engine]
invalidates:
  - "Was true: a Factory step's foreground command was kept running as a background job after 30 seconds, or at its 600-second timeout, and the step waited on it, so a hung command (a headless browser that never answered) left the step 'working' for as long as it hung. Is true now: every command of a step runs under a hard limit (`factory.command_timeout_seconds`, default 600, shown in settings as the factory command limit); past it the command and its process group are killed and the call answers `Command timed out after N seconds`, which the step's chat shows and the step reads. A model's own shorter timeout is honoured; background:true is still how a step runs a server."
---
