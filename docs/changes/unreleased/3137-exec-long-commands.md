---
kind: changed
title: codeaf exec lets a foreground command run up to ten minutes, and codeaf do reads CODEAF_DO_TIMEOUT
pr: 3137
surface: [engine, docs]
invalidates:
  - "codeaf exec's sh tool killed a foreground command at 60 seconds unless the model asked for longer, and never allowed more than 120 seconds; it now defaults to 120 seconds and allows up to 600."
  - "codeaf do's wall could only be set with --timeout; CODEAF_DO_TIMEOUT now sets it when the flag is not given, read like CODEAF_EXEC_TIMEOUT."
---

Long builds and test suites in headless runs were killed at two minutes, and three such kills ended the run. The ceiling now matches the chat engine's bash, and a harness can set do's wall once through the environment.
