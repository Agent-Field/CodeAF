---
kind: changed
title: Organization factory jobs' SWE-AF steps reach GitHub as the member, through the job's doors
pr: 3087
surface: [build, factory]
---

The organization's SWE-AF image now pins a SWE-AF that declares `git_access`, so the factory
hands each step the job's git and GitHub API doors. Clones, pushes, pull requests, checks and
review threads go as the member who started the job, with their GitHub access, and the step's
processes start without the stack's `GH_TOKEN`, and its CI fixer reads failed Actions logs
through the door (#3089). PR-AF still uses the stack's `GH_TOKEN`.
