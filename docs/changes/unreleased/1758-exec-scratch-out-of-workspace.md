---
kind: fixed
title: codeaf exec keeps its own machinery out of the repository it works in
pr: 1758
surface: [engine, docs]
invalidates:
  - "The manual said exec's scratch (`.codeaf/` and `.obs/`) lands in `--dir`. It now lives under codeaf's state root in `~/.codeaf/scratch/<workspace-name>`, for `exec`, for `codeaf run subharness`, and for a program launched from a conversation, so a run leaves the repository it works in showing only what the worker changed."
---
