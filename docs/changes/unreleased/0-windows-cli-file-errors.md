---
kind: fixed
title: Explain missing files and access failures in the Windows CLI
pr: 0
surface: [engine]
invalidates:
  - "The CLI could print a raw Windows system call when a file was missing. It now reads the filesystem error and prints the path and a remedy."
---

Commands such as `codeaf why self` describe a missing path in plain words on Windows.
