---
kind: internal
title: Fix the nightly red where a run on home outlived its test's folder
pr: 3045
surface: [engine]
invalidates:
  - A session test that waited for the engine double's finished channel was thought to be done with its belt run, but the run's owner keeps writing into the place folder after the engine answers, so the test now ends through endBeltRun, which waits for the run's own completion.
---

The nightly Full check failed on a run-on-home test with a directory-not-empty error from the temporary folder's removal. The test returned as soon as the engine double answered, while the run's owner was still landing, writing the ending and closing its store inside the folder being removed. The test now waits for the run to be over, and every assertion is unchanged.
