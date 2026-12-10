---
kind: fixed
title: Organization images build again, and the codeaf release they pin is never pruned
pr: 3071
surface: [build]
invalidates:
  - "The swe-af and pr-af images and codeaf.Dockerfile's fetch mode pinned dev-20261124-3791ee6467c7, which the dev channel's retention deleted, so their uncached builds failed with a 404. They now pin dev-20261209-315528777496."
  - "The release workflow deleted every dev release past the channel's retention. It now keeps any release a deploy/org Dockerfile names in ARG CODEAF_RELEASE, so the channel can hold one more than its retention while a pin holds one."
---
