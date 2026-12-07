---
kind: changed
title: Afi mail triage starts only after you turn it on
pr: 3051
surface: [engine]
invalidates:
  - "Was true: Afi started reading from a connected Google account at launch by default. Is true now: live Gmail and Calendar polling starts only after you turn on Afi mail triage or pin it on with CODEAF_AFI_BRAIN."
---

The desktop engine saves **Afi mail triage** to the profile and applies it
without a restart. Turning it off stops new reads and keeps the threads and
memory Afi already saved. With triage on, the engine can pick up a Google
connection made after launch.
