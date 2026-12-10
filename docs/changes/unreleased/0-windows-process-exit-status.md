---
kind: fixed
title: Recognize stopped processes that exit with status 259 on Windows
pr: 0
surface: [engine]
invalidates:
  - "On Windows, a stopped process could still appear active when its exit status was 259 and a process handle remained open. Liveness now follows the Windows process handle's exit signal."
---

Windows uses the process handle to tell whether a service or worker is still running, including when it exits with status 259.
