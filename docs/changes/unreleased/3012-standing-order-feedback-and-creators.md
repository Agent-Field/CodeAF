---
kind: added
title: Record standing order creators and accept feedback on earlier runs
pr: 3012
surface: [app, engine]
invalidates:
  - A standing order could reset trust without identifying a finished run, but now a trust edit may validate the selected run before resetting trust.
  - Local orders carried no creator attribution. New orders can record who started them, and existing orders remain unattributed.
---

Feedback on a finished run puts its order back to asking first and preserves the run's outcome and open asks. Organization orders retain the creator supplied by their server.
