---
kind: fixed
title: codeaf phone serve applies --home before startup reads the default home
pr: 3022
surface: [remote]
invalidates:
  - "Was true: `codeaf phone serve --home <dir>` applied `--home` only inside `runPhoneContext`, so startup home adoption, `home.Witness`, and telemetry consent read the default state root first. Is true now: `useAppHomeEarly` applies `codeaf phone serve --home <dir>` at the start of `main` alongside `codeaf app --home <dir>`."
---

`useAppHomeEarly` now parses `codeaf phone serve`'s `--home` flag (using the same `newPhoneServeFlags` and flag reordering as `runPhoneContext`) before `main` runs `home.Adopt`, `home.Witness`, or telemetry configuration.
