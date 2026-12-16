---
kind: changed
title: SWE-AF and PR-AF images run codeaf dev-20261216-2d80c07725f6
pr: 3141
surface: [build]
invalidates:
  - "deploy/org's swe-af, pr-af and codeaf (fetch mode) Dockerfiles pinned codeaf dev-20261209-315528777496; they now pin dev-20261216-2d80c07725f6, so SWE-AF's and PR-AF's harness has #3137-#3140 (patient unattended retries, tokens.cached in --json, the approval mode and its source, long foreground commands)."
---

SWE-AF and PR-AF run the codeaf their own image downloads, not the org server's, so engine fixes reach them only when this pin moves.
