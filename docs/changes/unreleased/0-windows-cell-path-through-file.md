---
kind: fixed
title: Preserve invalid workspace paths that pass through a file on Windows
pr: 0
surface: [engine]
invalidates: []
---

Workspace identity resolution follows symbolic links above a missing directory only when the existing ancestor is a directory.
