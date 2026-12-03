---
kind: fixed
title: A Factory job that ends leaves nothing running in its worktree
pr: 3027
surface: [engine]
invalidates:
  - "Was true: a job's step and job markers ended only processes that carried them, so a dev server started without one (a runtime that sets its own environment, a launcher that clears it and detaches) outlived the job: `vite --port 5899` after job 11 merged and a Proof's `python3 -m http.server 5901` after job 7 was Done. Is true now: when a job's drive ends (Done, Stop, cancel, failure) every process of this user whose current directory is in the job's own worktree, with its descendants, is ended (SIGTERM, one second, SIGKILL), after the marker sweep. The engine and its ancestors, a process held by a terminal the engine does not hold, and a job that ran in the person's own checkout are never touched."
---

The job's scratch folder (outside the worktree, under the machine's temporary directory) is reaped the same way: a live job's Plan step started `python3 -m http.server` there with only the agent's run marker.
