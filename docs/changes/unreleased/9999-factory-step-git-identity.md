---
kind: fixed
title: Factory step commits use the job person's Git identity
pr: 9999
surface: [factory]
invalidates:
  - "Was true: a step could inherit the runner's Git identity or fail to commit without one. Is true: the step sets the author and committer to the job person's handle and GitHub noreply address, falling back to codeaf."
---

Local and hosted factory steps now use the same Git identity as publishing.
A step can commit even when the runner has no Git configuration. With no
handle, the identity is `codeaf <codeaf@users.noreply.github.com>`.
