---
kind: fixed
title: Organization PR-AF reviews run instead of ending with "no review dimensions ran"
pr: 3086
surface: [build, factory]
---

The organization's PR-AF image now names its codeaf as the harness binary. The pinned
PR-AF looked for an `aforge` binary the image does not have, so every review step failed
at once on Compose, Railway and Kubernetes. Image builds now check that each node image's
harness binary is present and starts, and the smoke test's PR-AF check waits for PR-AF to
take a review up rather than for a synchronous answer.
