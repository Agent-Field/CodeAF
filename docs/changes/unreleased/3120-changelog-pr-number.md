---
kind: fixed
title: Check new change entries against the pull request number so release links point to the right PR
pr: 3120
surface: [build, docs]
invalidates:
  - "CI used to accept an issue number if the filename and pr field agreed. Both now have to name the pull request that adds the entry."
---
