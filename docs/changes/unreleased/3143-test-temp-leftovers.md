---
kind: internal
title: Stop test runs from leaving throwaway state folders in the temporary directory
pr: 3143
surface: [chat, engine]
invalidates: []
---

Test binaries now remove a day-old `codeaf-test-home-<pid>` folder from the temporary directory when they start, and the `internal/tui3` suite removes its lab ledger folder when it ends. One day of test runs had left dozens of both behind with nothing to remove them.
