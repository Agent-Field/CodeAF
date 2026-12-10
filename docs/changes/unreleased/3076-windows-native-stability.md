---
kind: fixed
title: Fix native Windows paths, sockets, file sync and process checks found in a full test pass
pr: 3076
surface: [engine, chat]
invalidates:
  - "On Windows, task-file and read-tool references rejected absolute drive paths. They now accept them, including file names with a literal percent sign."
  - "On Windows, a deep profile path could leave factory and chat sockets without a usable address. Sockets now live in an owner-only runtime directory with shortened names."
---

Native Windows runs no longer hang in usage-ledger replay, fail model-receipt or relay
writes with access denied, or report an exited process as running. `codeaf why` names
the missing path and a remedy instead of printing a raw system call.
