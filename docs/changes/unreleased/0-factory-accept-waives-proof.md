---
kind: fixed
title: Accept as is on an unproven proof waives its claims and the job moves on, with no Prove repair rounds
pr: 0
surface: [factory, app]
invalidates:
  - "Was true: a proof taken as it stands still left its unshown claim standing as a finding whenever an earlier step (Write restating the brief's perf claim) had also reported it unshown, so Auto sent the job back through Prove, Prove2 and Prove3 and ended on a terminal blocker with no Accept. Is true now: the latest step that reports a claim unshown is its verdict; a proof accepted as is waives its unshown claims, Auto neither pauses on them nor repairs them, and a later step that reports the claim failing again still makes it stand."
  - "Was true: a person's accept record named nobody. Is true now: it carries the job's person as `Handle` and the claims it waived as `Waived`, and a job's step on the wire says them in `passed.handle` and `passed.waived`."
---
