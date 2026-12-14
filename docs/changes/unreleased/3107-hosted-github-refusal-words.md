---
kind: fixed
title: GitHub refusals on the organization server point members to their organization sign-in
pr: 3107
surface: [factory, docs]
invalidates:
  - "When GitHub refused to show repository rules, the organization server told members to check their computer's connection. It now names the GitHub sign-in the member uses for that organization."
---

A factory running on your computer still points to that computer's GitHub connection.
