---
kind: fixed
title: Reading a pipe or device refuses at once instead of hanging or consuming memory
pr: 3176
surface: [chat, engine]
invalidates:
  - "The read, edit and read_document hands could open a pipe or a link to a device and wait forever or read without end. They now refuse non-regular files before the open and bound whole-file reads."
  - "The session's media reader opened files directly while recording their identity. It now uses the shared safe opener and still records identity and bytes from the same file descriptor."
  - "The regular-file opener lived only in internal/skills. It now lives in internal/regularfile, and skill discovery delegates to it."
---

A regular file beyond the new 256 MB whole-file bound is refused instead of being returned as a truncated file. Pipes, sockets and devices, including links to them, receive a refusal naming the file kind.
