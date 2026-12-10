---
kind: fixed
title: Detect when the codeaf home has been replaced on Windows
pr: 0
surface: [engine]
invalidates:
  - "On Windows, the first late write after a home directory was replaced could mistake the new directory for the original. The engine now records the directory identity when it first sees the home."
---

Pending writes that rely on the home witness refuse a replacement directory and ask for a restart.
