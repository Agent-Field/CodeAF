---
kind: changed
title: The organization docs say SWE-AF's CI fixer reads Actions logs through the door
pr: 3090
surface: [docs]
---

#3087 said failed Actions logs could not be read through a job's door. #3089 made the door
hand back that log, so `docs/organizations.md` and #3087's note now say the CI fixer reads it.
