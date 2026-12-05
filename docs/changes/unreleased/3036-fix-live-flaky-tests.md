---
kind: internal
title: Fix four flaky-test families that were still failing on dev
pr: 3036
surface: [engine, remote]
invalidates: []
---

A remote window test counted attached surfaces before the guest had left, two session tests staged a steer and a takeover request without holding back the step or the presence beat, and seven run-row note and plan writeback tests left a run going while their folder was removed. Each now waits for what it checks, with every assertion unchanged.
