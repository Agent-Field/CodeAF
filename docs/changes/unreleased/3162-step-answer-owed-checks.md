---
kind: fixed
title: Verification steps with owed checks show the factory decision card instead of asking to waive
pr: 3162
surface: [factory]
---

A verification step (`test`, `proof`, or another guarded check step) can no
longer offer its own free-text `ask` question to waive or accept unresolved
checks. When checks remain owed and the step calls `ask`, the guard refuses the
question, ends the round so the factory can run any base comparison, and
immediately shows the factory's own decision card (**Try again**, **Send back**,
or **Accept as is**) so the person's decision is recorded once as an
authoritative owner acceptance. Step instructions and guard refusals also tell
verification steps to report `done: false` rather than calling `ask` to waive a
failing check.
