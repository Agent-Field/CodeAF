---
kind: internal
title: Four tests on the flaky-test ledger stop racing their own fixtures
pr: 3036
surface: [engine, remote]
invalidates: []
---

The remote frozen-connection window test, the two session steer and takeover tests, and the run-row note and plan writeback tests that leave a belt run going each raced something the test did not wait for: the guest's own leave, the scripted step's return, the presence beat's folder watch, and the cut run unwinding inside a folder being removed. Each now waits for the thing it samples, with the assertions unchanged.
