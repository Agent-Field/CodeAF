---
kind: fixed
title: Reject leaked reasoning tags in conversation titles
pr: 3026
surface: [chat]
invalidates:
  - "Session naming replies containing leaked reasoning tags could become conversation titles. These replies are now rejected, and stored titles containing the tags fall back to the prompt-derived label."
---
