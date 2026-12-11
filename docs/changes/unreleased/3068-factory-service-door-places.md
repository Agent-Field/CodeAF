---
kind: fixed
title: SWE-AF and PR-AF get every live job's model places, not one job's
pr: 3068
surface: [factory]
invalidates:
  - "Was true: the organization server's Factory model door let one attribution have 8 calls in flight, and SWE-AF and PR-AF send every build's calls on one service access, so all of an organization's SWE-AF builds together made at most 8 model calls at once (a stress run with 10, 60 and 90 builds spent at the same rate, and a build's repo setup waited 9 minutes). Is true now: a service access that stands for several live jobs may have 8 calls in flight for each of them; a job's own access keeps 8."
  - "Was true: the door's local model server for an attribution kept the dollar ceiling it opened with for as long as any call was in flight. A service access's server, carrying every live build's calls, could stay open for hours; once those calls (booked to no one job) had spent that opening room between them, it refused every call with 402 and paused every live build at a budget none had reached. Is true now: every admitted call moves the server's ceiling to that call's room."
  - "Was true: each Factory model call read every candidate job's spend, and its repo's and team's month, one query at a time under the meter's lock, so a service access standing for N builds cost N reads of each per call. Is true now: the jobs' spends are one read, and a repo's or team's month is read once per call."
---
