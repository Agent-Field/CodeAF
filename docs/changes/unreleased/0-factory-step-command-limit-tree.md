---
kind: fixed
title: A Factory step's timed-out command ends every process it started and its result leads with Timed out after N min
pr: 0
surface: [factory, engine]
invalidates:
  - "Was true: at a step's command limit only the command's process group was sent SIGKILL, so a child that left the group (setsid, a browser launcher) kept running, and the call's output held the shell's pipe for three more seconds; the result ended with `Command timed out after N seconds`. Is true now: the command and every process it started, found by a per-command environment marker, are sent SIGTERM, given one second, then SIGKILL, on Linux and macOS; the result's first line is `Timed out after 10 min` at the default limit (`Timed out after N s` for a limit that is not whole minutes), followed by the output and the old status line."
---
