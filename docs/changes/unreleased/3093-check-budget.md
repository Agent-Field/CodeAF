---
kind: fixed
title: A finished codeaf do run no longer waits for its timeout
pr: 3093
surface: [engine]
---

The check that reviews a finished task now has a budget that follows the job:
about a dozen steps, and a few minutes or half the time the work took. Near
the end of it the check is told to give its answer with the evidence it has.
If it still has not answered, it ends unfinished, the task keeps its own result
with a note that the check did not finish, and the run settles. Before, a check
that kept re-verifying ran until `--timeout`, so a run whose work was done in a
minute reported a deadline and spent its tokens on verification.
