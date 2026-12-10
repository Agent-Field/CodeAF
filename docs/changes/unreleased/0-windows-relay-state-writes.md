---
kind: fixed
title: Save relay slots, queue entries and enrollments on Windows
pr: 0
surface: [remote]
invalidates:
  - "A native Windows relay could report HTTP 500 after replacing a slot, queue or enrollment file because Windows rejected flushing a directory handle. The relay now uses the platform's directory sync policy."
---

The relay still flushes file contents before replacing a state file.
