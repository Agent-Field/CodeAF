---
kind: fixed
title: Seal model-call receipts on native Windows
pr: 0
surface: [engine]
invalidates:
  - "Windows could retain model-call receipts for retry indefinitely because the journal tried to flush a directory handle. The journal now uses the platform's directory sync policy."
---

The journal still flushes model-call data on both the initial write and retries, so rewind can reach the sealed receipts.
