---
kind: fixed
title: Replay pending usage and finish headless commands on Windows
pr: 0
surface: [engine]
invalidates:
  - "Windows could report a false accounting failure on a new journal and then hang replaying usage under two locks on the same ledger. Journal creation now uses the platform's directory sync policy, and replay shares the lock it already holds."
---

Pending charges still use the same ledger generation lock as other writers, including during recovery after a restart.
