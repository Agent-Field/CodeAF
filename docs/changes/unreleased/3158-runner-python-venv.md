---
kind: fixed
title: Hosted runners can run a Python project's tests
pr: 3158
surface: [factory, build]
---

The org image (`deploy/org/codeaf.Dockerfile`), which the hosted runners and
hosted chats run in, now carries `python3-venv` and `python3-pip`. Debian
bookworm's system Python refuses `pip install`, and without `venv` a job had
no way to install a Python project's test dependencies, so a factory step on a
Python repository could not run its tests and stopped as untestable.
