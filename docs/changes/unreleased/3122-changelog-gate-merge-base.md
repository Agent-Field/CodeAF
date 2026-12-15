---
kind: fixed
title: The changelog gate counts only the entries a pull request adds, not ones merged since
pr: 3122
surface: [build]
invalidates:
  - "After #3120, the light gate measured added entries from the pull request's recorded base sha while checking out the merge with the base as it is now. Once any other pull request merged, its entries looked added by this one and the gate failed with 'rename the file to <this PR>-<slug>.md'. The gate now measures from the merge commit's first parent."
---
