---
kind: changed
title: Organization spending reports require an admin
pr: 3010
surface: [app, factory]
invalidates:
  - Members previously received model and repository spending reports for repositories they could read. Organization reports now require an admin, even when a member can read every repository.
---

Members can still see costs on individual jobs they can access. Solo Factory reports keep their existing access rules.
