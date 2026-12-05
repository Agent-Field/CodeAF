---
kind: fixed
title: the first secret scan of a big folder is three times faster, so quitting after a first turn waits less
pr: 3034
surface: [chat, engine]
invalidates:
  - "Was true: the first save of a folder in a chat screened every file for secrets with a github-token search that ran a regular expression on almost every chunk of ordinary text, so a 1.1 GB folder took 12 seconds to screen and a `/quit` after one short turn waited on it, for up to 30 seconds, and ended with \"still saving this chat on this computer: context deadline exceeded\" or \"saving on this computer has not finished\". Is true now: the search looks for the five GitHub token prefixes first, the same files are flagged and that folder is screened in 3.7 seconds. A folder the engine cannot snapshot within 30 seconds still ends the quit with the same words."
  - "Was true: an engine daemon whose file had been replaced while it ran named itself with a ` (deleted)` suffix on Linux, was refused as the wrong engine, and the quit exited 1 with \"codeaf could not save this chat\". Is true now: a daemon named as the wanted engine plus that suffix is accepted, and any other name is still refused."
---

The scan walks the whole folder once per process, holds the recorder while it does, and takes no deadline, so its cost
lands on whatever waits behind it, and a quit is the one that notices.
