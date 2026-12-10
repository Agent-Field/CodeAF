---
kind: fixed
title: SWE-AF and PR-AF get every live job's model places, not one job's
pr: 3068
surface: [factory]
invalidates:
  - "Was true: the organization server's Factory model door let one attribution have 8 calls in flight, and SWE-AF and PR-AF send every build's calls on one service access, so all of an organization's SWE-AF builds together made at most 8 model calls at once (a stress run with 10, 60 and 90 builds spent at the same rate, and a build's repo setup waited 9 minutes). Is true now: a service access that stands for several live jobs may have 8 calls in flight for each of them; a job's own access keeps 8."
---
