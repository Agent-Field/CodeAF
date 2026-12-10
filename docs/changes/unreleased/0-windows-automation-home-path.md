---
kind: fixed
title: Keep home-relative automation folders portable on Windows
pr: 0
surface: [engine]
invalidates:
  - "Windows could preserve a parent segment in an automation folder such as ~/a/../b and add an extra slash. The editor now normalizes the portable folder spelling before storage."
---

An automation's `~/` folder stays relative to the home of the machine that keeps it.
