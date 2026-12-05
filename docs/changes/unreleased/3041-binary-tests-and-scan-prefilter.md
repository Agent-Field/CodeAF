---
kind: internal
title: two engine-only tests match the engine again, and the secret scan skips words that only look like a key's start
pr: 3041
surface: [engine]
invalidates:
  - "Was true: a command an agent runs carried exactly one CODEAF_AGENT_ variable, the agent's DID, and the built-binary identity test asserted that. Is true now: it carries two, the DID and the run marker CODEAF_AGENT_RUN that #3027 added, and the test asserts exactly those two (the marker by its shape, 32 hex characters, since its value is fresh per engine run) and fails on any other CODEAF_AGENT_ name."
  - "Was true: the move test read a moved chat's background-job output straight after the take, as if the files that carry it had arrived by then. Is true now: a moved chat opens ahead of its files and a read of its saved process records waits for them for two seconds at most, then answers a deadline error; the arrival ends after a serial version probe of every tool on the computer (5.8 s on a laptop with 15 tools), so the test waits for the arrival itself first."
  - "Was true: the secret scan's byte search for `sk-` counted an occurrence inside \"task-specific\" or \"risk-free\", and the one for `xox` an occurrence inside \"xoxo\", so those chunks of ordinary text still paid for a regular expression. Is true now: a lead counts only where the expression's leading word boundary lets a match begin (the start of the chunk, or after a byte that is not a letter, digit or underscore) and the slack rule's leads are `xoxb-` and `xoxp-`; every file flagged before is flagged under the same rule name and nothing else is."
---

The scan's expressions, rule names and what it flags are unchanged. The test changes keep what each test claims.
