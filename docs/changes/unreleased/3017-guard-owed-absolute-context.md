---
kind: internal
title: TestGuardOwedAbsoluteMeasuredCommand seeds inherited context from CheckContext
pr: 3017
surface: [factory]
invalidates:
  - "Was true: `TestGuardOwedAbsoluteMeasuredCommand` seeded its inherited synthetic check with an all-empty `make([]string, 8)` context, so any runner with `GOOS`, `GOARCH`, `GOFLAGS`, `CGO_ENABLED`, `GOWORK`, `GORACE`, `NODE_ENV`, or `PYTEST_ADDOPTS` exported saw an environment mismatch on dev. Is true now: `verification.CheckContext()` supplies the active execution-scope context so the test passes on any clean checkout regardless of those host variables."
---
