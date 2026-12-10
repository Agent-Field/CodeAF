---
kind: changed
title: The nightly full check reports on ci/nightly, a copy of dev, not on the last merged commit
pr: 3072
surface: [build]
invalidates:
  - "The nightly Full check ran on ci-full.yml's own schedule and reported its checks on dev's newest commit, so a red night marked the last merged pull request red. nightly.yml now runs it on ci/nightly, a commit with dev's tree, and the nightly issue names the dev commit it checked."
---
